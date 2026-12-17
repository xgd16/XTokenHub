package provider

import (
	"testing"

	"xtokenhub/internal/model"
)

func TestParseResponsesUpstreamResponse(t *testing.T) {
	body := []byte(`{
	  "id":"resp_1",
	  "model":"hy4-flash",
	  "status":"completed",
	  "output":[
	    {"type":"reasoning","summary":[{"type":"summary_text","text":"先核对资料"}]},
	    {"type":"message","role":"assistant","content":[
	      {"type":"output_text","text":"最终答案"},
	      {"type":"output_text","text":"。"}
	    ]},
	    {"type":"function_call","call_id":"call_1","name":"search","arguments":"{\"q\":\"x\"}"}
	  ],
	  "usage":{
	    "input_tokens":120,
	    "output_tokens":30,
	    "total_tokens":150,
	    "input_tokens_details":{"cached_tokens":20}
	  }
	}`)
	result, err := ParseUpstreamResponse(model.ProtocolResponses, body)
	if err != nil {
		t.Fatalf("ParseUpstreamResponse: %v", err)
	}
	if result.ID != "resp_1" || result.Model != "hy4-flash" {
		t.Fatalf("identity = %q %q", result.ID, result.Model)
	}
	if result.Text != "最终答案。" || result.Reasoning != "先核对资料" {
		t.Fatalf("text/reasoning = %q / %q", result.Text, result.Reasoning)
	}
	if len(result.ToolCalls) != 1 || result.ToolCalls[0].Name != "search" ||
		result.ToolCalls[0].Arguments != `{"q":"x"}` {
		t.Fatalf("tool calls = %+v", result.ToolCalls)
	}
	if result.FinishReason != "tool_calls" {
		t.Fatalf("finish = %q", result.FinishReason)
	}
	if result.Usage.PromptTokens != 120 || result.Usage.CompletionTokens != 30 ||
		result.Usage.TotalTokens != 150 || result.Usage.CachedTokens != 20 {
		t.Fatalf("usage = %+v", result.Usage)
	}
}

func TestParseResponsesUpstreamIncomplete(t *testing.T) {
	result, err := ParseUpstreamResponse(model.ProtocolResponses, []byte(`{
	  "id":"resp_2","model":"m","status":"incomplete",
	  "incomplete_details":{"reason":"max_output_tokens"},
	  "output":[{"type":"message","content":[{"type":"output_text","text":"partial"}]}]
	}`))
	if err != nil {
		t.Fatalf("ParseUpstreamResponse: %v", err)
	}
	if result.FinishReason != "length" || result.Text != "partial" {
		t.Fatalf("result = %+v", result)
	}
}
