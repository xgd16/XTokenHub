package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"xtokenhub/internal/model"
	"xtokenhub/internal/provider"
)

func requestFromBody(t *testing.T, p model.Protocol, body string) *Request {
	t.Helper()
	conv, params, err := provider.ParseRequest(p, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return &Request{Protocol: p, Conv: &conv, Params: params, Body: []byte(body)}
}

func TestSummarizeRequestChatCountsCurrentTurn(t *testing.T) {
	body := `{
		"model":"gpt-4o",
		"stream":true,
		"temperature":0.3,
		"max_tokens":2048,
		"reasoning_effort":"high",
		"messages":[
			{"role":"system","content":"机密系统提示"},
			{"role":"user","content":"第一轮"},
			{"role":"assistant","content":"","tool_calls":[{"id":"old","type":"function","function":{"name":"old_tool","arguments":"{}"}}]},
			{"role":"tool","tool_call_id":"old","content":"旧结果"},
			{"role":"assistant","content":"完成"},
			{"role":"user","content":"第二轮"},
			{"role":"assistant","content":"","tool_calls":[{"id":"new","type":"function","function":{"name":"new_tool","arguments":"{\"secret\":1}"}}]},
			{"role":"tool","tool_call_id":"new","content":"新结果"}
		],
		"tools":[{"type":"function","function":{"name":"new_tool","description":"敏感工具描述","parameters":{"type":"object"}}}]
	}`
	req := requestFromBody(t, model.ProtocolChatCompletions, body)
	summary := summarizeRequest(req)

	if summary.Model != "gpt-4o" || !summary.Stream || summary.ReasoningEffort != "high" {
		t.Errorf("基础摘要错误: %+v", summary)
	}
	if summary.MaxTokens != 2048 || summary.Temperature == nil || *summary.Temperature != 0.3 {
		t.Errorf("采样参数错误: %+v", summary)
	}
	if !summary.SystemPrompt || summary.MessageCount != 7 || summary.ToolDefinitions != 1 {
		t.Errorf("上下文计数错误: %+v", summary)
	}
	if summary.ToolCallsTotal != 2 || summary.ToolCallsTurn != 1 || summary.ToolResultsTurn != 1 {
		t.Errorf("工具计数错误: %+v", summary)
	}
	if summary.PayloadBytes != len(body) {
		t.Errorf("payload_bytes = %d, want %d", summary.PayloadBytes, len(body))
	}

	log := &model.RequestLog{}
	encodeRequestSummary(log, summary)
	for _, secret := range []string{"机密系统提示", "第一轮", "new_tool", "敏感工具描述", "secret"} {
		if strings.Contains(log.RequestSummary, secret) {
			t.Errorf("摘要不应保存上下文原文 %q: %s", secret, log.RequestSummary)
		}
	}
}

func TestSummarizeRequestAnthropicThinking(t *testing.T) {
	body := `{
		"model":"claude-sonnet",
		"max_tokens":4096,
		"system":[{"type":"text","text":"系统指令"}],
		"thinking":{"type":"enabled","budget_tokens":2048},
		"messages":[{"role":"user","content":"分析问题"}],
		"tools":[{"name":"read_file","description":"读文件","input_schema":{"type":"object"}}]
	}`
	req := requestFromBody(t, model.ProtocolMessages, body)
	summary := summarizeRequest(req)

	if summary.ReasoningEffort != "enabled" || summary.ReasoningBudgetTokens != 2048 {
		t.Errorf("Anthropic thinking 摘要错误: %+v", summary)
	}
	if !summary.SystemPrompt || summary.MessageCount != 1 || summary.ToolDefinitions != 1 {
		t.Errorf("上下文摘要错误: %+v", summary)
	}
}

func TestSummarizeRequestResponsesAndResponseToolCalls(t *testing.T) {
	body := `{
		"model":"gpt-5",
		"stream":false,
		"reasoning":{"effort":"xhigh"},
		"instructions":"系统说明",
		"input":[
			{"type":"message","role":"user","content":"执行任务"},
			{"type":"function_call","call_id":"c1","name":"shell","arguments":"{}"},
			{"type":"function_call_output","call_id":"c1","output":"ok"}
		],
		"tools":[{"type":"function","name":"shell","parameters":{"type":"object"}}]
	}`
	req := requestFromBody(t, model.ProtocolResponses, body)
	summary := summarizeRequest(req)
	if summary.ReasoningEffort != "xhigh" || !summary.SystemPrompt || summary.MessageCount != 3 {
		t.Errorf("Responses 基础摘要错误: %+v", summary)
	}
	if summary.ToolCallsTotal != 1 || summary.ToolCallsTurn != 1 || summary.ToolResultsTurn != 1 || summary.ToolDefinitions != 1 {
		t.Errorf("Responses 上下文计数错误: %+v", summary)
	}

	log := &model.RequestLog{}
	encodeRequestSummary(log, summary)
	setResponseToolCalls(log, 3)
	var got model.RequestSummary
	if err := json.Unmarshal([]byte(log.RequestSummary), &got); err != nil {
		t.Fatal(err)
	}
	if got.ResponseToolCalls != 3 || got.Model != "gpt-5" || got.ToolCallsTotal != 1 {
		t.Errorf("补写响应工具数失败: %+v", got)
	}
}
