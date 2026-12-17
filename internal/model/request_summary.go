package model

// RequestSummary 单次网关请求的关键信息摘要。
//
// 这里只保存可从请求结构中解析出的计数与配置，不保存 prompt、消息正文、
// 思考内容或工具参数，避免日志表随上下文体积膨胀。
type RequestSummary struct {
	Model                 string   `json:"model,omitempty"`
	ReasoningEffort       string   `json:"reasoning_effort,omitempty"`
	ReasoningBudgetTokens int64    `json:"reasoning_budget_tokens,omitempty"`
	Stream                bool     `json:"stream"`
	MaxTokens             int64    `json:"max_tokens,omitempty"`
	Temperature           *float64 `json:"temperature,omitempty"`
	TopP                  *float64 `json:"top_p,omitempty"`

	// 模型上下文摘要。
	MessageCount    int  `json:"message_count"`
	SystemPrompt    bool `json:"system_prompt"`
	PayloadBytes    int  `json:"payload_bytes"`
	ToolCallsTurn   int  `json:"tool_calls_turn"`
	ToolCallsTotal  int  `json:"tool_calls_total"`
	ToolResultsTurn int  `json:"tool_results_turn"`
	ToolDefinitions int  `json:"tool_definitions"`

	// ResponseToolCalls 本次模型响应中新发起的工具调用数（流式/非流式均统计）。
	ResponseToolCalls int `json:"response_tool_calls"`
}
