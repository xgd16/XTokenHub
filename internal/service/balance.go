package service

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"xtokenhub/internal/eventbus"
	"xtokenhub/internal/model"
	"xtokenhub/internal/pkg/logger"
	"xtokenhub/internal/provider"
	"xtokenhub/internal/repository"
)

// 余额查询：批量拉取各渠道上游账户余额（当前支持 DeepSeek，按 BaseURL host 推断），
// 结果带 TTL 缓存并经事件总线推送（channel.balance_updated），前端余额列实时更新。
const (
	// balanceTTL 成功结果缓存时长。
	balanceTTL = 5 * time.Minute
	// balanceErrTTL 失败结果缓存时长：上游故障时避免每次刷新都打到超时。
	balanceErrTTL = time.Minute
	// balanceConcurrency 单批并发拉取上限。
	balanceConcurrency = 4
)

// balanceCacheEntry 单渠道余额缓存条目。
type balanceCacheEntry struct {
	entry   BalanceEntry
	expires time.Time
}

// BalanceEntry 单渠道余额/额度查询结果。
type BalanceEntry struct {
	ChannelID   int64                        `json:"channel_id"`
	ChannelName string                       `json:"channel_name"`
	Provider    provider.BalanceProviderKind `json:"provider"` // 空 = 该 BaseURL 无对应余额接口
	Supported   bool                         `json:"supported"`
	OK          bool                         `json:"ok"`
	Balance     *provider.BalanceInfo        `json:"balance,omitempty"`
	// Usage OpenCode Go 三窗口用量（provider=opencode_go 时）。
	Usage *provider.QuotaInfo `json:"usage,omitempty"`
	// Estimate 主模型（近 7 天用量最大）的额度换算；样本不足时仅含百分比。
	Estimate *provider.QuotaEstimate `json:"estimate,omitempty"`
	// Estimates 渠道已配置/有调用的每个模型各一条，供额度抽屉展示。
	Estimates []provider.QuotaEstimate `json:"estimates,omitempty"`
	Error     string                   `json:"error,omitempty"`
	FetchedAt time.Time                `json:"fetched_at,omitempty"`
}

// SetBalanceClient 注入余额查询客户端（nil = 关闭余额查询）。
func (s *ChannelService) SetBalanceClient(c *provider.BalanceClient) {
	s.balMu.Lock()
	defer s.balMu.Unlock()
	s.balClient = c
	s.balCache = map[int64]balanceCacheEntry{}
}

// SetQuotaClient 注入 OpenCode Go 额度查询客户端（nil = 关闭额度查询）。
func (s *ChannelService) SetQuotaClient(c *provider.QuotaClient) {
	s.balMu.Lock()
	defer s.balMu.Unlock()
	s.quotaClient = c
	s.balCache = map[int64]balanceCacheEntry{}
}

// SetCallProfileSource 注入近 7 天调用画像来源（nil = 只显示百分比，不换算次数）。
func (s *ChannelService) SetCallProfileSource(src CallProfileSource) {
	s.balMu.Lock()
	defer s.balMu.Unlock()
	s.profiles = src
	s.balCache = map[int64]balanceCacheEntry{}
}

// SetBalanceKindResolver 覆盖「渠道 -> 余额厂家」推断函数（默认按 BaseURL host 判定）。
// 主要供测试注入：假上游地址不含厂家域名时，可按前缀识别。
func (s *ChannelService) SetBalanceKindResolver(f func(baseURL string) provider.BalanceProviderKind) {
	if f == nil {
		return
	}
	s.balMu.Lock()
	defer s.balMu.Unlock()
	s.balKind = f
}

// SetBalanceCookieProvider 注入网页凭证提供方（当前供 MiMo 余额查询取会话 Cookie）。
func (s *ChannelService) SetBalanceCookieProvider(f func(ctx context.Context) (string, error)) {
	if f == nil {
		return
	}
	s.balMu.Lock()
	defer s.balMu.Unlock()
	s.balCookie = f
}

// InvalidateBalances 清空全部余额缓存（Cookie 等凭证变化后，下次查询立即用新值）。
func (s *ChannelService) InvalidateBalances() {
	s.balMu.Lock()
	s.balCache = map[int64]balanceCacheEntry{}
	s.balMu.Unlock()
}

// balInvalidate 渠道更新/删除后清掉对应缓存（api_key 可能已变化）。
func (s *ChannelService) balInvalidate(id int64) {
	s.balMu.Lock()
	delete(s.balCache, id)
	s.balMu.Unlock()
}

// Balances 批量查询渠道余额：不支持的渠道直接标记；支持的渠道命中 TTL 缓存不重复请求上游。
func (s *ChannelService) Balances(ctx context.Context) ([]BalanceEntry, error) {
	channels, err := s.repo.ListAll(ctx)
	if err != nil {
		return nil, err
	}

	s.balMu.Lock()
	client := s.balClient
	quotaClient := s.quotaClient
	kindOf := s.balKind
	now := time.Now()
	entries := make([]BalanceEntry, 0, len(channels))
	type job struct {
		ch   model.Channel
		kind provider.BalanceProviderKind
	}
	var jobs []job
	for _, ch := range channels {
		kind := provider.BalanceProviderKind("")
		if kindOf != nil {
			kind = kindOf(ch.BaseURL)
		}
		entry := BalanceEntry{ChannelID: ch.ID, ChannelName: ch.Name, Provider: kind}
		supported := kind != ""
		if kind == provider.BalanceProviderOpenCodeGo {
			supported = quotaClient != nil
		} else if kind != "" {
			supported = client != nil
		}
		if !supported {
			entries = append(entries, entry) // unsupported
			continue
		}
		entry.Supported = true
		if ce, ok := s.balCache[ch.ID]; ok && ce.expires.After(now) {
			entries = append(entries, ce.entry)
			continue
		}
		jobs = append(jobs, job{ch: ch, kind: kind})
	}
	s.balMu.Unlock()

	if len(jobs) > 0 {
		var (
			wg  sync.WaitGroup
			sem = make(chan struct{}, balanceConcurrency)
			mu  sync.Mutex
		)
		for _, j := range jobs {
			wg.Add(1)
			sem <- struct{}{}
			go func(j job) {
				defer wg.Done()
				defer func() { <-sem }()
				var entry BalanceEntry
				if j.kind == provider.BalanceProviderOpenCodeGo {
					entry = s.fetchQuota(ctx, quotaClient, j.ch)
				} else {
					entry = s.fetchBalance(ctx, client, j.ch, j.kind)
				}
				mu.Lock()
				entries = append(entries, entry)
				mu.Unlock()
			}(j)
		}
		wg.Wait()
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].ChannelID < entries[j].ChannelID })
	return entries, nil
}

// fetchBalance 拉取单渠道余额并写缓存（成功/失败分别缓存，失败短缓存）。
func (s *ChannelService) fetchBalance(ctx context.Context, client *provider.BalanceClient, ch model.Channel, kind provider.BalanceProviderKind) BalanceEntry {
	entry := BalanceEntry{
		ChannelID: ch.ID, ChannelName: ch.Name, Provider: kind, Supported: true, FetchedAt: time.Now(),
	}
	// MiMo 走网页会话 Cookie 鉴权，凭证由设置页维护；取不到凭证直接按失败处理
	cookie := ""
	if kind == provider.BalanceProviderMiMo {
		s.balMu.Lock()
		providerFn := s.balCookie
		s.balMu.Unlock()
		if providerFn == nil {
			entry.Error = "未配置 MiMo 网页 Cookie，请在 设置 → MiMo 余额凭证 中填写"
			s.cacheBalance(ch.ID, entry, true)
			return entry
		}
		c, err := providerFn(ctx)
		if err != nil {
			entry.Error = "读取 MiMo 凭证失败: " + err.Error()
			s.cacheBalance(ch.ID, entry, true)
			return entry
		}
		cookie = c
	}
	info, err := client.Fetch(ctx, kind, ch.BaseURL, ch.APIKey, cookie)
	switch {
	case err != nil:
		entry.Error = err.Error()
	case info != nil:
		entry.OK = true
		entry.Balance = info
		entry.FetchedAt = info.FetchedAt
		if s.bus != nil {
			s.bus.Publish(eventbus.EventChannelBalance, map[string]any{
				"channel_id": ch.ID, "channel_name": ch.Name, "balance": info,
			})
		}
		logger.L("channel").Info("balance fetched",
			"channel", ch.Name, "currency", info.Currency, "total", info.Total)
	}
	s.cacheBalance(ch.ID, entry, err != nil)
	return entry
}

// 额度估算参数：调用画像取近 7 天；单渠道最多为 12 个模型出估算（避免目录过大撑爆响应）。
const (
	quotaEstimateWindow    = 7 * 24 * time.Hour
	quotaMaxEstimateModels = 12
)

// fetchQuota 查询 OpenCode Go 三窗口用量，并结合目录价格与近 7 天调用画像换算次数/token。
//
// 降级策略：
//   - 用量查询失败 → 整条失败（没有百分比就无法展示额度）；
//   - 目录查询失败 → 仍返回百分比，CatalogError 带上原因；
//   - 无调用画像 / 模型不在目录 → 只返回百分比，不编造次数。
func (s *ChannelService) fetchQuota(ctx context.Context, client *provider.QuotaClient, ch model.Channel) BalanceEntry {
	entry := BalanceEntry{
		ChannelID: ch.ID, ChannelName: ch.Name, Provider: provider.BalanceProviderOpenCodeGo,
		Supported: true, FetchedAt: time.Now(),
	}
	plan := model.NormalizeQuotaPlan(ch.QuotaPlan)
	usage, err := client.FetchUsage(ctx, ch.BaseURL, ch.APIKey)
	if err != nil {
		entry.Error = err.Error()
		s.cacheBalance(ch.ID, entry, true)
		return entry
	}
	info := &provider.QuotaInfo{
		Plan:      plan,
		Rolling:   usage.Rolling,
		Weekly:    usage.Weekly,
		Monthly:   usage.Monthly,
		FetchedAt: usage.FetchedAt,
	}

	catalog, cerr := client.FetchCatalog(ctx, ch.BaseURL)
	if cerr != nil {
		info.CatalogError = cerr.Error()
	} else if catalog != nil {
		at := catalog.FetchedAt
		info.CatalogAt = &at
	}

	s.balMu.Lock()
	profileSrc := s.profiles
	s.balMu.Unlock()
	var profiles []repository.ChannelModelProfile
	if profileSrc != nil {
		if ps, perr := profileSrc.ChannelModelProfiles(ctx, ch.ID, time.Now().Add(-quotaEstimateWindow)); perr != nil {
			logger.L("channel").Warn("channel model profiles failed", "channel", ch.Name, logger.Err(perr))
		} else {
			profiles = ps
		}
	}
	byModel := make(map[string][]repository.ChannelModelProfile, len(profiles))
	for _, p := range profiles {
		key := strings.ToLower(strings.TrimSpace(p.Model))
		byModel[key] = append(byModel[key], p)
	}

	models := quotaEstimateModels(ch, catalog, profiles)
	if models == nil {
		models = []provider.QuotaModel{} // 序列化为 []，避免 Swift/前端把 null 当数组解码失败
	}
	info.Models = models
	entries := make([]provider.QuotaEstimate, 0, len(models))
	for _, m := range models {
		entries = append(entries, provider.EstimateQuota(provider.QuotaEstimateInput{
			Plan:     plan,
			Usage:    *usage,
			Model:    m,
			Profiles: toCallProfiles(m.ID, byModel[strings.ToLower(m.ID)]),
			Now:      time.Now(),
		}))
	}
	if len(entries) > 0 {
		entry.Estimates = entries
		primary := entries[0]
		for _, e := range entries[1:] {
			if e.Samples > primary.Samples {
				primary = e
			}
		}
		entry.Estimate = &primary
	}
	entry.Usage = info
	entry.OK = true
	entry.FetchedAt = usage.FetchedAt

	if s.bus != nil {
		s.bus.Publish(eventbus.EventChannelBalance, map[string]any{
			"channel_id": ch.ID, "channel_name": ch.Name,
			"usage": info, "estimate": entry.Estimate, "estimates": entry.Estimates,
		})
	}
	logger.L("channel").Info("quota fetched",
		"channel", ch.Name, "plan", plan,
		"rolling", usage.Rolling.Percent, "weekly", usage.Weekly.Percent, "monthly", usage.Monthly.Percent,
		"models", len(info.Models))
	s.cacheBalance(ch.ID, entry, false)
	return entry
}

// quotaEstimateModels 选出需要出估算的模型：
//   - 渠道配置了模型：只取目录里存在的配置模型；
//   - 渠道未配置（=全部）：取近 7 天有用量的模型；
//   - 都没有则不出估算（避免拿目录里没用过的模型编数字）。
func quotaEstimateModels(ch model.Channel, catalog *provider.QuotaCatalog, profiles []repository.ChannelModelProfile) []provider.QuotaModel {
	if catalog == nil || len(catalog.Models) == 0 {
		return nil
	}
	index := make(map[string]provider.QuotaModel, len(catalog.Models))
	for _, m := range catalog.Models {
		index[strings.ToLower(m.ID)] = m
	}
	out := make([]provider.QuotaModel, 0, 8)
	seen := map[string]bool{}
	add := func(id string) {
		key := strings.ToLower(strings.TrimSpace(id))
		if key == "" || seen[key] {
			return
		}
		if m, ok := index[key]; ok {
			seen[key] = true
			out = append(out, m)
		}
	}
	if configured := ch.ModelList(); len(configured) > 0 {
		for _, id := range configured {
			add(id)
		}
	} else {
		for _, p := range profiles {
			add(p.Model)
		}
	}
	if len(out) > quotaMaxEstimateModels {
		out = out[:quotaMaxEstimateModels]
	}
	return out
}

// toCallProfiles 把仓储画像转成 provider 估算输入（同一模型可能有多种计费口径）。
func toCallProfiles(modelID string, ps []repository.ChannelModelProfile) []provider.CallProfile {
	if len(ps) == 0 {
		return nil
	}
	out := make([]provider.CallProfile, 0, len(ps))
	for _, p := range ps {
		out = append(out, provider.CallProfile{
			Model:            modelID,
			Style:            p.Style,
			Requests:         p.Requests,
			PromptTokens:     p.PromptTokens,
			CompletionTokens: p.CompletionTokens,
			CachedTokens:     p.CachedTokens,
			CacheWriteTokens: p.CacheWriteTokens,
		})
	}
	return out
}

// cacheBalance 写入余额缓存：失败短缓存防超时风暴，成功长缓存。
func (s *ChannelService) cacheBalance(id int64, entry BalanceEntry, failed bool) {
	ttl := balanceTTL
	if failed {
		ttl = balanceErrTTL
	}
	s.balMu.Lock()
	if s.balCache == nil {
		s.balCache = map[int64]balanceCacheEntry{}
	}
	s.balCache[id] = balanceCacheEntry{entry: entry, expires: time.Now().Add(ttl)}
	s.balMu.Unlock()
}
