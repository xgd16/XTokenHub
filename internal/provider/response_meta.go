package provider

import (
	"bytes"
	"encoding/json"
	"strings"

	"xtokenhub/internal/model"
)

// ResponseToolCounter 流式响应旁路解析器可提供本次响应新发起的工具调用数。
type ResponseToolCounter interface {
	ResponseToolCalls() int
}

// CountResponseToolCalls 从非流式上游响应中统计模型本次新发起的工具调用数。
func CountResponseToolCalls(upstream model.Protocol, body []byte) int {
	switch upstream {
	case model.ProtocolChatCompletions:
		var resp struct {
			Choices []struct {
				Message struct {
					ToolCalls    []json.RawMessage `json:"tool_calls"`
					FunctionCall json.RawMessage   `json:"function_call"`
				} `json:"message"`
			} `json:"choices"`
		}
		if json.Unmarshal(body, &resp) != nil {
			return 0
		}
		n := 0
		for _, choice := range resp.Choices {
			n += len(choice.Message.ToolCalls)
			if rawJSONValuePresent(choice.Message.FunctionCall) {
				n++
			}
		}
		return n
	case model.ProtocolMessages:
		var resp struct {
			Content []struct {
				Type string `json:"type"`
			} `json:"content"`
		}
		if json.Unmarshal(body, &resp) != nil {
			return 0
		}
		n := 0
		for _, block := range resp.Content {
			if block.Type == "tool_use" {
				n++
			}
		}
		return n
	case model.ProtocolResponses:
		var resp struct {
			Output []struct {
				Type string `json:"type"`
			} `json:"output"`
		}
		if json.Unmarshal(body, &resp) != nil {
			return 0
		}
		n := 0
		for _, item := range resp.Output {
			if isResponseToolCallType(item.Type) {
				n++
			}
		}
		return n
	default:
		return 0
	}
}

func rawJSONValuePresent(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 &&
		!bytes.Equal(trimmed, []byte("null")) &&
		!bytes.Equal(trimmed, []byte("{}"))
}

func isResponseToolCallType(typ string) bool {
	return strings.HasSuffix(typ, "_call") && !strings.HasSuffix(typ, "_call_output")
}

// streamToolTracker 对同一调用去重（chat 用 index / anthropic 用 block index /
// responses 用 item id），避免参数增量块重复计数。
type streamToolTracker struct {
	keys  map[string]struct{}
	count int
}

func (t *streamToolTracker) observe(data []byte) {
	for _, ev := range extractToolEvents(data) {
		if ev.kind != "start" {
			continue
		}
		key := ev.key
		if key == "" {
			key = ev.id
		}
		if key == "" {
			key = ev.name
		}
		if key == "" {
			t.count++
			continue
		}
		if t.keys == nil {
			t.keys = map[string]struct{}{}
		}
		if _, exists := t.keys[key]; exists {
			continue
		}
		t.keys[key] = struct{}{}
		t.count++
	}
}

func (t *streamToolTracker) total() int { return t.count }
