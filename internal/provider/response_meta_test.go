package provider

import (
	"testing"

	"xtokenhub/internal/model"
)

func TestCountResponseToolCallsNonStream(t *testing.T) {
	chat := `{"choices":[{"message":{"tool_calls":[{"id":"a"},{"id":"b"}],"function_call":{"name":"legacy"}}}]}`
	if got := CountResponseToolCalls(model.ProtocolChatCompletions, []byte(chat)); got != 3 {
		t.Errorf("chat tool calls = %d, want 3", got)
	}

	messages := `{"content":[{"type":"thinking"},{"type":"tool_use","id":"a"},{"type":"tool_use","id":"b"}]}`
	if got := CountResponseToolCalls(model.ProtocolMessages, []byte(messages)); got != 2 {
		t.Errorf("messages tool calls = %d, want 2", got)
	}

	responses := `{"output":[{"type":"message"},{"type":"function_call","call_id":"a"},{"type":"web_search_call"},{"type":"function_call_output"}]}`
	if got := CountResponseToolCalls(model.ProtocolResponses, []byte(responses)); got != 2 {
		t.Errorf("responses tool calls = %d, want 2", got)
	}
}

func TestStreamParserCountsResponseToolCalls(t *testing.T) {
	chatParser := NewStreamParser(model.ProtocolChatCompletions)
	for _, data := range []string{
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"f1","arguments":""}}]}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"b","function":{"name":"f2","arguments":""}}]}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"x\":1}"}}]}}]}`,
	} {
		_ = chatParser.Feed([]byte(data))
	}
	if got := chatParser.(ResponseToolCounter).ResponseToolCalls(); got != 2 {
		t.Errorf("chat stream tool calls = %d, want 2", got)
	}

	msgParser := NewStreamParser(model.ProtocolMessages)
	for _, data := range []string{
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"a","name":"f1"}}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"b","name":"f2"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{}"}}`,
	} {
		_ = msgParser.Feed([]byte(data))
	}
	if got := msgParser.(ResponseToolCounter).ResponseToolCalls(); got != 2 {
		t.Errorf("messages stream tool calls = %d, want 2", got)
	}

	respParser := NewStreamParser(model.ProtocolResponses)
	for _, data := range []string{
		`{"type":"response.output_item.added","item":{"id":"i1","type":"function_call","name":"f1"}}`,
		`{"type":"response.output_item.added","item":{"id":"i2","type":"function_call","name":"f2"}}`,
		`{"type":"response.function_call_arguments.delta","item_id":"i1","delta":"{}"}`,
	} {
		_ = respParser.Feed([]byte(data))
	}
	if got := respParser.(ResponseToolCounter).ResponseToolCalls(); got != 2 {
		t.Errorf("responses stream tool calls = %d, want 2", got)
	}
}

func TestStreamConverterExposesResponseToolCalls(t *testing.T) {
	conv, err := NewStreamConverter(model.ProtocolChatCompletions, model.ProtocolMessages)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conv.Feed([]byte(`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"t1","name":"f"}}`))
	counter, ok := conv.(ResponseToolCounter)
	if !ok {
		t.Fatal("StreamConverter 未实现 ResponseToolCounter")
	}
	if got := counter.ResponseToolCalls(); got != 1 {
		t.Errorf("converted stream tool calls = %d, want 1", got)
	}
}

func TestParseRequestReasoningMetadata(t *testing.T) {
	_, chat, err := ParseRequest(model.ProtocolChatCompletions,
		[]byte(`{"model":"m","reasoning_effort":"high","messages":[{"role":"user","content":"x"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if chat.ReasoningLabel != "high" {
		t.Errorf("chat reasoning label = %q", chat.ReasoningLabel)
	}

	_, responses, err := ParseRequest(model.ProtocolResponses,
		[]byte(`{"model":"m","reasoning":{"effort":"xhigh"},"input":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if responses.ReasoningLabel != "xhigh" {
		t.Errorf("responses reasoning label = %q", responses.ReasoningLabel)
	}

	_, messages, err := ParseRequest(model.ProtocolMessages,
		[]byte(`{"model":"m","max_tokens":100,"thinking":{"type":"enabled","budget_tokens":2048},"messages":[{"role":"user","content":"x"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if messages.Reasoning != "" || messages.ReasoningLabel != "enabled" || messages.ReasoningBudgetTokens != 2048 {
		t.Errorf("messages reasoning metadata = %+v", messages)
	}
}
