package service

import (
	"context"
	"time"

	"xtokenhub/internal/model"
	"xtokenhub/internal/provider"
)

// Codex 配置计划协议版本。菜单栏只应接受自己声明支持的版本。
const CodexApplyPlanVersion = 1

// CodexSettingsView 是 Web 可见的设置视图；AnySearch Key 永远不回显。
type CodexSettingsView struct {
	InstanceID          string    `json:"instance_id"`
	DefaultKeyID        int64     `json:"default_key_id"`
	DefaultModel        string    `json:"default_model"`
	AvailableModels     []string  `json:"available_models"`
	AnySearchConfigured bool      `json:"anysearch_configured"`
	AnySearchHint       string    `json:"anysearch_hint"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// CodexSource 是 Agent 实际访问过的公开来源，不由模型自由伪造。
type CodexSource struct {
	Title      string    `json:"title"`
	URL        string    `json:"url"`
	AccessedAt time.Time `json:"accessed_at"`
	Official   bool      `json:"official,omitempty"`
}

// CodexCompatibility 只提供兼容性提示，不直接写入 Codex 配置。
type CodexCompatibility struct {
	ResponsesAPI bool   `json:"responses_api"`
	Streaming    bool   `json:"streaming"`
	ToolCalls    bool   `json:"tool_calls"`
	Confidence   string `json:"confidence,omitempty"`
}

// CodexProfileProposal 是 Agent 或管理员提交的版本化模型建议。
// 其中只有固定白名单字段可能成为 Codex 配置。
type CodexProfileProposal struct {
	SchemaVersion               int                `json:"schema_version"`
	Provider                    string             `json:"provider"`
	Model                       string             `json:"model"`
	DisplayName                 string             `json:"display_name"`
	ContextWindow               *int               `json:"context_window,omitempty"`
	MaxOutputTokens             *int               `json:"max_output_tokens,omitempty"`
	RecommendedReasoningEffort  string             `json:"recommended_reasoning_effort,omitempty"`
	RecommendedReasoningSummary string             `json:"recommended_reasoning_summary,omitempty"`
	RecommendedVerbosity        string             `json:"recommended_verbosity,omitempty"`
	SupportedReasoningEfforts   []string           `json:"supported_reasoning_efforts,omitempty"`
	Compatibility               CodexCompatibility `json:"compatibility"`
	Confidence                  map[string]string  `json:"confidence,omitempty"`
	Conflicts                   []string           `json:"conflicts,omitempty"`
	Unknowns                    []string           `json:"unknowns,omitempty"`
	ManualFields                []string           `json:"manual_fields,omitempty"`
	Sources                     []CodexSource      `json:"sources,omitempty"`
}

type CodexProfileView struct {
	ID            uint                  `json:"id"`
	Provider      string                `json:"provider"`
	Model         string                `json:"model"`
	Status        string                `json:"status"`
	Pending       CodexProfileProposal  `json:"pending"`
	Reviewed      *CodexProfileProposal `json:"reviewed,omitempty"`
	Summary       string                `json:"summary"`
	ConflictCount int                   `json:"conflict_count"`
	ResearchedAt  *time.Time            `json:"researched_at"`
	ReviewedAt    *time.Time            `json:"reviewed_at"`
}

type CodexResearchJobView struct {
	ID         string                `json:"id"`
	Scope      string                `json:"scope"`
	Provider   string                `json:"provider"`
	Model      string                `json:"model"`
	DocsURL    string                `json:"docs_url"`
	Status     string                `json:"status"`
	Progress   string                `json:"progress"`
	ToolCalls  int                   `json:"tool_calls"`
	Result     *CodexProfileProposal `json:"result,omitempty"`
	Error      string                `json:"error,omitempty"`
	CreatedAt  time.Time             `json:"created_at"`
	StartedAt  *time.Time            `json:"started_at"`
	FinishedAt *time.Time            `json:"finished_at"`
}

// CodexPlanSetting 只包含经过审核的 Codex 顶层模型参数。
type CodexPlanSetting struct {
	ContextWindow    *int   `json:"context_window,omitempty"`
	ReasoningEffort  string `json:"reasoning_effort,omitempty"`
	ReasoningSummary string `json:"reasoning_summary,omitempty"`
	Verbosity        string `json:"verbosity,omitempty"`
}

// CodexApplyPlan 是菜单栏可直接消费的版本化计划。密钥放独立 Credential 字段，
// 客户端应立刻写入钥匙串并从内存计划模型移除。
type CodexApplyPlan struct {
	PlanVersion  int                 `json:"plan_version"`
	InstanceID   string              `json:"instance_id"`
	ProviderID   string              `json:"provider_id"`
	ProviderName string              `json:"provider_name"`
	BaseURL      string              `json:"base_url"`
	Model        string              `json:"model"`
	Optimized    bool                `json:"optimized"`
	Settings     CodexPlanSetting    `json:"settings"`
	Models       []CodexCatalogModel `json:"models,omitempty"`
	Credential   CodexCredential     `json:"credential"`
}

// CodexCatalogModel 是菜单栏写入 Codex model_catalog_json 的已审核模型元数据。
type CodexCatalogModel struct {
	Model                    string   `json:"model"`
	DisplayName              string   `json:"display_name"`
	Description              string   `json:"description,omitempty"`
	ContextWindow            *int     `json:"context_window,omitempty"`
	MaxOutputTokens          *int     `json:"max_output_tokens,omitempty"`
	DefaultReasoningLevel    string   `json:"default_reasoning_level,omitempty"`
	SupportedReasoningLevels []string `json:"supported_reasoning_levels,omitempty"`
}

type CodexCredential struct {
	KeyID int64  `json:"key_id"`
	Key   string `json:"key"`
}

type CodexEnrollInput struct {
	BaseURL               string `json:"base_url"`
	SupportedPlanVersions []int  `json:"supported_plan_versions"`
	InstallationID        string `json:"installation_id"`
}

type CodexResearchInput struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	DocsURL  string `json:"docs_url"`
}

// CodexRepository 是 Codex 服务对持久化层的最小依赖。
type CodexRepository interface {
	GetSettings(context.Context) (*model.CodexSettings, error)
	SaveSettings(context.Context, *model.CodexSettings) error
	UpdateDefault(context.Context, int64, string) error
	UpdateAnySearchKey(context.Context, string) error
	GetProfile(context.Context, string, string) (*model.CodexModelProfile, error)
	GetProfileByID(context.Context, uint) (*model.CodexModelProfile, error)
	SaveProfile(context.Context, *model.CodexModelProfile) error
	ListProfiles(context.Context) ([]model.CodexModelProfile, error)
	CreateJob(context.Context, *model.CodexResearchJob) error
	SaveJob(context.Context, *model.CodexResearchJob) error
	GetJob(context.Context, string) (*model.CodexResearchJob, error)
	ListJobs(context.Context, int) ([]model.CodexResearchJob, error)
	FailInterruptedJobs(context.Context) error
}

// CodexCompleter 通过 XTokenHub 的模型路由执行一次内部补全。
type CodexCompleter interface {
	Complete(ctx context.Context, modelName, system, user string) (string, error)
}

// CodexSearch 是 AnySearch 的两个受限工具及凭据测试。
type CodexSearch interface {
	Search(ctx context.Context, key, query string, maxResults int) ([]provider.AnySearchResult, error)
	Extract(ctx context.Context, key, url string) (*provider.AnySearchExtract, error)
	Test(ctx context.Context, key string) error
}

// CodexOfficialSource 读取渠道官方模型目录，并从官方文档站抓取可读正文。
type CodexOfficialSource interface {
	ModelMetadata(ctx context.Context, channel model.Channel, modelName string) (*provider.OfficialModelMetadata, error)
	FetchDocument(ctx context.Context, rawURL string) (*provider.AnySearchExtract, error)
}
