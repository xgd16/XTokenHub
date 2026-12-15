package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"xtokenhub/internal/eventbus"
	"xtokenhub/internal/model"
	"xtokenhub/internal/provider"
	"xtokenhub/internal/repository"
	"xtokenhub/internal/service"
)

// stubProfileSource 固定返回一组调用画像。
type stubProfileSource struct {
	profiles []repository.ChannelModelProfile
}

func (s stubProfileSource) ChannelModelProfiles(context.Context, int64, time.Time) ([]repository.ChannelModelProfile, error) {
	return s.profiles, nil
}

// TestChannelBalancesOpenCodeGo 覆盖 Go 渠道的用量解析 + 次数换算 + WS 事件。
func TestChannelBalancesOpenCodeGo(t *testing.T) {
	channelSvc, srv, bus := newBalanceEnv(t)

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/inference/go/v1/usage":
			fmt.Fprint(w, `{"usage":{
				"rolling":{"status":"ok","percent":0,"resetsAt":"2026-11-17T12:11:50.000Z"},
				"weekly":{"status":"ok","percent":80,"resetsAt":"2026-11-23T00:00:00.000Z"},
				"monthly":{"status":"ok","percent":40,"resetsAt":"2026-12-13T12:42:22.000Z"}}}`)
		case "/inference/go/v1/models":
			fmt.Fprint(w, `{"data":[{
				"id":"deepseek-v4.1-flash","name":"DeepSeek V4.1 Flash","type":"chat",
				"limit":{"context":1000000,"output":384000},
				"cost":{"text":{"input":{"price":0.15,"cache":{"read":0.003}},"output":{"price":0.6}}},
				"go":{"monthly_usage":{"go":100,"go-plus":200,"go-teams":105}}
			}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()

	quota := provider.NewQuotaClient(2 * time.Second)
	quota.SetOriginOverride(up.URL)
	channelSvc.SetQuotaClient(quota)
	channelSvc.SetCallProfileSource(stubProfileSource{profiles: []repository.ChannelModelProfile{{
		Model: "deepseek-v4.1-flash", Style: model.UsageStyleOpenAI, Requests: 100,
		PromptTokens: 1_000_000, CompletionTokens: 50_000, CachedTokens: 800_000,
	}}})

	ch, err := channelSvc.Create(context.Background(), &service.CreateInput{
		Name: "OpenCodeGo", BaseURL: "https://opencode.ai/inference/go", APIKey: "sk-test",
		Models: []string{"deepseek-v4.1-flash"}, QuotaPlan: "go",
	})
	if err != nil {
		t.Fatalf("创建渠道: %v", err)
	}

	var events atomic.Int32
	unsub := bus.Subscribe(eventbus.EventChannelBalance, func(eventbus.Event) { events.Add(1) })
	defer unsub()

	code, env, raw := doJSON(t, srv, "GET", "/api/v1/channels/balances", nil)
	if code != http.StatusOK {
		t.Fatalf("balances: %d %s", code, raw)
	}
	item := balanceEntryItems(t, env)[ch.ID]
	if item == nil {
		t.Fatalf("missing channel %d: %s", ch.ID, raw)
	}
	if item["provider"] != "opencode_go" || item["ok"] != true {
		t.Fatalf("unexpected entry: %v", item)
	}
	usage, _ := item["usage"].(map[string]any)
	if usage == nil {
		t.Fatalf("missing usage: %v", item)
	}
	monthly, _ := usage["monthly"].(map[string]any)
	if monthly["percent"] != float64(40) {
		t.Errorf("monthly percent = %v", monthly["percent"])
	}
	est, _ := item["estimate"].(map[string]any)
	if est == nil {
		t.Fatalf("missing estimate: %v", item)
	}
	// 月已用 40% → 剩 $60；周已用 80%（相对 50% 的周上限）→ 当前窗口只剩 10% 月额度。
	if est["remaining_usd"] != float64(60) {
		t.Errorf("remaining_usd = %v, want 60", est["remaining_usd"])
	}
	if calls, _ := est["remaining_calls"].(float64); calls <= 0 {
		t.Errorf("remaining_calls = %v, want > 0", est["remaining_calls"])
	}
	if est["binding_window"] != "weekly" {
		t.Errorf("binding_window = %v, want weekly", est["binding_window"])
	}
	if est["window_usd"] != float64(10) {
		t.Errorf("window_usd = %v, want 10", est["window_usd"])
	}
	if est["limited"] != false {
		t.Errorf("80%% of weekly cap is not rate-limited, got %v", est["limited"])
	}
	if events.Load() == 0 {
		t.Errorf("expected balance event")
	}

	// 第二次请求命中 5 分钟缓存，不应再打上游（用事件数近似验证）。
	_, _, _ = doJSON(t, srv, "GET", "/api/v1/channels/balances", nil)
	if got := events.Load(); got != 1 {
		t.Errorf("events = %d, want 1 (缓存命中)", got)
	}
}
