package provider

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"xtokenhub/internal/model"
)

// ---------- 中间表示：三种协议的会话公共形态 ----------
// 承载文本、图片、思考内容、函数工具定义/调用/结果与常用采样参数。

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool" // 工具结果消息（chat: role=tool；responses: function_call_output）
)

// ToolDef 工具定义（统一扁平形态；Parameters 为 JSON Schema 对象）。
type ToolDef struct {
	Name        string
	Description string
	Parameters  json.RawMessage
	Strict      *bool
}

// ToolCall 模型发起的工具调用；Arguments 为参数 JSON 串。
type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

// ToolChoice 统一形态：auto/none/required，或 Mode="function" 指定函数。
type ToolChoice struct {
	Mode string
	Name string
}

// PartType 消息内容块类型。
type PartType string

const (
	PartText  PartType = "text"
	PartImage PartType = "image"
)

// ContentPart 归一化消息内容块；图片统一存为 data URL 或 http(s) URL。
type ContentPart struct {
	Type     PartType
	Text     string
	ImageURL string
	Detail   string
}

// Conversation 归一化会话。
type Conversation struct {
	System   string
	Messages []Message
}

// Message 归一化消息。
type Message struct {
	Role       Role
	Text       string
	Parts      []ContentPart // 含图片时保留内容块顺序；纯文本消息可仅用 Text
	Reasoning  string        // chat: reasoning_content；messages: thinking block 文本
	ToolCalls  []ToolCall    // assistant 消息附带的工具调用
	ToolCallID string        // tool 消息对应的调用 ID
}

// ReqParams 常用采样参数与工具配置。
type ReqParams struct {
	Model       string     `json:"-"`
	MaxTokens   int64      `json:"-"`
	Temperature *float64   `json:"-"`
	TopP        *float64   `json:"-"`
	Stop        []string   `json:"-"`
	Stream      bool       `json:"-"`
	Tools       []ToolDef  `json:"-"`
	ToolChoice  ToolChoice `json:"-"`
	// ParallelToolCalls 为 false 时禁止同轮并行工具调用（nil = 未显式指定）。
	ParallelToolCalls *bool `json:"-"`
	// Reasoning 归一化后的思维档位串（如 low/high/max，空 = 未携带）。
	// 仅 chat 上游回写为 reasoning_effort，再由出站改写引擎翻译成 thinking 开关。
	Reasoning string `json:"-"`
	// ReasoningLabel / ReasoningBudgetTokens 仅用于请求摘要展示，不参与协议转换。
	// Anthropic 标准 thinking 的 enabled/disabled 与 budget_tokens 无法直接映射成档位，
	// 因此与 Reasoning 分开保留。
	ReasoningLabel        string `json:"-"`
	ReasoningBudgetTokens int64  `json:"-"`
}

// FullText 会话全部文本（用于估算输入 token）。
func (c *Conversation) FullText() string {
	var b strings.Builder
	if c.System != "" {
		b.WriteString(c.System)
		b.WriteString("\n")
	}
	for _, m := range c.Messages {
		if m.Reasoning != "" {
			b.WriteString(m.Reasoning)
			b.WriteString("\n")
		}
		b.WriteString(m.Text)
		b.WriteString("\n")
		for _, tc := range m.ToolCalls {
			b.WriteString(tc.Name)
			b.WriteString(" ")
			b.WriteString(tc.Arguments)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func hasImagePart(parts []ContentPart) bool {
	for _, p := range parts {
		if p.Type == PartImage && p.ImageURL != "" {
			return true
		}
	}
	return false
}

// messageParts 返回消息的有效内容块；纯文本消息自动退化为单个 text part。
func messageParts(m Message) []ContentPart {
	if len(m.Parts) > 0 {
		out := make([]ContentPart, 0, len(m.Parts))
		for _, p := range m.Parts {
			if p.Type == PartText && p.Text == "" {
				continue
			}
			if p.Type == PartImage && p.ImageURL == "" {
				continue
			}
			out = append(out, p)
		}
		if len(out) > 0 {
			return out
		}
	}
	if m.Text == "" {
		return nil
	}
	return []ContentPart{{Type: PartText, Text: m.Text}}
}

// thinkingSignature 为转换后的 Anthropic thinking block 生成协议要求的 opaque signature。
// 它只用于满足客户端协议结构；回传到 OpenAI Chat 上游时仅使用 thinking 文本。
func thinkingSignature(text string) string {
	sum := sha256.Sum256([]byte("xtokenhub-thinking-v1:" + text))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// ValidateRequest 校验入站请求体并可解析性（不做协议转换时也用于 fail-fast）。
func ValidateRequest(p model.Protocol, body []byte) error {
	switch p {
	case model.ProtocolChatCompletions:
		var req struct {
			Messages []json.RawMessage `json:"messages"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return fmt.Errorf("非法 JSON: %w", err)
		}
		if len(req.Messages) == 0 {
			return fmt.Errorf("messages 不能为空")
		}
	case model.ProtocolResponses:
		var req struct {
			Input json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal(body, &req); err != nil || len(req.Input) == 0 {
			return fmt.Errorf("input 不能为空")
		}
	case model.ProtocolMessages:
		var req struct {
			Messages  []json.RawMessage `json:"messages"`
			MaxTokens *int64            `json:"max_tokens"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return fmt.Errorf("非法 JSON: %w", err)
		}
		if len(req.Messages) == 0 {
			return fmt.Errorf("messages 不能为空")
		}
		if req.MaxTokens == nil {
			return fmt.Errorf("max_tokens 为必填(anthropic 协议)")
		}
	default:
		return errUnsupportedProtocol(p)
	}
	return nil
}

// ---------- 入站请求解析 ----------

func contentToText(v json.RawMessage) string {
	if len(v) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return s
	}
	// content parts 数组：拼接 text 段
	var parts []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Refusal string `json:"refusal"`
	}
	if err := json.Unmarshal(v, &parts); err == nil {
		var b strings.Builder
		for _, p := range parts {
			text := p.Text
			if text == "" {
				text = p.Refusal
			}
			if text != "" {
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				b.WriteString(text)
			}
		}
		return b.String()
	}
	return ""
}

// parseOpenAIImage 解析 chat image_url（对象/字符串）与 responses input_image 的图片字段。
func parseOpenAIImage(v json.RawMessage, topDetail string) (string, string) {
	if len(v) == 0 || string(v) == "null" {
		return "", ""
	}
	detail := topDetail
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return s, detail
	}
	var obj struct {
		URL    string `json:"url"`
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(v, &obj); err == nil {
		if detail == "" {
			detail = obj.Detail
		}
		return obj.URL, detail
	}
	return "", ""
}

// parseOpenAIContent 解析 chat/responses 的消息内容，保留文本与图片的顺序。
// 仅文本内容仍走 m.Text（既有拼接口径）；出现图片时额外携带 Parts。
func parseOpenAIContent(v json.RawMessage) (string, []ContentPart) {
	if len(v) == 0 || string(v) == "null" {
		return "", nil
	}
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return s, nil
	}
	var parts []struct {
		Type     string          `json:"type"`
		Text     string          `json:"text"`
		Refusal  string          `json:"refusal"`
		ImageURL json.RawMessage `json:"image_url"`
		Detail   string          `json:"detail"`
		FileData string          `json:"file_data"`
	}
	if err := json.Unmarshal(v, &parts); err != nil {
		return "", nil
	}
	var texts []string
	all := make([]ContentPart, 0, len(parts))
	hasImage := false
	for _, p := range parts {
		switch p.Type {
		case "text", "input_text", "output_text":
			if p.Text == "" {
				continue
			}
			texts = append(texts, p.Text)
			all = append(all, ContentPart{Type: PartText, Text: p.Text})
		case "refusal":
			text := p.Refusal
			if text == "" {
				text = p.Text
			}
			if text == "" {
				continue
			}
			texts = append(texts, text)
			all = append(all, ContentPart{Type: PartText, Text: text})
		case "image_url", "input_image":
			url, detail := parseOpenAIImage(p.ImageURL, p.Detail)
			if url == "" {
				continue
			}
			hasImage = true
			all = append(all, ContentPart{Type: PartImage, ImageURL: url, Detail: detail})
		case "file":
			// DeepSeek 兼容的 inline file_data（data URL）可等价为图片输入。
			if strings.HasPrefix(p.FileData, "data:image/") {
				hasImage = true
				all = append(all, ContentPart{Type: PartImage, ImageURL: p.FileData})
			}
		}
	}
	text := strings.Join(texts, "\n")
	if hasImage {
		return text, all
	}
	return text, nil
}

type anthropicImageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
	URL       string `json:"url"`
}

// anthropicImageURL 将 Anthropic image.source 归一为 data URL 或外部 URL。
func anthropicImageURL(src *anthropicImageSource) string {
	if src == nil {
		return ""
	}
	switch src.Type {
	case "base64":
		if src.Data == "" {
			return ""
		}
		mediaType := src.MediaType
		if mediaType == "" {
			mediaType = "image/png"
		}
		return "data:" + mediaType + ";base64," + src.Data
	case "url":
		return src.URL
	default:
		if src.URL != "" {
			return src.URL
		}
		if src.Data != "" {
			mediaType := src.MediaType
			if mediaType == "" {
				mediaType = "image/png"
			}
			return "data:" + mediaType + ";base64," + src.Data
		}
	}
	return ""
}

// parseAnthropicImageContent 解析 tool_result 的 string / content blocks（text + image）。
func parseAnthropicImageContent(v json.RawMessage) (string, []ContentPart) {
	if len(v) == 0 || string(v) == "null" {
		return "", nil
	}
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return s, nil
	}
	var blocks []struct {
		Type   string                `json:"type"`
		Text   string                `json:"text"`
		Source *anthropicImageSource `json:"source"`
	}
	if err := json.Unmarshal(v, &blocks); err != nil {
		return "", nil
	}
	var texts []string
	all := make([]ContentPart, 0, len(blocks))
	hasImage := false
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if b.Text == "" {
				continue
			}
			texts = append(texts, b.Text)
			all = append(all, ContentPart{Type: PartText, Text: b.Text})
		case "image":
			url := anthropicImageURL(b.Source)
			if url == "" {
				continue
			}
			hasImage = true
			all = append(all, ContentPart{Type: PartImage, ImageURL: url})
		}
	}
	text := strings.Join(texts, "\n")
	if hasImage {
		return text, all
	}
	return text, nil
}

// ParseRequest 将入站请求解析为中间表示。
func ParseRequest(p model.Protocol, body []byte) (Conversation, ReqParams, error) {
	switch p {
	case model.ProtocolChatCompletions:
		return parseOpenAIChatRequest(body)
	case model.ProtocolResponses:
		return parseResponsesRequest(body)
	case model.ProtocolMessages:
		return parseAnthropicRequest(body)
	default:
		return Conversation{}, ReqParams{}, errUnsupportedProtocol(p)
	}
}

func parseOpenAIChatRequest(body []byte) (Conversation, ReqParams, error) {
	var req struct {
		Model               string          `json:"model"`
		Messages            []openAIMessage `json:"messages"`
		MaxTokens           *int64          `json:"max_tokens"`
		MaxCompletionTokens *int64          `json:"max_completion_tokens"`
		Temperature         *float64        `json:"temperature"`
		TopP                *float64        `json:"top_p"`
		ParallelToolCalls   *bool           `json:"parallel_tool_calls"`
		Stop                json.RawMessage `json:"stop"`
		Stream              bool            `json:"stream"`
		Tools               []struct {
			Type     string `json:"type"`
			Function struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
				Strict      *bool           `json:"strict"`
			} `json:"function"`
		} `json:"tools"`
		ToolChoice      json.RawMessage `json:"tool_choice"`
		ReasoningEffort string          `json:"reasoning_effort"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return Conversation{}, ReqParams{}, fmt.Errorf("解析 openai 请求: %w", err)
	}
	var conv Conversation
	for _, m := range req.Messages {
		text, parts := parseOpenAIContent(m.Content)
		if text == "" && m.Refusal != "" {
			text = m.Refusal
		}
		switch m.Role {
		case "system", "developer":
			if conv.System != "" {
				conv.System += "\n"
			}
			conv.System += text
		case "assistant":
			msg := Message{Role: RoleAssistant, Text: text, Parts: parts, Reasoning: m.ReasoningContent}
			for _, tc := range m.ToolCalls {
				// 标准的客户端函数调用 type=function；custom tool call 在
				// Anthropic/旧版 Chat 上游没有等价结构，跳过而不是写空函数名。
				if (tc.Type != "" && tc.Type != "function") || tc.Function.Name == "" {
					continue
				}
				msg.ToolCalls = append(msg.ToolCalls, ToolCall{ID: tc.ID, Name: tc.Function.Name, Arguments: tc.Function.Arguments})
			}
			if m.FunctionCall != nil && m.FunctionCall.Name != "" {
				msg.ToolCalls = append(msg.ToolCalls, ToolCall{
					Name: m.FunctionCall.Name, Arguments: m.FunctionCall.Arguments,
				})
			}
			if text == "" && !hasImagePart(parts) && msg.Reasoning == "" && len(msg.ToolCalls) == 0 {
				continue
			}
			conv.Messages = append(conv.Messages, msg)
		case "tool":
			if m.ToolCallID == "" {
				// 缺 tool_call_id 无法与调用配对，发往上游会被拒绝：跳过
				continue
			}
			conv.Messages = append(conv.Messages, Message{Role: RoleTool, Text: text, Parts: parts, ToolCallID: m.ToolCallID})
		case "function":
			// 旧版函数消息：无 tool_call_id，按文本归一为 user
			if text == "" {
				continue
			}
			conv.Messages = append(conv.Messages, Message{Role: RoleUser, Text: text})
		default:
			conv.Messages = append(conv.Messages, Message{Role: RoleUser, Text: text, Parts: parts})
		}
	}
	maxTokens := deref(req.MaxTokens)
	if req.MaxCompletionTokens != nil && *req.MaxCompletionTokens > 0 {
		maxTokens = *req.MaxCompletionTokens
	}
	params := ReqParams{
		Model: req.Model, MaxTokens: maxTokens, Temperature: req.Temperature,
		TopP: req.TopP, Stop: rawToStrings(req.Stop), Stream: req.Stream,
		ToolChoice:        parseToolChoice(req.ToolChoice),
		ParallelToolCalls: req.ParallelToolCalls,
		Reasoning:         model.NormalizeTier(req.ReasoningEffort),
		ReasoningLabel:    model.NormalizeTier(req.ReasoningEffort),
	}
	for _, t := range req.Tools {
		if t.Type != "" && t.Type != "function" {
			continue
		}
		if t.Function.Name == "" {
			continue
		}
		params.Tools = append(params.Tools, ToolDef{
			Name: t.Function.Name, Description: t.Function.Description,
			Parameters: t.Function.Parameters, Strict: t.Function.Strict,
		})
	}
	return conv, params, nil
}

type openAIMessage struct {
	Role             string          `json:"role"`
	Content          json.RawMessage `json:"content"`
	ReasoningContent string          `json:"reasoning_content"`
	Refusal          string          `json:"refusal"`
	ToolCalls        []struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
	FunctionCall *struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function_call"`
	ToolCallID string `json:"tool_call_id"`
}

// parseToolChoice 解析 chat/responses 的 tool_choice（字符串或对象指定函数）。
func parseToolChoice(v json.RawMessage) ToolChoice {
	if len(v) == 0 {
		return ToolChoice{}
	}
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		switch s {
		case "auto", "none", "required", "any":
			return ToolChoice{Mode: s}
		}
		return ToolChoice{}
	}
	var o struct {
		Type     string `json:"type"`
		Name     string `json:"name"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if json.Unmarshal(v, &o) == nil {
		switch o.Type {
		case "function":
			name := o.Name
			if name == "" {
				name = o.Function.Name
			}
			return ToolChoice{Mode: "function", Name: name}
		case "auto", "none", "required", "any":
			return ToolChoice{Mode: o.Type}
		}
	}
	return ToolChoice{}
}

func parseResponsesRequest(body []byte) (Conversation, ReqParams, error) {
	var req struct {
		Model             string          `json:"model"`
		Input             json.RawMessage `json:"input"`
		Instructions      string          `json:"instructions"`
		MaxOutputTokens   *int64          `json:"max_output_tokens"`
		Temperature       *float64        `json:"temperature"`
		TopP              *float64        `json:"top_p"`
		ParallelToolCalls *bool           `json:"parallel_tool_calls"`
		Stream            bool            `json:"stream"`
		Tools             []struct {
			Type        string          `json:"type"`
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Parameters  json.RawMessage `json:"parameters"`
			Strict      *bool           `json:"strict"`
		} `json:"tools"`
		ToolChoice json.RawMessage `json:"tool_choice"`
		Reasoning  *struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return Conversation{}, ReqParams{}, fmt.Errorf("解析 responses 请求: %w", err)
	}
	var conv Conversation
	conv.System = req.Instructions
	// input: string 或 items 数组（message/function_call/function_call_output 等）
	var s string
	if err := json.Unmarshal(req.Input, &s); err == nil {
		conv.Messages = append(conv.Messages, Message{Role: RoleUser, Text: s})
	} else {
		var items []struct {
			Type      string          `json:"type"`
			Role      string          `json:"role"`
			Content   json.RawMessage `json:"content"`
			CallID    string          `json:"call_id"`
			Name      string          `json:"name"`
			Arguments string          `json:"arguments"`
			Output    json.RawMessage `json:"output"`
		}
		if err := json.Unmarshal(req.Input, &items); err != nil {
			return Conversation{}, ReqParams{}, fmt.Errorf("input 须为 string 或 items 数组")
		}
		for _, it := range items {
			switch it.Type {
			case "function_call":
				// assistant 侧历史工具调用
				if it.CallID == "" && it.Name == "" {
					continue
				}
				call := ToolCall{ID: it.CallID, Name: it.Name, Arguments: it.Arguments}
				// 同一条 assistant 回复可能由 message + 多个 function_call 条目组成；
				// 合并进上一条 assistant 消息，写 chat 时才能形成单条 tool_calls 批次。
				if n := len(conv.Messages); n > 0 && conv.Messages[n-1].Role == RoleAssistant {
					conv.Messages[n-1].ToolCalls = append(conv.Messages[n-1].ToolCalls, call)
				} else {
					conv.Messages = append(conv.Messages, Message{Role: RoleAssistant, ToolCalls: []ToolCall{call}})
				}
			case "function_call_output":
				// user 侧工具结果（output 为字符串或 content parts）；缺 call_id 无法配对：跳过
				if it.CallID == "" {
					continue
				}
				text, parts := parseOpenAIContent(it.Output)
				conv.Messages = append(conv.Messages, Message{Role: RoleTool, Text: text, Parts: parts, ToolCallID: it.CallID})
			case "", "message":
				text, parts := parseOpenAIContent(it.Content)
				switch it.Role {
				case "system", "developer":
					if text != "" {
						if conv.System != "" {
							conv.System += "\n"
						}
						conv.System += text
					}
				case "assistant":
					if text != "" || hasImagePart(parts) {
						conv.Messages = append(conv.Messages, Message{Role: RoleAssistant, Text: text, Parts: parts})
					}
				default:
					conv.Messages = append(conv.Messages, Message{Role: RoleUser, Text: text, Parts: parts})
				}
			default:
				// reasoning / item_reference 等非文本条目：跳过
			}
		}
	}
	if len(conv.Messages) == 0 {
		return Conversation{}, ReqParams{}, fmt.Errorf("input 不能为空")
	}
	params := ReqParams{
		Model: req.Model, MaxTokens: deref(req.MaxOutputTokens),
		Temperature: req.Temperature, TopP: req.TopP, Stream: req.Stream,
		ToolChoice: parseToolChoice(req.ToolChoice), ParallelToolCalls: req.ParallelToolCalls,
	}
	if req.Reasoning != nil {
		params.Reasoning = model.NormalizeTier(req.Reasoning.Effort)
		params.ReasoningLabel = params.Reasoning
	}
	for _, t := range req.Tools {
		// responses 工具定义为扁平形态；web_search/file_search 等内置工具不映射
		if t.Name == "" || (t.Type != "" && t.Type != "function") {
			continue
		}
		params.Tools = append(params.Tools, ToolDef{Name: t.Name, Description: t.Description, Parameters: t.Parameters, Strict: t.Strict})
	}
	return conv, params, nil
}

func parseAnthropicRequest(body []byte) (Conversation, ReqParams, error) {
	var req struct {
		Model    string          `json:"model"`
		System   json.RawMessage `json:"system"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		MaxTokens   int64    `json:"max_tokens"`
		Temperature *float64 `json:"temperature"`
		TopP        *float64 `json:"top_p"`
		Stop        []string `json:"stop_sequences"`
		Stream      bool     `json:"stream"`
		Tools       []struct {
			Type        string          `json:"type"`
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"input_schema"`
			Strict      *bool           `json:"strict"`
		} `json:"tools"`
		ToolChoice *struct {
			Type                   string `json:"type"`
			Name                   string `json:"name"`
			DisableParallelToolUse *bool  `json:"disable_parallel_tool_use"`
		} `json:"tool_choice"`
		Thinking *struct {
			Type         string `json:"type"`
			BudgetTokens int64  `json:"budget_tokens"`
		} `json:"thinking"`
		OutputConfig *struct {
			Effort string `json:"effort"`
		} `json:"output_config"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return Conversation{}, ReqParams{}, fmt.Errorf("解析 anthropic 请求: %w", err)
	}
	var conv Conversation
	conv.System = contentToText(req.System)
	if conv.System == "" && len(req.System) > 0 {
		_ = json.Unmarshal(req.System, &conv.System)
	}
	for _, m := range req.Messages {
		role := RoleUser
		if m.Role == "assistant" {
			role = RoleAssistant
		}
		var text string
		var parts []ContentPart
		var reasoning strings.Builder
		var calls []ToolCall
		var results []Message
		var s string
		if err := json.Unmarshal(m.Content, &s); err == nil {
			text = s // content 为纯字符串的宽松兼容
		} else {
			var blocks []struct {
				Type      string                `json:"type"`
				Text      string                `json:"text"`
				Thinking  string                `json:"thinking"`
				Signature string                `json:"signature"`
				ID        string                `json:"id"`
				Name      string                `json:"name"`
				Input     json.RawMessage       `json:"input"`
				ToolUseID string                `json:"tool_use_id"`
				Content   json.RawMessage       `json:"content"`
				Source    *anthropicImageSource `json:"source"`
			}
			if err := json.Unmarshal(m.Content, &blocks); err != nil {
				continue
			}
			for _, b := range blocks {
				switch b.Type {
				case "text":
					if text != "" {
						text += "\n"
					}
					text += b.Text
					if b.Text != "" {
						parts = append(parts, ContentPart{Type: PartText, Text: b.Text})
					}
				case "image":
					if imageURL := anthropicImageURL(b.Source); imageURL != "" {
						parts = append(parts, ContentPart{Type: PartImage, ImageURL: imageURL})
					}
				case "thinking":
					if b.Thinking != "" {
						reasoning.WriteString(b.Thinking)
					}
				case "tool_use":
					if b.ID == "" && b.Name == "" {
						continue
					}
					calls = append(calls, ToolCall{ID: b.ID, Name: b.Name, Arguments: argsFromRaw(b.Input)})
				case "tool_result":
					if b.ToolUseID == "" {
						// 缺 tool_use_id 无法与调用配对：跳过
						continue
					}
					rtext, rparts := parseAnthropicImageContent(b.Content)
					results = append(results, Message{Role: RoleTool, Text: rtext, Parts: rparts, ToolCallID: b.ToolUseID})
				}
			}
		}
		if role == RoleAssistant {
			if text == "" && !hasImagePart(parts) && reasoning.Len() == 0 && len(calls) == 0 {
				continue
			}
			msg := Message{Role: RoleAssistant, Text: text, Reasoning: reasoning.String(), ToolCalls: calls}
			if hasImagePart(parts) {
				msg.Parts = parts
			}
			conv.Messages = append(conv.Messages, msg)
		} else {
			// tool_result 须紧跟 assistant 工具调用之后（chat 上游要求 tool 消息成对），
			// 故先产出 tool 结果消息，再产出本轮 user 文本
			conv.Messages = append(conv.Messages, results...)
			if text != "" || hasImagePart(parts) {
				msg := Message{Role: RoleUser, Text: text}
				if hasImagePart(parts) {
					msg.Parts = parts
				}
				conv.Messages = append(conv.Messages, msg)
			}
		}
	}
	params := ReqParams{Model: req.Model, MaxTokens: req.MaxTokens, Temperature: req.Temperature, TopP: req.TopP, Stop: req.Stop, Stream: req.Stream}
	// thinking.type 伪档位（客户端把档位串塞进 type）按档位处理；
	// 标准 enabled/disabled 是真实 thinking 配置，不在此转换（透传路径原样保留）。
	reasoningLabel := ""
	if req.OutputConfig != nil && strings.TrimSpace(req.OutputConfig.Effort) != "" {
		reasoningLabel = model.NormalizeTier(req.OutputConfig.Effort)
	}
	if req.Thinking != nil {
		thinkingType := model.NormalizeTier(req.Thinking.Type)
		params.ReasoningBudgetTokens = req.Thinking.BudgetTokens
		if model.IsReasoningTier(req.Thinking.Type) {
			params.Reasoning = thinkingType
			reasoningLabel = thinkingType
		} else if reasoningLabel == "" {
			reasoningLabel = thinkingType
		}
	}
	if reasoningLabel == "" {
		reasoningLabel = params.Reasoning
	}
	params.ReasoningLabel = reasoningLabel
	for _, t := range req.Tools {
		// 只映射客户端自定义工具；web_search / bash / text_editor 等
		// 服务端内置工具在其他协议中没有等价语义，不能伪装成函数工具。
		if t.Name == "" || (t.Type != "" && t.Type != "custom") {
			continue
		}
		params.Tools = append(params.Tools, ToolDef{Name: t.Name, Description: t.Description, Parameters: t.InputSchema, Strict: t.Strict})
	}
	if req.ToolChoice != nil {
		switch req.ToolChoice.Type {
		case "auto", "none":
			params.ToolChoice = ToolChoice{Mode: req.ToolChoice.Type}
		case "any":
			params.ToolChoice = ToolChoice{Mode: "required"}
		case "tool":
			params.ToolChoice = ToolChoice{Mode: "function", Name: req.ToolChoice.Name}
		}
		if req.ToolChoice.DisableParallelToolUse != nil {
			params.ParallelToolCalls = boolPtr(!*req.ToolChoice.DisableParallelToolUse)
		}
	}
	return conv, params, nil
}

// argsFromRaw 工具参数对象转 JSON 串（null/缺失归为空串）。
func argsFromRaw(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	return s
}

func rawToStrings(v json.RawMessage) []string {
	trimmed := strings.TrimSpace(string(v))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		if s == "" {
			return nil
		}
		return []string{s}
	}
	var arr []string
	if err := json.Unmarshal(v, &arr); err == nil {
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if item != "" {
				out = append(out, item)
			}
		}
		return out
	}
	return nil
}

// openAIContentForMessage 生成 OpenAI Chat 的 content。
// 纯文本保持字符串形态；含图片时按原顺序输出 text / image_url 内容块。
func openAIContentForMessage(m Message) (any, bool) {
	parts := messageParts(m)
	if !hasImagePart(parts) {
		return m.Text, false
	}
	blocks := make([]map[string]any, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case PartText:
			if p.Text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": p.Text})
			}
		case PartImage:
			img := map[string]any{"url": p.ImageURL}
			if p.Detail != "" {
				img["detail"] = p.Detail
			}
			blocks = append(blocks, map[string]any{"type": "image_url", "image_url": img})
		}
	}
	return blocks, true
}

func anthropicImageBlock(p ContentPart) map[string]any {
	if p.Type != PartImage || p.ImageURL == "" {
		return nil
	}
	if strings.HasPrefix(p.ImageURL, "data:") {
		rest := strings.TrimPrefix(p.ImageURL, "data:")
		meta, data, ok := strings.Cut(rest, ",")
		if !ok || data == "" {
			return nil
		}
		mediaType, encoding, _ := strings.Cut(meta, ";")
		if mediaType == "" {
			mediaType = "image/png"
		}
		if strings.EqualFold(encoding, "base64") {
			return map[string]any{
				"type": "image",
				"source": map[string]any{
					"type":       "base64",
					"media_type": mediaType,
					"data":       data,
				},
			}
		}
	}
	return map[string]any{
		"type":   "image",
		"source": map[string]any{"type": "url", "url": p.ImageURL},
	}
}

// anthropicContentBlocks 将消息内容转为 Anthropic content block 数组。
// allowEmptyText 用于保留历史上空 user 文本写入单个空 text block 的行为。
func anthropicContentBlocks(m Message, allowEmptyText bool) []map[string]any {
	parts := messageParts(m)
	blocks := make([]map[string]any, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case PartText:
			if p.Text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": p.Text})
			}
		case PartImage:
			if block := anthropicImageBlock(p); block != nil {
				blocks = append(blocks, block)
			}
		}
	}
	if len(blocks) == 0 && allowEmptyText {
		blocks = append(blocks, map[string]any{"type": "text", "text": m.Text})
	}
	return blocks
}

// ---------- 上游请求序列化 ----------

// WriteUpstreamRequest 将中间表示序列化为上游协议请求体。
func WriteUpstreamRequest(up model.Protocol, conv Conversation, params ReqParams, upstreamModel string) ([]byte, error) {
	switch up {
	case model.ProtocolChatCompletions:
		return writeOpenAIChatUpstream(conv, params, upstreamModel)
	case model.ProtocolMessages:
		return writeAnthropicUpstream(conv, params, upstreamModel)
	case model.ProtocolResponses:
		// 上游为 responses 协议时仅支持原生透传（不做向 responses 的转换写入）
		return nil, fmt.Errorf("转换路径不支持 responses 上游，请使用原生渠道")
	default:
		return nil, errUnsupportedProtocol(up)
	}
}

func writeOpenAIChatUpstream(conv Conversation, params ReqParams, upstreamModel string) ([]byte, error) {
	msgs := make([]map[string]any, 0, len(conv.Messages)+1)
	if conv.System != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": conv.System})
	}
	for _, m := range conv.Messages {
		switch m.Role {
		case RoleTool:
			content, _ := openAIContentForMessage(m)
			msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": m.ToolCallID, "content": content})
		case RoleAssistant:
			msg := map[string]any{"role": "assistant"}
			content, hasImage := openAIContentForMessage(m)
			if hasImage || m.Text != "" {
				msg["content"] = content
			} else {
				msg["content"] = nil
			}
			if m.Reasoning != "" {
				msg["reasoning_content"] = m.Reasoning
			}
			if len(m.ToolCalls) > 0 {
				tcs := make([]map[string]any, 0, len(m.ToolCalls))
				for i, tc := range m.ToolCalls {
					id := tc.ID
					if id == "" {
						id = fmt.Sprintf("call_%d", i+1)
					}
					tcs = append(tcs, map[string]any{"id": id, "type": "function",
						"function": map[string]any{"name": tc.Name, "arguments": tc.Arguments}})
				}
				msg["tool_calls"] = tcs
			}
			msgs = append(msgs, msg)
		default:
			content, _ := openAIContentForMessage(m)
			msgs = append(msgs, map[string]any{"role": string(m.Role), "content": content})
		}
	}
	out := map[string]any{
		"model":    upstreamModel,
		"messages": msgs,
	}
	if len(params.Tools) > 0 {
		tools := make([]map[string]any, 0, len(params.Tools))
		for _, t := range params.Tools {
			fn := map[string]any{"name": t.Name}
			if t.Description != "" {
				fn["description"] = t.Description
			}
			if len(t.Parameters) > 0 && string(t.Parameters) != "null" {
				fn["parameters"] = t.Parameters
			}
			if t.Strict != nil {
				fn["strict"] = *t.Strict
			}
			tools = append(tools, map[string]any{"type": "function", "function": fn})
		}
		out["tools"] = tools
	}
	if params.ParallelToolCalls != nil {
		out["parallel_tool_calls"] = *params.ParallelToolCalls
	}
	switch params.ToolChoice.Mode {
	case "auto", "none", "required":
		out["tool_choice"] = params.ToolChoice.Mode
	case "function":
		out["tool_choice"] = map[string]any{"type": "function", "function": map[string]any{"name": params.ToolChoice.Name}}
	}
	if params.MaxTokens > 0 {
		out["max_tokens"] = params.MaxTokens
	}
	if params.Temperature != nil {
		out["temperature"] = *params.Temperature
	}
	if params.TopP != nil {
		out["top_p"] = *params.TopP
	}
	if len(params.Stop) > 0 {
		if len(params.Stop) == 1 {
			out["stop"] = params.Stop[0]
		} else {
			out["stop"] = params.Stop
		}
	}
	// 思维档位回写：档位能力上游（OpenAI/DeepSeek 等）原生可用；
	// 仅认 thinking 开关的上游由网关出站改写引擎按规则翻译（见 reasoning.go）。
	if params.Reasoning != "" {
		out["reasoning_effort"] = params.Reasoning
	}
	if params.Stream {
		out["stream"] = true
		out["stream_options"] = map[string]any{"include_usage": true}
	}
	return json.Marshal(out)
}

func writeAnthropicUpstream(conv Conversation, params ReqParams, upstreamModel string) ([]byte, error) {
	msgs := make([]map[string]any, 0, len(conv.Messages))
	for i := 0; i < len(conv.Messages); {
		m := conv.Messages[i]
		switch m.Role {
		case RoleTool:
			// 相邻工具结果合并进同一条 user 消息（anthropic 要求 tool_result 挂在 user 侧）
			var resultContent any = m.Text
			if hasImagePart(messageParts(m)) {
				resultContent = anthropicContentBlocks(m, false)
			}
			content := []map[string]any{{"type": "tool_result", "tool_use_id": m.ToolCallID, "content": resultContent}}
			j := i + 1
			for ; j < len(conv.Messages) && conv.Messages[j].Role == RoleTool; j++ {
				rm := conv.Messages[j]
				var rc any = rm.Text
				if hasImagePart(messageParts(rm)) {
					rc = anthropicContentBlocks(rm, false)
				}
				content = append(content, map[string]any{"type": "tool_result", "tool_use_id": rm.ToolCallID, "content": rc})
			}
			msgs = append(msgs, map[string]any{"role": "user", "content": content})
			i = j
			continue
		case RoleAssistant:
			content := anthropicContentBlocks(m, false)
			for k, tc := range m.ToolCalls {
				id := tc.ID
				if id == "" {
					id = fmt.Sprintf("toolu_%d", k+1)
				}
				content = append(content, map[string]any{"type": "tool_use", "id": id, "name": tc.Name, "input": parseJSONObject(tc.Arguments)})
			}
			msgs = append(msgs, map[string]any{"role": "assistant", "content": content})
		default:
			msgs = append(msgs, map[string]any{
				"role":    string(m.Role),
				"content": anthropicContentBlocks(m, true),
			})
		}
		i++
	}
	out := map[string]any{
		"model":    upstreamModel,
		"messages": msgs,
	}
	if len(params.Tools) > 0 {
		tools := make([]map[string]any, 0, len(params.Tools))
		for _, t := range params.Tools {
			tt := map[string]any{"name": t.Name}
			if t.Description != "" {
				tt["description"] = t.Description
			}
			schema := t.Parameters
			if len(schema) == 0 || string(schema) == "null" {
				schema = json.RawMessage(`{"type":"object"}`)
			}
			tt["input_schema"] = schema
			if t.Strict != nil {
				tt["strict"] = *t.Strict
			}
			tools = append(tools, tt)
		}
		out["tools"] = tools
	}
	var toolChoice map[string]any
	switch params.ToolChoice.Mode {
	case "auto":
		toolChoice = map[string]any{"type": "auto"}
	case "none":
		toolChoice = map[string]any{"type": "none"}
	case "required":
		toolChoice = map[string]any{"type": "any"}
	case "function":
		toolChoice = map[string]any{"type": "tool", "name": params.ToolChoice.Name}
	}
	if toolChoice == nil && params.ParallelToolCalls != nil && !*params.ParallelToolCalls && len(params.Tools) > 0 {
		toolChoice = map[string]any{"type": "auto"}
	}
	if toolChoice != nil && params.ParallelToolCalls != nil && !*params.ParallelToolCalls &&
		params.ToolChoice.Mode != "none" && len(params.Tools) > 0 {
		toolChoice["disable_parallel_tool_use"] = true
	}
	if toolChoice != nil {
		out["tool_choice"] = toolChoice
	}
	// anthropic 协议 max_tokens 必填
	mt := params.MaxTokens
	if mt <= 0 {
		mt = 1024
	}
	out["max_tokens"] = mt
	if conv.System != "" {
		out["system"] = conv.System
	}
	if params.Temperature != nil {
		out["temperature"] = *params.Temperature
	}
	if params.TopP != nil {
		out["top_p"] = *params.TopP
	}
	if len(params.Stop) > 0 {
		out["stop_sequences"] = params.Stop
	}
	if params.Stream {
		out["stream"] = true
	}
	return json.Marshal(out)
}

// parseJSONObject 参数 JSON 串解析为对象（anthropic input 须为对象；非法时回退空对象）。
func parseJSONObject(s string) any {
	if s == "" || s == "null" {
		return map[string]any{}
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(s), &v); err != nil || v == nil {
		return map[string]any{}
	}
	return v
}

// ---------- 上游响应解析为统一结果 ----------

// Result 上游非流式响应的统一形态。
type Result struct {
	ID           string
	Model        string
	Text         string
	Reasoning    string
	ToolCalls    []ToolCall
	FinishReason string
	Usage        Usage
}

// ParseUpstreamResponse 解析上游非流式响应（按上游协议）。
func ParseUpstreamResponse(up model.Protocol, body []byte) (Result, error) {
	switch up {
	case model.ProtocolChatCompletions:
		var resp struct {
			ID      string `json:"id"`
			Model   string `json:"model"`
			Choices []struct {
				Message      openAIMessage `json:"message"`
				FinishReason string        `json:"finish_reason"`
			} `json:"choices"`
			Usage *upstreamUsage `json:"usage"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return Result{}, fmt.Errorf("解析上游 openai 响应: %w", err)
		}
		r := Result{ID: resp.ID, Model: resp.Model, Usage: Usage{Source: UsageFromUpstream}}
		if len(resp.Choices) > 0 {
			m := resp.Choices[0].Message
			r.Text = contentToText(m.Content)
			if r.Text == "" && m.Refusal != "" {
				r.Text = m.Refusal
			}
			r.Reasoning = m.ReasoningContent
			r.FinishReason = resp.Choices[0].FinishReason
			for _, tc := range m.ToolCalls {
				if (tc.Type != "" && tc.Type != "function") || tc.Function.Name == "" {
					continue
				}
				r.ToolCalls = append(r.ToolCalls, ToolCall{ID: tc.ID, Name: tc.Function.Name, Arguments: tc.Function.Arguments})
			}
			if m.FunctionCall != nil && m.FunctionCall.Name != "" {
				r.ToolCalls = append(r.ToolCalls, ToolCall{
					Name: m.FunctionCall.Name, Arguments: m.FunctionCall.Arguments,
				})
			}
		}
		if resp.Usage != nil {
			r.Usage = resp.Usage.toUsage()
		}
		return r, nil
	case model.ProtocolMessages:
		var resp struct {
			ID      string `json:"id"`
			Model   string `json:"model"`
			Content []struct {
				Type      string          `json:"type"`
				Text      string          `json:"text"`
				Thinking  string          `json:"thinking"`
				Signature string          `json:"signature"`
				ID        string          `json:"id"`
				Name      string          `json:"name"`
				Input     json.RawMessage `json:"input"`
			} `json:"content"`
			StopReason string         `json:"stop_reason"`
			Usage      *upstreamUsage `json:"usage"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return Result{}, fmt.Errorf("解析上游 anthropic 响应: %w", err)
		}
		r := Result{ID: resp.ID, Model: resp.Model, Usage: Usage{Source: UsageFromUpstream}}
		var b strings.Builder
		var reason strings.Builder
		for _, c := range resp.Content {
			switch c.Type {
			case "text":
				b.WriteString(c.Text)
			case "thinking":
				reason.WriteString(c.Thinking)
			case "tool_use":
				if c.ID == "" && c.Name == "" {
					continue
				}
				r.ToolCalls = append(r.ToolCalls, ToolCall{ID: c.ID, Name: c.Name, Arguments: argsFromRaw(c.Input)})
			}
		}
		r.Text = b.String()
		r.Reasoning = reason.String()
		r.FinishReason = resp.StopReason
		if resp.Usage != nil {
			r.Usage = resp.Usage.toUsage()
		}
		return r, nil
	case model.ProtocolResponses:
		var resp struct {
			ID     string `json:"id"`
			Model  string `json:"model"`
			Status string `json:"status"`
			Output []struct {
				Type    string `json:"type"`
				Name    string `json:"name"`
				CallID  string `json:"call_id"`
				Args    string `json:"arguments"`
				Content []struct {
					Type    string `json:"type"`
					Text    string `json:"text"`
					Refusal string `json:"refusal"`
				} `json:"content"`
				Summary []struct {
					Text string `json:"text"`
				} `json:"summary"`
			} `json:"output"`
			IncompleteDetails *struct {
				Reason string `json:"reason"`
			} `json:"incomplete_details"`
			Usage *upstreamUsage `json:"usage"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return Result{}, fmt.Errorf("解析上游 responses 响应: %w", err)
		}
		r := Result{ID: resp.ID, Model: resp.Model, FinishReason: "stop", Usage: Usage{Source: UsageFromUpstream}}
		var text, reasoning strings.Builder
		for _, item := range resp.Output {
			switch item.Type {
			case "message":
				for _, part := range item.Content {
					switch part.Type {
					case "output_text", "text":
						text.WriteString(part.Text)
					case "refusal":
						text.WriteString(part.Refusal)
					}
				}
			case "reasoning":
				for _, part := range item.Summary {
					reasoning.WriteString(part.Text)
				}
			case "function_call":
				if item.Name == "" {
					continue
				}
				r.ToolCalls = append(r.ToolCalls, ToolCall{
					ID: item.CallID, Name: item.Name, Arguments: item.Args,
				})
			}
		}
		r.Text = text.String()
		r.Reasoning = reasoning.String()
		if len(r.ToolCalls) > 0 {
			r.FinishReason = "tool_calls"
		}
		if resp.Status == "incomplete" {
			reason := ""
			if resp.IncompleteDetails != nil {
				reason = resp.IncompleteDetails.Reason
			}
			switch reason {
			case "content_filter":
				r.FinishReason = "content_filter"
			default:
				r.FinishReason = "length"
			}
		}
		if resp.Usage != nil {
			r.Usage = resp.Usage.toUsage()
		}
		return r, nil
	default:
		return Result{}, errUnsupportedProtocol(up)
	}
}

// ---------- 端到端组合：请求/响应转换 ----------

// ConvertRequest 将入站协议请求体转换为上游协议请求体（仅转换路径；相同协议应走透传）。
// 采样参数原样迁移，模型名替换为上游渠道模型。
func ConvertRequest(in, up model.Protocol, body []byte, upstreamModel string) ([]byte, error) {
	if in == up {
		return nil, fmt.Errorf("原生协议无需转换（%s）", in)
	}
	conv, params, err := ParseRequest(in, body)
	if err != nil {
		return nil, err
	}
	return WriteUpstreamRequest(up, conv, params, upstreamModel)
}

// ConvertResponse 将上游非流式响应转换为客户端协议响应，返回 usage（上游未报告时为零值）。
// 上游采样参数已在上游生效，此处仅做响应形态回转。
func ConvertResponse(in, up model.Protocol, upstreamBody []byte, clientModel string) ([]byte, Usage, error) {
	res, err := ParseUpstreamResponse(up, upstreamBody)
	if err != nil {
		return nil, Usage{}, err
	}
	res.Model = clientModel
	clientResult := res
	clientResult.Usage = usageForClient(in, up, res.Usage)
	out, err := WriteClientResponse(in, clientResult)
	return out, res.Usage, err
}

// ---------- 入站响应序列化（转换回客户端协议） ----------

// WriteClientResponse 将统一结果序列化为客户端协议的非流式响应。
func WriteClientResponse(in model.Protocol, r Result) ([]byte, error) {
	u := r.Usage.Normalize()
	switch in {
	case model.ProtocolChatCompletions:
		id := r.ID
		if id == "" {
			id = "chatcmpl_0"
		}
		msg := map[string]any{"role": "assistant"}
		if r.Reasoning != "" {
			msg["reasoning_content"] = r.Reasoning
		}
		finish := mapFinish(r.FinishReason)
		if len(r.ToolCalls) > 0 {
			// 官方语义：发起工具调用时 finish_reason=tool_calls（length 截断除外）
			if finish == "stop" || finish == "" {
				finish = "tool_calls"
			}
			tcs := make([]map[string]any, 0, len(r.ToolCalls))
			for i, tc := range r.ToolCalls {
				id := tc.ID
				if id == "" {
					id = fmt.Sprintf("call_%d", i+1)
				}
				tcs = append(tcs, map[string]any{"id": id, "type": "function",
					"function": map[string]any{"name": tc.Name, "arguments": tc.Arguments}})
			}
			msg["tool_calls"] = tcs
			if r.Text != "" {
				msg["content"] = r.Text
			} else {
				msg["content"] = nil
			}
		} else {
			msg["content"] = r.Text
		}
		// created 为官方 SDK 必填字段（缺失时客户端解析失败）
		return json.Marshal(map[string]any{
			"id":      id,
			"object":  "chat.completion",
			"created": time.Now().Unix(),
			"model":   r.Model,
			"choices": []map[string]any{{
				"index":         0,
				"message":       msg,
				"finish_reason": finish,
			}},
			"usage": map[string]any{
				"prompt_tokens":         u.PromptTokens,
				"completion_tokens":     u.CompletionTokens,
				"total_tokens":          u.TotalTokens,
				"prompt_tokens_details": map[string]any{"cached_tokens": u.CachedTokens, "cache_write_tokens": u.CacheWriteTokens},
			},
		})
	case model.ProtocolMessages:
		id := r.ID
		if id == "" {
			id = "msg_0"
		}
		content := []map[string]any{}
		if r.Reasoning != "" {
			content = append(content, map[string]any{
				"type":      "thinking",
				"thinking":  r.Reasoning,
				"signature": thinkingSignature(r.Reasoning),
			})
		}
		if r.Text != "" {
			content = append(content, map[string]any{"type": "text", "text": r.Text})
		}
		for _, tc := range r.ToolCalls {
			id := tc.ID
			if id == "" {
				id = "toolu_0"
			}
			content = append(content, map[string]any{"type": "tool_use", "id": id, "name": tc.Name, "input": parseJSONObject(tc.Arguments)})
		}
		if len(content) == 0 {
			content = append(content, map[string]any{"type": "text", "text": ""})
		}
		stop := mapStop(r.FinishReason)
		if len(r.ToolCalls) > 0 && stop == "end_turn" {
			stop = "tool_use"
		}
		return json.Marshal(map[string]any{
			"id":            id,
			"type":          "message",
			"role":          "assistant",
			"model":         r.Model,
			"content":       content,
			"stop_reason":   stop,
			"stop_sequence": nil,
			"usage": map[string]any{
				"input_tokens":                u.PromptTokens,
				"output_tokens":               u.CompletionTokens,
				"cache_creation_input_tokens": u.CacheWriteTokens,
				"cache_read_input_tokens":     u.CachedTokens,
			},
		})
	case model.ProtocolResponses:
		// 官方 SDK 对 response 对象做严格校验：created_at/parallel_tool_calls/
		// tool_choice/tools、output 条目的 id、content 的 annotations 均为必填。
		// 截断（length）与内容过滤对应官方 incomplete 语义，而非 completed。
		id := r.ID
		if id == "" {
			id = "resp_0"
		}
		status, incomplete := "completed", any(nil)
		switch mapFinish(r.FinishReason) {
		case "length":
			status = "incomplete"
			incomplete = map[string]any{"reason": "max_output_tokens"}
		case "content_filter":
			status = "incomplete"
			incomplete = map[string]any{"reason": "content_filter"}
		}
		output := make([]map[string]any, 0, len(r.ToolCalls)+1)
		// 文本是模型在发起工具调用前给出的正文，Responses 中 message 条目应先于
		// function_call 输出，与流式事件及上游内容顺序保持一致。
		if r.Text != "" || len(r.ToolCalls) == 0 {
			output = append(output, map[string]any{
				"id": "msg_0", "type": "message", "role": "assistant", "status": status,
				"content": []map[string]any{{
					"type": "output_text", "text": r.Text, "annotations": []any{}, "logprobs": []any{},
				}},
			})
		}
		for i, tc := range r.ToolCalls {
			callID := tc.ID
			if callID == "" {
				callID = fmt.Sprintf("call_%d", i+1)
			}
			output = append(output, map[string]any{
				"id": fmt.Sprintf("fc_%d", i), "call_id": callID, "type": "function_call", "name": tc.Name,
				"arguments": tc.Arguments, "status": status,
			})
		}
		return json.Marshal(map[string]any{
			"id":                  id,
			"object":              "response",
			"created_at":          time.Now().Unix(),
			"model":               r.Model,
			"status":              status,
			"parallel_tool_calls": true,
			"tool_choice":         "auto",
			"tools":               []any{},
			"text":                map[string]any{"format": map[string]any{"type": "text"}},
			"truncation":          "disabled",
			"metadata":            map[string]any{},
			"error":               nil,
			"incomplete_details":  incomplete,
			"output":              output,
			"usage":               responsesUsageObj(u),
		})
	default:
		return nil, errUnsupportedProtocol(in)
	}
}

func mapFinish(reason string) string {
	switch reason {
	case "tool_use", "tool_calls", "function_call":
		return "tool_calls"
	case "length", "max_tokens", "model_context_window_exceeded":
		// OpenAI Chat 的截断结束原因是 length，而不是 Anthropic 的 max_tokens。
		return "length"
	case "content_filter", "refusal":
		return "content_filter"
	case "end_turn", "stop_sequence", "pause_turn", "stop":
		return "stop"
	case "":
		return "stop"
	default:
		return reason
	}
}

func mapStop(reason string) string {
	switch reason {
	case "length", "max_tokens", "model_context_window_exceeded":
		return "max_tokens"
	case "tool_calls", "tool_use", "function_call":
		return "tool_use"
	case "content_filter", "refusal":
		return "refusal"
	default:
		return "end_turn"
	}
}

func boolPtr(v bool) *bool { return &v }
