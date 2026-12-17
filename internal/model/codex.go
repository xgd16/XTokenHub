package model

import "time"

// Codex 模型研究任务状态。
const (
	CodexResearchQueued    = "queued"
	CodexResearchRunning   = "running"
	CodexResearchSucceeded = "succeeded"
	CodexResearchFailed    = "failed"
	CodexResearchCancelled = "cancelled"
)

// Codex 配置档案审核状态。
const (
	CodexProfilePending  = "pending"
	CodexProfileApproved = "approved"
)

// CodexSettings 是 Web 维护的 Codex 默认设置（单行表）。
// API Key 本体不在此表重复保存，只引用网关密钥；AnySearchKey 是服务端第三方集成凭据。
type CodexSettings struct {
	ID           uint      `gorm:"primaryKey" json:"-"`
	InstanceID   string    `gorm:"size:64;not null" json:"instance_id"`
	DefaultKeyID int64     `gorm:"not null;default:0" json:"default_key_id"`
	DefaultModel string    `gorm:"size:256;not null;default:''" json:"default_model"`
	AnySearchKey string    `gorm:"size:512;not null;default:''" json:"-"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// TableName 固定表名，便于单行设置稳定升级。
func (CodexSettings) TableName() string { return "codex_settings" }

// CodexModelProfile 保存一个 XTokenHub 模型的 Agent 研究结果和管理员审核结论。
// ProposalJSON 是待审核建议，ReviewedJSON 是审核后的最终值；两者均为版本化 JSON。
type CodexModelProfile struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	Provider      string     `gorm:"size:128;not null;uniqueIndex:idx_codex_profile_target" json:"provider"`
	Model         string     `gorm:"size:256;not null;uniqueIndex:idx_codex_profile_target" json:"model"`
	Status        string     `gorm:"size:24;not null;default:pending" json:"status"`
	ProposalJSON  string     `gorm:"type:text;not null;default:''" json:"-"`
	ReviewedJSON  string     `gorm:"type:text;not null;default:''" json:"-"`
	Summary       string     `gorm:"size:2048;not null;default:''" json:"summary"`
	ConflictCount int        `gorm:"not null;default:0" json:"conflict_count"`
	ResearchedAt  *time.Time `json:"researched_at"`
	ReviewedAt    *time.Time `json:"reviewed_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// CodexResearchJob 保存异步 Agent 研究任务。ResultJSON 同时承载服务器档案与本地
// 第三方公开研究结果；本地请求只包含公开模型标识，不接收供应商密钥或 Base URL。
type CodexResearchJob struct {
	ID         string     `gorm:"primaryKey;size:64" json:"id"`
	Scope      string     `gorm:"size:24;not null;index" json:"scope"` // xhub | public
	Provider   string     `gorm:"size:128;not null" json:"provider"`
	Model      string     `gorm:"size:256;not null;index" json:"model"`
	DocsURL    string     `gorm:"size:1024;not null;default:''" json:"docs_url"`
	Status     string     `gorm:"size:24;not null;index" json:"status"`
	Progress   string     `gorm:"size:512;not null;default:''" json:"progress"`
	ResultJSON string     `gorm:"type:text;not null;default:''" json:"-"`
	Error      string     `gorm:"size:2048;not null;default:''" json:"error"`
	Cancelled  bool       `gorm:"not null;default:false" json:"cancelled"`
	ToolCalls  int        `gorm:"not null;default:0" json:"tool_calls"`
	CreatedAt  time.Time  `json:"created_at"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
}
