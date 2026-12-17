package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"xtokenhub/internal/model"
	"xtokenhub/internal/pkg/errs"
	"xtokenhub/internal/repository"
)

const (
	codexResearchTimeout     = 5 * time.Minute
	codexResearchMaxToolCall = 8
	codexAnySearchDisplay    = "AnySearch"
)

// CodexService 管理服务端 Codex 默认选择、AnySearch 凭据、模型研究与注册计划。
type CodexService struct {
	repo      CodexRepository
	keys      repository.APIKeyRepository
	channels  repository.ChannelRepository
	customs   repository.CustomModelRepository
	completer CodexCompleter
	search    CodexSearch
	official  CodexOfficialSource
	now       func() time.Time

	jobMu     sync.Mutex
	activeJob string
	cancels   map[string]context.CancelFunc
}

func NewCodexService(
	repo CodexRepository,
	keys repository.APIKeyRepository,
	channels repository.ChannelRepository,
	customs repository.CustomModelRepository,
	completer CodexCompleter,
	search CodexSearch,
	official CodexOfficialSource,
) *CodexService {
	return &CodexService{
		repo: repo, keys: keys, channels: channels, customs: customs,
		completer: completer, search: search, official: official, now: time.Now,
		cancels: map[string]context.CancelFunc{},
	}
}

// SetClock 供服务层测试固定时间。
func (s *CodexService) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

func (s *CodexService) EnsureDefaults(ctx context.Context) error {
	if _, err := s.repo.GetSettings(ctx); err == nil {
		return nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	now := s.now()
	return s.repo.SaveSettings(ctx, &model.CodexSettings{
		ID: 1, InstanceID: uuid.NewString(), UpdatedAt: now,
	})
}

// ResetInterrupted 在服务重启后清理旧进程遗留的排队/运行任务，避免状态永久卡住。
func (s *CodexService) ResetInterrupted(ctx context.Context) error {
	return s.repo.FailInterruptedJobs(ctx)
}

func (s *CodexService) Settings(ctx context.Context) (*CodexSettingsView, error) {
	row, err := s.settings(ctx)
	if err != nil {
		return nil, err
	}
	models, err := s.availableModels(ctx)
	if err != nil {
		return nil, err
	}
	return &CodexSettingsView{
		InstanceID:          row.InstanceID,
		DefaultKeyID:        row.DefaultKeyID,
		DefaultModel:        row.DefaultModel,
		AvailableModels:     models,
		AnySearchConfigured: strings.TrimSpace(row.AnySearchKey) != "",
		AnySearchHint:       secretHint(row.AnySearchKey),
		UpdatedAt:           row.UpdatedAt,
	}, nil
}

func (s *CodexService) UpdateDefault(ctx context.Context, keyID int64, modelName string) (*CodexSettingsView, error) {
	modelName = strings.TrimSpace(modelName)
	if keyID <= 0 || modelName == "" {
		return nil, errs.New(errs.CodeInvalidParams, "请选择可用的默认 Key 和模型")
	}
	key, err := s.keys.Get(ctx, keyID)
	if err != nil || key == nil || key.Status != model.KeyEnabled {
		return nil, errs.New(errs.CodeInvalidParams, "默认 Key 不存在或已停用")
	}
	models, err := s.availableModels(ctx)
	if err != nil {
		return nil, err
	}
	if !containsString(models, modelName) {
		return nil, errs.New(errs.CodeInvalidParams, "模型当前不在可调用清单中")
	}
	if err := s.repo.UpdateDefault(ctx, keyID, modelName); err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "保存 Codex 默认配置失败", err)
	}
	return s.Settings(ctx)
}

func (s *CodexService) UpdateAnySearchKey(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if len(key) > 512 {
		return errs.New(errs.CodeInvalidParams, "AnySearch Key 过长")
	}
	if err := s.repo.UpdateAnySearchKey(ctx, key); err != nil {
		return errs.Wrap(errs.CodeInternal, "保存 AnySearch Key 失败", err)
	}
	return nil
}

func (s *CodexService) TestAnySearch(ctx context.Context) error {
	row, err := s.settings(ctx)
	if err != nil {
		return err
	}
	if strings.TrimSpace(row.AnySearchKey) == "" {
		return errs.New(errs.CodeInvalidParams, "请先保存 AnySearch Key")
	}
	if err := s.search.Test(ctx, row.AnySearchKey); err != nil {
		return errs.New(errs.CodeUpstream, "AnySearch 连接失败: "+clipServiceText(err.Error(), 600))
	}
	return nil
}

func (s *CodexService) StartModelResearch(ctx context.Context, in CodexResearchInput) (*CodexResearchJobView, error) {
	in.Model = strings.TrimSpace(in.Model)
	in.Provider = strings.TrimSpace(in.Provider)
	if in.Provider == "" {
		in.Provider = "XTokenHub"
	}
	if in.Model == "" {
		return nil, errs.New(errs.CodeInvalidParams, "模型 ID 不能为空")
	}
	models, err := s.availableModels(ctx)
	if err != nil {
		return nil, err
	}
	if !containsString(models, in.Model) {
		return nil, errs.New(errs.CodeInvalidParams, "模型当前不在可调用清单中")
	}
	if err := validateDocsURL(in.DocsURL); err != nil {
		return nil, err
	}
	return s.startJob(ctx, "xhub", in)
}

// StartPublicResearch 接受菜单栏本地第三方供应商的公开标识。请求结构中根本没有
// Base URL 或 API Key 字段，供应商密钥不会进入服务端研究链路。
func (s *CodexService) StartPublicResearch(ctx context.Context, in CodexResearchInput) (*CodexResearchJobView, error) {
	in.Provider = strings.TrimSpace(in.Provider)
	in.Model = strings.TrimSpace(in.Model)
	if in.Provider == "" || in.Model == "" {
		return nil, errs.New(errs.CodeInvalidParams, "供应商名称与模型 ID 不能为空")
	}
	if len(in.Provider) > 128 || len(in.Model) > 256 {
		return nil, errs.New(errs.CodeInvalidParams, "供应商名称或模型 ID 过长")
	}
	if err := validateDocsURL(in.DocsURL); err != nil {
		return nil, err
	}
	return s.startJob(ctx, "public", in)
}

func (s *CodexService) startJob(ctx context.Context, scope string, in CodexResearchInput) (*CodexResearchJobView, error) {
	settings, err := s.settings(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(settings.DefaultModel) == "" {
		return nil, errs.New(errs.CodeInvalidParams, "请先保存默认模型；研究 Agent 使用这个模型")
	}
	if strings.TrimSpace(settings.AnySearchKey) == "" {
		return nil, errs.New(errs.CodeInvalidParams, "请先配置 AnySearch Key")
	}

	s.jobMu.Lock()
	if s.activeJob != "" {
		s.jobMu.Unlock()
		return nil, errs.New(errs.CodeInvalidParams, "已有研究任务正在运行，请等待完成或取消")
	}
	now := s.now()
	job := &model.CodexResearchJob{
		ID: uuid.NewString(), Scope: scope, Provider: in.Provider, Model: in.Model,
		DocsURL: strings.TrimSpace(in.DocsURL), Status: model.CodexResearchQueued,
		CreatedAt: now,
	}
	if err := s.repo.CreateJob(ctx, job); err != nil {
		s.jobMu.Unlock()
		return nil, errs.Wrap(errs.CodeInternal, "创建研究任务失败", err)
	}
	s.activeJob = job.ID
	s.jobMu.Unlock()

	view := jobView(job)
	run := *job
	go s.runJob(&run)
	return view, nil
}

func (s *CodexService) runJob(job *model.CodexResearchJob) {
	ctx, cancel := context.WithTimeout(context.Background(), codexResearchTimeout)
	s.jobMu.Lock()
	s.cancels[job.ID] = cancel
	s.jobMu.Unlock()
	defer func() {
		cancel()
		s.jobMu.Lock()
		delete(s.cancels, job.ID)
		if s.activeJob == job.ID {
			s.activeJob = ""
		}
		s.jobMu.Unlock()
	}()

	now := s.now()
	job.Status = model.CodexResearchRunning
	job.StartedAt = &now
	job.Progress = "正在读取已保存的默认模型与 AnySearch 配置"
	_ = s.repo.SaveJob(ctx, job)

	settings, err := s.settings(ctx)
	if err == nil && strings.TrimSpace(settings.DefaultModel) == "" {
		err = fmt.Errorf("默认模型已清空")
	}
	if err == nil && strings.TrimSpace(settings.AnySearchKey) == "" {
		err = fmt.Errorf("AnySearch Key 已清空")
	}
	var proposal *CodexProfileProposal
	var summary string
	toolCalls := 0
	if err == nil {
		proposal, summary, toolCalls, err = s.researchProfile(ctx, settings, job, job.Provider, job.Model, job.DocsURL)
	}
	job.ToolCalls = toolCalls
	finished := s.now()
	job.FinishedAt = &finished

	// 取消接口会先把数据库状态写成 cancelled；后台 ctx 随后返回，不能覆盖该终态。
	if persisted, getErr := s.repo.GetJob(context.Background(), job.ID); getErr == nil &&
		persisted.Status == model.CodexResearchCancelled {
		job.Status = model.CodexResearchCancelled
		job.Progress = "研究已取消"
		_ = s.repo.SaveJob(context.Background(), job)
		return
	}

	if err != nil {
		job.Status = model.CodexResearchFailed
		job.Error = clipServiceText(err.Error(), 1000)
		job.Progress = "研究失败"
		_ = s.repo.SaveJob(context.Background(), job)
		return
	}
	resultJSON, _ := json.Marshal(proposal)
	job.ResultJSON = string(resultJSON)
	job.Status = model.CodexResearchSucceeded
	job.Progress = summary
	job.Error = ""

	if job.Scope == "xhub" {
		profile, getErr := s.repo.GetProfile(context.Background(), job.Provider, job.Model)
		if getErr != nil && !errors.Is(getErr, gorm.ErrRecordNotFound) {
			job.Status = model.CodexResearchFailed
			job.Error = "保存研究结果失败: " + getErr.Error()
		} else {
			if getErr != nil {
				profile = &model.CodexModelProfile{Provider: job.Provider, Model: job.Model}
			}
			profile.Status = model.CodexProfilePending
			profile.ProposalJSON = string(resultJSON)
			profile.ReviewedJSON = ""
			profile.ReviewedAt = nil
			profile.Summary = summary
			profile.ConflictCount = len(proposal.Conflicts)
			profile.ResearchedAt = &finished
			if saveErr := s.repo.SaveProfile(context.Background(), profile); saveErr != nil {
				job.Status = model.CodexResearchFailed
				job.Error = "保存研究结果失败: " + saveErr.Error()
			}
		}
	}
	_ = s.repo.SaveJob(context.Background(), job)
}

func (s *CodexService) CancelJob(ctx context.Context, id string) (*CodexResearchJobView, error) {
	job, err := s.repo.GetJob(ctx, id)
	if err != nil {
		return nil, errs.New(errs.CodeInvalidParams, "研究任务不存在")
	}
	if job.Status != model.CodexResearchQueued && job.Status != model.CodexResearchRunning {
		return jobView(job), nil
	}
	now := s.now()
	job.Status = model.CodexResearchCancelled
	job.Cancelled = true
	job.Progress = "正在取消"
	job.FinishedAt = &now
	if err := s.repo.SaveJob(ctx, job); err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "取消研究任务失败", err)
	}
	s.jobMu.Lock()
	if cancel := s.cancels[id]; cancel != nil {
		cancel()
	}
	s.jobMu.Unlock()
	return jobView(job), nil
}

func (s *CodexService) Job(ctx context.Context, id string) (*CodexResearchJobView, error) {
	job, err := s.repo.GetJob(ctx, id)
	if err != nil {
		return nil, errs.New(errs.CodeInvalidParams, "研究任务不存在")
	}
	return jobView(job), nil
}

// Jobs 列出最近任务，供 Web 刷新页面后恢复“研究中”状态，不让进度只存在前端内存。
func (s *CodexService) Jobs(ctx context.Context, limit int) ([]CodexResearchJobView, error) {
	rows, err := s.repo.ListJobs(ctx, limit)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "读取研究任务失败", err)
	}
	out := make([]CodexResearchJobView, 0, len(rows))
	for i := range rows {
		out = append(out, *jobView(&rows[i]))
	}
	return out, nil
}

func (s *CodexService) Profiles(ctx context.Context) ([]CodexProfileView, error) {
	rows, err := s.repo.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CodexProfileView, 0, len(rows))
	for i := range rows {
		if view, ok := profileView(&rows[i]); ok {
			out = append(out, view)
		}
	}
	return out, nil
}

func (s *CodexService) ReviewProfile(ctx context.Context, id uint, proposal CodexProfileProposal, approve bool) (*CodexProfileView, error) {
	row, err := s.repo.GetProfileByID(ctx, id)
	if err != nil {
		return nil, errs.New(errs.CodeInvalidParams, "模型档案不存在")
	}
	normalizeProposal(&proposal, row.Provider, row.Model)
	raw, err := json.Marshal(proposal)
	if err != nil {
		return nil, errs.New(errs.CodeInvalidParams, "配置建议格式错误")
	}
	now := s.now()
	row.ReviewedJSON = string(raw)
	row.ReviewedAt = &now
	if approve {
		row.Status = model.CodexProfileApproved
	} else {
		row.Status = model.CodexProfilePending
	}
	row.ConflictCount = len(proposal.Conflicts)
	if err := s.repo.SaveProfile(ctx, row); err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "保存审核结果失败", err)
	}
	view, _ := profileView(row)
	return &view, nil
}

// Enroll 给菜单栏返回一条可应用的默认计划。仅释放 Web 选中的那个网关 Key，
// 浏览器和菜单栏都拿不到其他密钥；Handler 必须给响应设置 no-store。
func (s *CodexService) Enroll(ctx context.Context, in CodexEnrollInput) (*CodexApplyPlan, error) {
	if !containsInt(in.SupportedPlanVersions, CodexApplyPlanVersion) {
		return nil, errs.New(errs.CodeInvalidParams, "当前菜单栏版本不支持 Codex 配置计划 v1")
	}
	settings, err := s.settings(ctx)
	if err != nil {
		return nil, err
	}
	if settings.DefaultKeyID <= 0 || strings.TrimSpace(settings.DefaultModel) == "" {
		return nil, errs.New(errs.CodeInvalidParams, "Web 尚未保存 Codex 默认 Key 和模型")
	}
	key, err := s.keys.Get(ctx, settings.DefaultKeyID)
	if err != nil || key == nil || key.Status != model.KeyEnabled {
		return nil, errs.New(errs.CodeInvalidParams, "Web 选择的默认 Key 不存在或已停用")
	}
	models, err := s.availableModels(ctx)
	if err != nil {
		return nil, err
	}
	if !containsString(models, settings.DefaultModel) {
		return nil, errs.New(errs.CodeInvalidParams, "Web 选择的默认模型当前不可调用")
	}
	base, err := normalizeProviderBase(in.BaseURL)
	if err != nil {
		return nil, err
	}
	plan := &CodexApplyPlan{
		PlanVersion:  CodexApplyPlanVersion,
		InstanceID:   settings.InstanceID,
		ProviderID:   codexProviderID(settings.InstanceID),
		ProviderName: "XTokenHub",
		BaseURL:      base,
		Model:        settings.DefaultModel,
		Credential:   CodexCredential{KeyID: key.ID, Key: key.Key},
	}
	catalogModels, err := s.codexCatalogModels(ctx, models, settings.DefaultModel)
	if err != nil {
		return nil, err
	}
	plan.Models = catalogModels
	profile, err := s.repo.GetProfile(ctx, "XTokenHub", settings.DefaultModel)
	if err == nil && profile.Status == model.CodexProfileApproved && strings.TrimSpace(profile.ReviewedJSON) != "" {
		var reviewed CodexProfileProposal
		if json.Unmarshal([]byte(profile.ReviewedJSON), &reviewed) == nil {
			normalizeProposal(&reviewed, "XTokenHub", settings.DefaultModel)
			plan.Optimized = true
			plan.Settings = CodexPlanSetting{
				ContextWindow:    reviewed.ContextWindow,
				ReasoningEffort:  reviewed.RecommendedReasoningEffort,
				ReasoningSummary: reviewed.RecommendedReasoningSummary,
				Verbosity:        reviewed.RecommendedVerbosity,
			}
		}
	}
	return plan, nil
}

// codexCatalogModels 汇总所有已审核且当前可调用的 XTokenHub 模型，供菜单栏同步到
// Codex 本地模型目录。默认模型即使尚未审核也会保留一条基础项，确保当前选择可见。
func (s *CodexService) codexCatalogModels(
	ctx context.Context,
	availableModels []string,
	defaultModel string,
) ([]CodexCatalogModel, error) {
	rows, err := s.repo.ListProfiles(ctx)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "读取已审核模型目录失败", err)
	}
	available := make(map[string]bool, len(availableModels))
	for _, name := range availableModels {
		available[name] = true
	}
	byModel := make(map[string]CodexCatalogModel)
	for i := range rows {
		row := &rows[i]
		if row.Provider != "XTokenHub" || row.Status != model.CodexProfileApproved ||
			strings.TrimSpace(row.ReviewedJSON) == "" || !available[row.Model] {
			continue
		}
		var proposal CodexProfileProposal
		if json.Unmarshal([]byte(row.ReviewedJSON), &proposal) != nil {
			continue
		}
		normalizeProposal(&proposal, "XTokenHub", row.Model)
		byModel[row.Model] = catalogModelFromProposal(row.Model, proposal)
	}
	if _, ok := byModel[defaultModel]; !ok && available[defaultModel] {
		byModel[defaultModel] = CodexCatalogModel{
			Model:       defaultModel,
			DisplayName: codexCatalogDisplayName(defaultModel, defaultModel),
			Description: "由 XTokenHub 转发的默认模型。",
		}
	}
	names := make([]string, 0, len(byModel))
	for name := range byModel {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if names[i] == defaultModel {
			return true
		}
		if names[j] == defaultModel {
			return false
		}
		return names[i] < names[j]
	})
	out := make([]CodexCatalogModel, 0, len(names))
	for _, name := range names {
		out = append(out, byModel[name])
	}
	return out, nil
}

func catalogModelFromProposal(modelName string, proposal CodexProfileProposal) CodexCatalogModel {
	displayName := codexCatalogDisplayName(proposal.DisplayName, modelName)
	levels := append([]string(nil), proposal.SupportedReasoningEfforts...)
	defaultLevel := proposal.RecommendedReasoningEffort
	if len(levels) == 0 && defaultLevel != "" {
		levels = []string{defaultLevel}
	}
	if defaultLevel == "" && len(levels) > 0 {
		defaultLevel = levels[0]
	}
	if len(levels) > 0 && defaultLevel != "" && !containsPlainString(levels, defaultLevel) {
		defaultLevel = levels[0]
	}
	parts := make([]string, 0, 3)
	if proposal.ContextWindow != nil {
		parts = append(parts, fmt.Sprintf("上下文窗口 %d", *proposal.ContextWindow))
	}
	if proposal.MaxOutputTokens != nil {
		parts = append(parts, fmt.Sprintf("最大输出 %d", *proposal.MaxOutputTokens))
	}
	description := "由 XTokenHub 转发"
	if len(parts) > 0 {
		description += "，" + strings.Join(parts, "，")
	}
	description += "。"
	return CodexCatalogModel{
		Model:                    modelName,
		DisplayName:              displayName,
		Description:              description,
		ContextWindow:            cloneInt(proposal.ContextWindow),
		MaxOutputTokens:          cloneInt(proposal.MaxOutputTokens),
		DefaultReasoningLevel:    defaultLevel,
		SupportedReasoningLevels: levels,
	}
}

func codexCatalogDisplayName(displayName, modelName string) string {
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = modelName
	}
	if !strings.Contains(strings.ToLower(displayName), "xtokenhub") {
		displayName += " (XTokenHub)"
	}
	return displayName
}

func containsPlainString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func (s *CodexService) settings(ctx context.Context) (*model.CodexSettings, error) {
	row, err := s.repo.GetSettings(ctx)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "读取 Codex 默认设置失败", err)
	}
	return row, nil
}

func (s *CodexService) availableModels(ctx context.Context) ([]string, error) {
	channels, err := s.channels.ListEnabled(ctx)
	if err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "读取可调用模型失败", err)
	}
	seen := map[string]bool{}
	out := []string{}
	for i := range channels {
		for _, name := range channels[i].ModelList() {
			if name != "" && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	if groups, gerr := s.customs.ListEnabled(ctx); gerr == nil {
		for i := range groups {
			if groups[i].Name != "" && !seen[groups[i].Name] {
				seen[groups[i].Name] = true
				out = append(out, groups[i].Name)
			}
		}
	} else {
		return nil, errs.Wrap(errs.CodeInternal, "读取自定义模型失败", gerr)
	}
	sort.Strings(out)
	return out, nil
}

func jobView(job *model.CodexResearchJob) *CodexResearchJobView {
	view := &CodexResearchJobView{
		ID: job.ID, Scope: job.Scope, Provider: job.Provider, Model: job.Model,
		DocsURL: job.DocsURL, Status: job.Status, Progress: job.Progress,
		ToolCalls: job.ToolCalls, Error: job.Error, CreatedAt: job.CreatedAt,
		StartedAt: job.StartedAt, FinishedAt: job.FinishedAt,
	}
	if strings.TrimSpace(job.ResultJSON) != "" {
		var result CodexProfileProposal
		if json.Unmarshal([]byte(job.ResultJSON), &result) == nil {
			view.Result = &result
		}
	}
	return view
}

func profileView(row *model.CodexModelProfile) (CodexProfileView, bool) {
	var pending CodexProfileProposal
	if strings.TrimSpace(row.ProposalJSON) == "" || json.Unmarshal([]byte(row.ProposalJSON), &pending) != nil {
		return CodexProfileView{}, false
	}
	view := CodexProfileView{
		ID: row.ID, Provider: row.Provider, Model: row.Model, Status: row.Status,
		Pending: pending, Summary: row.Summary, ConflictCount: row.ConflictCount,
		ResearchedAt: row.ResearchedAt, ReviewedAt: row.ReviewedAt,
	}
	if strings.TrimSpace(row.ReviewedJSON) != "" {
		var reviewed CodexProfileProposal
		if json.Unmarshal([]byte(row.ReviewedJSON), &reviewed) == nil {
			view.Reviewed = &reviewed
		}
	}
	return view, true
}

func normalizeProposal(p *CodexProfileProposal, provider, modelName string) {
	p.SchemaVersion = 1
	p.Provider = provider
	p.Model = modelName
	p.DisplayName = clipServiceText(p.DisplayName, 120)
	if p.ContextWindow != nil && (*p.ContextWindow < 1024 || *p.ContextWindow > 16_000_000) {
		p.ContextWindow = nil
	}
	if p.MaxOutputTokens != nil && (*p.MaxOutputTokens <= 0 || *p.MaxOutputTokens > 16_000_000) {
		p.MaxOutputTokens = nil
	}
	p.RecommendedReasoningEffort = allowedSetting(p.RecommendedReasoningEffort, map[string]bool{
		"none": true, "minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true,
	})
	p.RecommendedReasoningSummary = allowedSetting(p.RecommendedReasoningSummary, map[string]bool{
		"auto": true, "concise": true, "detailed": true, "none": true,
	})
	p.RecommendedVerbosity = allowedSetting(p.RecommendedVerbosity, map[string]bool{
		"low": true, "medium": true, "high": true,
	})
	allowedEfforts := map[string]bool{
		"none": true, "minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true,
	}
	efforts := make([]string, 0, len(p.SupportedReasoningEfforts))
	seenEffort := map[string]bool{}
	for _, effort := range p.SupportedReasoningEfforts {
		effort = strings.ToLower(strings.TrimSpace(effort))
		if allowedEfforts[effort] && !seenEffort[effort] {
			seenEffort[effort] = true
			efforts = append(efforts, effort)
		}
	}
	p.SupportedReasoningEfforts = efforts
	p.Conflicts = clipStringList(p.Conflicts, 20, 600)
	p.Unknowns = clipStringList(p.Unknowns, 20, 600)
	allowedManual := map[string]bool{
		"context_window": true, "max_output_tokens": true, "recommended_reasoning_effort": true,
		"recommended_reasoning_summary": true, "recommended_verbosity": true,
	}
	manual := make([]string, 0, len(p.ManualFields))
	for _, field := range clipStringList(p.ManualFields, 12, 80) {
		if allowedManual[field] {
			manual = append(manual, field)
		}
	}
	p.ManualFields = manual
	allowedConfidence := map[string]bool{"high": true, "medium": true, "low": true, "unknown": true}
	p.Compatibility.Confidence = allowedSetting(p.Compatibility.Confidence, allowedConfidence)
	confidence := map[string]string{}
	for _, key := range []string{
		"context_window", "max_output_tokens", "reasoning_effort",
		"reasoning_summary", "verbosity", "compatibility",
	} {
		if value, ok := p.Confidence[key]; ok {
			value = strings.ToLower(strings.TrimSpace(value))
			if allowedConfidence[value] {
				confidence[key] = value
			}
		}
	}
	p.Confidence = confidence
	if len(p.Sources) > 30 {
		p.Sources = p.Sources[:30]
	}
	seen := map[string]bool{}
	sources := make([]CodexSource, 0, len(p.Sources))
	for _, src := range p.Sources {
		src.URL = strings.TrimSpace(src.URL)
		if (strings.HasPrefix(src.URL, "http://") || strings.HasPrefix(src.URL, "https://")) && !seen[src.URL] {
			seen[src.URL] = true
			src.Title = clipServiceText(src.Title, 300)
			sources = append(sources, src)
		}
	}
	p.Sources = sources
}

func clipStringList(items []string, maxItems, maxRunes int) []string {
	if len(items) > maxItems {
		items = items[:maxItems]
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = clipServiceText(item, maxRunes)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func allowedSetting(value string, allowed map[string]bool) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if allowed[value] {
		return value
	}
	return ""
}

func normalizeProviderBase(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errs.New(errs.CodeInvalidParams, "XTokenHub 地址必须是无查询参数的 HTTP(S) URL")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errs.New(errs.CodeInvalidParams, "XTokenHub 地址不能包含查询参数或片段")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/v1") {
		u.Path += "/v1"
	}
	return u.String(), nil
}

func codexProviderID(instanceID string) string {
	clean := strings.ReplaceAll(instanceID, "-", "")
	if len(clean) > 12 {
		clean = clean[:12]
	}
	return "xtokenhub-" + clean
}

func validateDocsURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(raw) > 1024 {
		return errs.New(errs.CodeInvalidParams, "官方文档地址必须是有效的 HTTP(S) URL")
	}
	return nil
}

func secretHint(secret string) string {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return ""
	}
	r := []rune(secret)
	if len(r) <= 4 {
		return "••••"
	}
	return "••••" + string(r[len(r)-4:])
}

func containsString(items []string, target string) bool {
	i := sort.SearchStrings(items, target)
	return i < len(items) && items[i] == target
}

func containsInt(items []int, target int) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}
