package gateway_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"xtokenhub/internal/eventbus"
	"xtokenhub/internal/gateway"
	"xtokenhub/internal/model"
)

func TestExecutorStoresRequestSummaryWithoutContextBody(t *testing.T) {
	up := openAIUpstream(t)
	chs := &memChannels{items: []model.Channel{
		ch("oa", model.ProviderOpenAICompatible, 1, 1, model.ChannelEnabled, "gpt-4o", "chat_completions"),
	}}
	chs.items[0].BaseURL = up.URL

	bus := eventbus.New()
	defer bus.Wait()
	startCh := subscribeEvent(bus, eventbus.EventRequestStarted, 1)
	doneCh := subscribeEvent(bus, eventbus.EventRequestCompleted, 1)
	logs := &memLogs{}
	exec := gateway.NewExecutor(chs, logs, bus, 10*time.Second)

	c, w := ginCtx(t)
	body := `{"model":"gpt-4o","temperature":0.4,"reasoning_effort":"high","messages":[{"role":"system","content":"敏感系统提示"},{"role":"user","content":"不要保存这段正文"}]}`
	exec.Handle(c.Request.Context(), w, makeRequest(model.ProtocolChatCompletions, body, false))

	items := logs.snapshot()
	if len(items) != 1 {
		t.Fatalf("logs = %d", len(items))
	}
	summary := items[0].RequestSummary
	for _, want := range []string{`"model":"gpt-4o"`, `"reasoning_effort":"high"`, `"temperature":0.4`, `"system_prompt":true`} {
		if !strings.Contains(summary, want) {
			t.Errorf("摘要缺少 %s: %s", want, summary)
		}
	}
	for _, secret := range []string{"敏感系统提示", "不要保存这段正文"} {
		if strings.Contains(summary, secret) {
			t.Errorf("摘要不应包含上下文正文 %q: %s", secret, summary)
		}
	}

	for typ, ch := range map[string]<-chan []eventbus.Event{"started": startCh, "completed": doneCh} {
		evts := waitEvents(t, ch, typ, 1)
		l, ok := evts[0].Payload.(*model.RequestLog)
		if !ok {
			t.Fatalf("%s payload 类型 = %T", typ, evts[0].Payload)
		}
		if l.RequestSummary == "" {
			t.Errorf("%s 事件应携带轻量请求摘要", typ)
		}
	}
}

func TestExecutorStoresResponseToolCallCount(t *testing.T) {
	t.Run("non-stream", func(t *testing.T) {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"c1","model":"gpt-4o","choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"t1","type":"function","function":{"name":"a","arguments":"{}"}},{"id":"t2","type":"function","function":{"name":"b","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":4,"total_tokens":14}}`))
		}))
		t.Cleanup(up.Close)

		chs := &memChannels{items: []model.Channel{
			ch("oa", model.ProviderOpenAICompatible, 1, 1, model.ChannelEnabled, "gpt-4o", "chat_completions"),
		}}
		chs.items[0].BaseURL = up.URL
		logs := &memLogs{}
		exec := gateway.NewExecutor(chs, logs, nil, 10*time.Second)
		c, w := ginCtx(t)
		body := `{"model":"gpt-4o","stream":false,"messages":[{"role":"user","content":"执行任务"}]}`
		exec.Handle(c.Request.Context(), w, makeRequest(model.ProtocolChatCompletions, body, false))

		var summary model.RequestSummary
		if err := json.Unmarshal([]byte(logs.snapshot()[0].RequestSummary), &summary); err != nil {
			t.Fatal(err)
		}
		if summary.ResponseToolCalls != 2 {
			t.Errorf("response_tool_calls = %d, want 2", summary.ResponseToolCalls)
		}
	})

	t.Run("stream", func(t *testing.T) {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"t1\",\"type\":\"function\",\"function\":{\"name\":\"a\",\"arguments\":\"\"}}]}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":1,\"id\":\"t2\",\"type\":\"function\",\"function\":{\"name\":\"b\",\"arguments\":\"\"}}]}}]}\n\n" +
				"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":4,\"total_tokens\":14}}\n\n" +
				"data: [DONE]\n\n"))
		}))
		t.Cleanup(up.Close)

		chs := &memChannels{items: []model.Channel{
			ch("oa", model.ProviderOpenAICompatible, 1, 1, model.ChannelEnabled, "gpt-4o", "chat_completions"),
		}}
		chs.items[0].BaseURL = up.URL
		logs := &memLogs{}
		exec := gateway.NewExecutor(chs, logs, nil, 10*time.Second)
		c, w := ginCtx(t)
		body := `{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"执行任务"}]}`
		exec.Handle(c.Request.Context(), w, makeRequest(model.ProtocolChatCompletions, body, true))

		var summary model.RequestSummary
		if err := json.Unmarshal([]byte(logs.snapshot()[0].RequestSummary), &summary); err != nil {
			t.Fatal(err)
		}
		if summary.ResponseToolCalls != 2 {
			t.Errorf("response_tool_calls = %d, want 2", summary.ResponseToolCalls)
		}
	})
}
