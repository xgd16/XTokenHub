package provider

import (
	"encoding/json"
	"strings"

	"xtokenhub/internal/model"
)

// UsageSource usage 数据来源。
type UsageSource string

const (
	UsageFromUpstream UsageSource = "upstream" // 上游响应报告
	UsageFromEstimate UsageSource = "estimate" // 本地估算兜底
)

// Usage 归一化的 token 用量（三种协议统一字段）。
type Usage struct {
	PromptTokens     int64
	CompletionTokens int64
	TotalTokens      int64
	CachedTokens     int64 // 命中缓存的输入 token
	CacheWriteTokens int64 // 缓存写入 token
	Source           UsageSource
}

// Normalize 补全 total（上游缺省时 prompt+completion）。
func (u Usage) Normalize() Usage {
	if u.TotalTokens == 0 {
		u.TotalTokens = u.PromptTokens + u.CompletionTokens
	}
	return u
}

// usageForClient 将上游 usage 口径转换为客户端协议口径。
//
// 三种协议对输入 token 的统计方式不同：
//   - OpenAI（chat_completions / responses）：input/prompt_tokens 是总输入，
//     cached_tokens 与 cache_write_tokens 已包含在其中；
//   - Anthropic（messages）：input_tokens 只统计未命中/未写入缓存的输入，
//     总输入 = input_tokens + cache_creation_input_tokens + cache_read_input_tokens。
//
// 转换路径必须按客户端协议回写，否则会出现缓存 token 被重复计算或遗漏。
// 上游原值仍由调用方保存，用于日志与计价（usage_style 表示上游口径）。
func usageForClient(client, upstream model.Protocol, u Usage) Usage {
	if client == "" || upstream == "" || client == upstream {
		return u.Normalize()
	}
	out := u
	switch {
	case upstream != model.ProtocolMessages && client == model.ProtocolMessages:
		// OpenAI 总输入 -> Anthropic 非缓存输入。
		out.PromptTokens -= out.CachedTokens + out.CacheWriteTokens
		if out.PromptTokens < 0 {
			out.PromptTokens = 0
		}
	case upstream == model.ProtocolMessages && client != model.ProtocolMessages:
		// Anthropic 非缓存输入 -> OpenAI 总输入。
		out.PromptTokens += out.CachedTokens + out.CacheWriteTokens
	}
	out.TotalTokens = out.PromptTokens + out.CompletionTokens
	return out
}

// ---------- 非流式：按上游协议解析响应体 ----------

type upstreamUsageDetails struct {
	CachedTokens     *int64 `json:"cached_tokens"`
	CacheWriteTokens *int64 `json:"cache_write_tokens"`
}

// upstreamUsage 各协议原始 usage 的宽松载体。
type upstreamUsage struct {
	// openai chat/completions
	PromptTokens     *int64                `json:"prompt_tokens"`
	CompletionTokens *int64                `json:"completion_tokens"`
	TotalTokens      *int64                `json:"total_tokens"`
	PromptDetails    *upstreamUsageDetails `json:"prompt_tokens_details"`

	// openai responses / anthropic messages
	InputTokens  *int64                `json:"input_tokens"`
	OutputTokens *int64                `json:"output_tokens"`
	InputDetails *upstreamUsageDetails `json:"input_tokens_details"`

	// anthropic
	CacheCreation *int64 `json:"cache_creation_input_tokens"`
	CacheRead     *int64 `json:"cache_read_input_tokens"`
}

func (u *upstreamUsage) toUsage() Usage {
	var usage Usage
	usage.Source = UsageFromUpstream
	switch {
	case u.PromptTokens != nil || u.CompletionTokens != nil: // openai chat
		usage.PromptTokens = deref(u.PromptTokens)
		usage.CompletionTokens = deref(u.CompletionTokens)
		usage.TotalTokens = deref(u.TotalTokens)
		if u.PromptDetails != nil {
			usage.CachedTokens = deref(u.PromptDetails.CachedTokens)
			usage.CacheWriteTokens = deref(u.PromptDetails.CacheWriteTokens)
		}
	case u.InputTokens != nil || u.OutputTokens != nil: // responses / messages
		usage.PromptTokens = deref(u.InputTokens)
		usage.CompletionTokens = deref(u.OutputTokens)
		usage.TotalTokens = deref(u.TotalTokens)
		if u.InputDetails != nil {
			usage.CachedTokens = deref(u.InputDetails.CachedTokens)
			if u.CacheCreation == nil {
				usage.CacheWriteTokens = deref(u.InputDetails.CacheWriteTokens)
			}
		}
		if u.CacheRead != nil {
			usage.CachedTokens = deref(u.CacheRead)
		}
		if u.CacheCreation != nil {
			usage.CacheWriteTokens = deref(u.CacheCreation)
		}
	}
	return usage.Normalize()
}

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// ParseUsage 从上游响应体中提取 usage（非流式）。
func ParseUsage(upstreamProto model.Protocol, body []byte) (Usage, bool) {
	var probe struct {
		Usage *upstreamUsage `json:"usage"`
	}
	if err := json.Unmarshal(body, &probe); err != nil || probe.Usage == nil {
		return Usage{}, false
	}
	u := probe.Usage.toUsage()
	return u, u.PromptTokens > 0 || u.CompletionTokens > 0 || u.CachedTokens > 0 || u.CacheWriteTokens > 0
}

// ExtractErrorDetail 从上游错误响应中提取可读信息。
func ExtractErrorDetail(body []byte) string {
	var e struct {
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &e); err != nil || len(e.Error) == 0 {
		if len(body) > 512 {
			return string(body[:512])
		}
		return string(body)
	}
	var detail struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(e.Error, &detail); err == nil && detail.Message != "" {
		return detail.Message
	}
	return string(e.Error)
}

// ---------- 流式：逐事件累积 ----------

// StreamUsageParser 流式统计旁路解析器：逐个喂入上游 SSE data 载荷，
// 结束后 Result() 给出 usage（若上游报告了）与全部 delta 文本（供估算兜底）。
type StreamUsageParser interface {
	// Feed 输入一条 SSE data 载荷（不含 "data: " 前缀）；"[DONE]" 由调用方过滤。
	Feed(data []byte) error
	// Usage 若上游已报告 usage 则返回 true。
	Usage() (Usage, bool)
	// Text 累积的输出文本（不含工具调用参数；估算兜底用）。
	Text() string
	// ArgsText 累积的工具调用参数 JSON 串（估算兜底用）。
	ArgsText() string
	// Reasoning 累积的思考内容（chat reasoning_content / messages thinking）。
	Reasoning() string
	// FinishReason 上游流中报告的结束原因（如 stop/length/end_turn/max_tokens）；
	// 上游未报告时为空串。
	FinishReason() string
}

// NewStreamParser 按上游协议构造流式解析器。
func NewStreamParser(upstreamProto model.Protocol) StreamUsageParser {
	switch upstreamProto {
	case model.ProtocolMessages:
		return &anthropicStreamParser{}
	default:
		return &openaiStreamParser{}
	}
}

// openaiStreamParser 解析 chat/completions 流式 chunk（含 include_usage 尾块）
// 与 responses 流式事件。
type openaiStreamParser struct {
	usage    Usage
	hasUsage bool
	text     strings.Builder
	args     strings.Builder
	reason   strings.Builder
	finish   string
	tools    streamToolTracker
}

func (p *openaiStreamParser) Feed(data []byte) error {
	var chunk struct {
		Usage   *upstreamUsage `json:"usage"`
		Type    string         `json:"type"` // responses 事件类型
		Delta   string         `json:"delta"`
		Choices []struct {
			Delta struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				Refusal          string `json:"refusal"`
				FunctionCall     struct {
					Arguments string `json:"arguments"`
				} `json:"function_call"`
				ToolCalls []struct {
					Function struct {
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"delta"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Response *struct {
			Usage             *upstreamUsage `json:"usage"`
			Status            string         `json:"status"`
			IncompleteDetails *struct {
				Reason string `json:"reason"`
			} `json:"incomplete_details"`
		} `json:"response"`
	}
	if err := json.Unmarshal(data, &chunk); err != nil {
		return nil // 非法块直接跳过，不影响转发
	}
	p.tools.observe(data)
	// chat/completions: choices[].delta.content（工具参数单独累积，不混入文本）
	for _, ch := range chunk.Choices {
		p.text.WriteString(ch.Delta.Content)
		p.reason.WriteString(ch.Delta.ReasoningContent)
		p.text.WriteString(ch.Delta.Refusal)
		p.args.WriteString(ch.Delta.FunctionCall.Arguments)
		for _, tc := range ch.Delta.ToolCalls {
			p.args.WriteString(tc.Function.Arguments)
		}
		if ch.FinishReason != "" {
			p.finish = ch.FinishReason
		}
	}
	// responses: response.output_text.delta / function_call_arguments.delta
	if chunk.Type == "response.output_text.delta" || chunk.Type == "response.refusal.delta" {
		p.text.WriteString(chunk.Delta)
	}
	if chunk.Type == "response.reasoning_summary_text.delta" || chunk.Type == "response.reasoning_text.delta" {
		p.reason.WriteString(chunk.Delta)
	}
	if chunk.Type == "response.function_call_arguments.delta" {
		p.args.WriteString(chunk.Delta)
	}
	if chunk.Type == "response.incomplete" && chunk.Response != nil && chunk.Response.IncompleteDetails != nil {
		switch chunk.Response.IncompleteDetails.Reason {
		case "max_output_tokens":
			p.finish = "length"
		case "content_filter":
			p.finish = "content_filter"
		}
	}
	// responses: response.completed 带 response.usage
	if chunk.Response != nil && chunk.Response.Usage != nil {
		p.usage = chunk.Response.Usage.toUsage()
		p.hasUsage = true
	}
	// chat/completions: 尾块 usage（include_usage）
	if chunk.Usage != nil {
		p.usage = chunk.Usage.toUsage()
		p.hasUsage = true
	}
	return nil
}

func (p *openaiStreamParser) Usage() (Usage, bool) { return p.usage, p.hasUsage }
func (p *openaiStreamParser) Text() string         { return p.text.String() }
func (p *openaiStreamParser) ArgsText() string     { return p.args.String() }
func (p *openaiStreamParser) Reasoning() string    { return p.reason.String() }
func (p *openaiStreamParser) FinishReason() string { return p.finish }
func (p *openaiStreamParser) ResponseToolCalls() int {
	return p.tools.total()
}

// anthropicStreamParser 解析 messages 流式事件：
// message_start(input_tokens/cache_read) / content_block_delta(text) / message_delta(output_tokens)。
type anthropicStreamParser struct {
	usage    Usage
	hasUsage bool
	text     strings.Builder
	args     strings.Builder
	reason   strings.Builder
	finish   string
	tools    streamToolTracker
}

func (p *anthropicStreamParser) Feed(data []byte) error {
	var ev struct {
		Type  string `json:"type"`
		Delta struct {
			Text        string `json:"text"`
			Thinking    string `json:"thinking"`
			Type        string `json:"type"`
			PartialJSON string `json:"partial_json"`
			StopReason  string `json:"stop_reason"`
		} `json:"delta"`
		Message *struct {
			Usage *upstreamUsage `json:"usage"`
		} `json:"message"`
		Usage *upstreamUsage `json:"usage"`
	}
	if err := json.Unmarshal(data, &ev); err != nil {
		return nil
	}
	p.tools.observe(data)
	switch ev.Type {
	case "content_block_delta":
		switch ev.Delta.Type {
		case "thinking_delta":
			p.reason.WriteString(ev.Delta.Thinking)
		case "signature_delta":
			// 上游签名无需计入文本或思考内容。
		case "input_json_delta":
			p.args.WriteString(ev.Delta.PartialJSON)
		default:
			p.text.WriteString(ev.Delta.Text)
			p.args.WriteString(ev.Delta.PartialJSON)
		}
	case "message_start":
		if ev.Message != nil && ev.Message.Usage != nil {
			u := ev.Message.Usage.toUsage()
			p.usage.PromptTokens = u.PromptTokens
			p.usage.CachedTokens = u.CachedTokens
			p.usage.CacheWriteTokens = u.CacheWriteTokens
			p.hasUsage = true
		}
	case "message_delta":
		if ev.Delta.StopReason != "" {
			p.finish = ev.Delta.StopReason
		}
		if ev.Usage != nil {
			u := ev.Usage.toUsage()
			if ev.Usage.InputTokens != nil {
				p.usage.PromptTokens = u.PromptTokens
			}
			if ev.Usage.CacheRead != nil {
				p.usage.CachedTokens = u.CachedTokens
			}
			if ev.Usage.CacheCreation != nil {
				p.usage.CacheWriteTokens = u.CacheWriteTokens
			}
			if ev.Usage.OutputTokens != nil {
				p.usage.CompletionTokens = u.CompletionTokens
			}
			p.usage.TotalTokens = p.usage.PromptTokens + p.usage.CompletionTokens
			p.hasUsage = true
		}
	}
	return nil
}

func (p *anthropicStreamParser) Usage() (Usage, bool) {
	if p.hasUsage {
		p.usage.Source = UsageFromUpstream
	}
	u := p.usage.Normalize()
	return u, p.hasUsage
}
func (p *anthropicStreamParser) Text() string     { return p.text.String() }
func (p *anthropicStreamParser) ArgsText() string { return p.args.String() }
func (p *anthropicStreamParser) Reasoning() string {
	return p.reason.String()
}
func (p *anthropicStreamParser) FinishReason() string {
	return p.finish
}
func (p *anthropicStreamParser) ResponseToolCalls() int {
	return p.tools.total()
}
