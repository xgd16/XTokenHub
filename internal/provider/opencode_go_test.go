package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"xtokenhub/internal/model"
)

func TestIsOpenCodeGo(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"https://opencode.ai/inference/go", true},
		{"https://opencode.ai/inference/go/openai", true},
		{"https://opencode.ai/inference/go/openai/v1", true},
		{"https://opencode.ai/zen/go", true},
		{"https://opencode.ai/zen/go/", true},
		{"https://opencode.ai/zen", false},
		{"https://opencode.ai/inference", false},
		{"https://api.opencode.ai/inference/go", true},
		{"https://example.com/inference/go", false},
	}
	for _, tc := range cases {
		if got := IsOpenCodeGo(tc.url); got != tc.want {
			t.Errorf("IsOpenCodeGo(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}

const quotaCatalogFixture = `{
  "object": "list",
  "data": [
    {
      "id": "deepseek-v4.1-flash",
      "name": "DeepSeek V4.1 Flash 1017",
      "type": "chat",
      "limit": {"context": 1000000, "output": 384000},
      "cost": {
        "text": {
          "input": {"price": 0.15, "cache": {"read": 0.003}},
          "output": {"price": 0.6}
        },
        "multipliers": [
          {"when": {"utc_days": {"in": ["mon","tue","wed","thu","fri"]},
                    "any": [{"all": [{"utc_hours": {"gte": "01:00"}}, {"utc_hours": {"lt": "04:00"}}]},
                            {"all": [{"utc_hours": {"gte": "06:00"}}, {"utc_hours": {"lt": "10:00"}}]}]},
           "factor": 2}
        ]
      },
      "go": {"monthly_usage": {"go": 100, "go-plus": 200, "go-teams": 105}}
    },
    {
      "id": "free-model",
      "name": "Free",
      "type": "chat",
      "limit": {"context": 1000, "output": 100},
      "cost": {"text": {"input": {"price": 0}, "output": {"price": 0}}}
    },
    {
      "id": "image-model",
      "name": "Image",
      "type": "image",
      "limit": {"context": 0, "output": 0},
      "cost": {"text": {"input": {"price": 1}, "output": {"price": 1}}}
    }
  ]
}`

func TestParseQuotaCatalog(t *testing.T) {
	catalog, err := ParseQuotaCatalog([]byte(quotaCatalogFixture))
	if err != nil {
		t.Fatalf("ParseQuotaCatalog: %v", err)
	}
	if len(catalog.Models) != 2 {
		t.Fatalf("models = %d, want 2 (image 应被过滤)", len(catalog.Models))
	}
	m := catalog.Models[0]
	if m.ID != "deepseek-v4.1-flash" || m.Context != 1000000 || m.MaxOutput != 384000 {
		t.Errorf("unexpected model: %+v", m)
	}
	if m.InputPerMillion != 0.15 || m.OutputPerMillion != 0.6 || m.CacheReadPerMillion != 0.003 {
		t.Errorf("unexpected prices: %+v", m)
	}
	if got := m.MonthlyAllowance(model.QuotaPlanGo); got != 100 {
		t.Errorf("go allowance = %v, want 100", got)
	}
	if got := m.MonthlyAllowance(model.QuotaPlanGoPlus); got != 200 {
		t.Errorf("go-plus allowance = %v, want 200", got)
	}
	if got := m.MonthlyAllowance("nonsense"); got != 100 {
		t.Errorf("unknown plan should fall back to go, got %v", got)
	}
	if catalog.Models[1].MonthlyAllowance(model.QuotaPlanGo) != 0 {
		t.Errorf("free model should have no allowance")
	}
}

func TestAverageMultiplier(t *testing.T) {
	catalog, err := ParseQuotaCatalog([]byte(quotaCatalogFixture))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC) // 周二
	got := catalog.Models[0].AverageMultiplier(now)
	want := (35*2.0 + 133.0) / 168.0 // 工作日 7h × 2x
	if diff := got - want; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("AverageMultiplier = %v, want %v", got, want)
	}
	free := catalog.Models[1].AverageMultiplier(now)
	if free != 1 {
		t.Errorf("free model multiplier = %v, want 1", free)
	}
}

func TestEstimateQuota(t *testing.T) {
	catalog, err := ParseQuotaCatalog([]byte(quotaCatalogFixture))
	if err != nil {
		t.Fatal(err)
	}
	m := catalog.Models[0]
	m.multipliers = nil // 本用例验证基础换算，倍率单独测
	usage := QuotaUsage{
		Rolling: QuotaMeter{Percent: 0},
		Weekly:  QuotaMeter{Percent: 95},
		Monthly: QuotaMeter{Percent: 4},
	}
	profiles := []CallProfile{{
		Model: m.ID, Style: model.UsageStyleOpenAI, Requests: 100,
		PromptTokens: 1_000_000, CompletionTokens: 50_000, CachedTokens: 800_000,
	}}
	// 单次成本 = (2000×0.15 + 8000×0.003 + 500×0.6)/1e6 = 0.000624
	est := EstimateQuota(QuotaEstimateInput{
		Plan: model.QuotaPlanGo, Usage: usage, Model: m, Profiles: profiles,
		Now: time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC),
	})
	if est.BindingWindow != "weekly" {
		t.Errorf("binding = %q, want weekly", est.BindingWindow)
	}
	if est.RemainingUSD != 96 {
		t.Errorf("remaining USD = %v, want 96", est.RemainingUSD)
	}
	if est.WindowUSD != 2.5 {
		t.Errorf("window USD = %v, want 2.5", est.WindowUSD)
	}
	if est.AvgCostPerCall <= 0.00062 || est.AvgCostPerCall >= 0.00063 {
		t.Errorf("avg cost/call = %v", est.AvgCostPerCall)
	}
	if est.AvgTokensPerCall != 10_500 {
		t.Errorf("avg tokens/call = %d, want 10500", est.AvgTokensPerCall)
	}
	if est.RemainingCalls != 153_846 {
		t.Errorf("remaining calls = %d, want 153846", est.RemainingCalls)
	}
	if est.WindowCalls != 4006 {
		t.Errorf("window calls = %d, want 4006", est.WindowCalls)
	}
	if est.RemainingTokens != est.RemainingCalls*10_500 {
		t.Errorf("remaining tokens = %d", est.RemainingTokens)
	}
	if est.Confidence != "high" {
		t.Errorf("confidence = %q, want high", est.Confidence)
	}
}

func TestEstimateQuotaDegrades(t *testing.T) {
	catalog, _ := ParseQuotaCatalog([]byte(quotaCatalogFixture))
	m := catalog.Models[0]
	usage := QuotaUsage{Monthly: QuotaMeter{Percent: 10}}

	noSamples := EstimateQuota(QuotaEstimateInput{Plan: model.QuotaPlanGo, Usage: usage, Model: m})
	if noSamples.RemainingCalls != 0 || noSamples.Note == "" {
		t.Errorf("no samples should degrade with note, got %+v", noSamples)
	}
	if noSamples.RemainingUSD != 90 {
		t.Errorf("remaining USD = %v, want 90", noSamples.RemainingUSD)
	}

	badPlanModel := m
	badPlanModel.MonthlyUSD = nil
	noCap := EstimateQuota(QuotaEstimateInput{Plan: model.QuotaPlanGo, Usage: usage, Model: badPlanModel})
	if noCap.RemainingCalls != 0 || noCap.Note == "" {
		t.Errorf("missing allowance should degrade, got %+v", noCap)
	}
}

func TestQuotaClientFetchAndCache(t *testing.T) {
	var usageHits, catalogHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case openCodeGoUsagePath:
			if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
				t.Errorf("authorization = %q", got)
			}
			usageHits.Add(1)
			fmt.Fprint(w, `{"usage":{
				"rolling":{"status":"ok","percent":0,"resetsAt":"2026-11-17T12:11:50.000Z"},
				"weekly":{"status":"ok","percent":5,"resetsAt":"2026-11-23T00:00:00.000Z"},
				"monthly":{"status":"ok","percent":4,"resetsAt":"2026-12-13T12:42:22.000Z"}}}`)
		case openCodeGoCatalogPath:
			catalogHits.Add(1)
			fmt.Fprint(w, quotaCatalogFixture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewQuotaClient(2 * time.Second)
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	client.SetNow(func() time.Time { return now })
	base := srv.URL + "/inference/go"

	for i := 0; i < 3; i++ {
		usage, err := client.FetchUsage(context.Background(), base, "test-key")
		if err != nil {
			t.Fatalf("FetchUsage: %v", err)
		}
		if usage.Monthly.Percent != 4 {
			t.Fatalf("monthly percent = %v, want 4", usage.Monthly.Percent)
		}
		if usage.Monthly.ResetsAt.IsZero() {
			t.Fatalf("resetsAt not parsed: %+v", usage.Monthly)
		}
	}
	if usageHits.Load() != 1 {
		t.Errorf("usage hits = %d, want 1 (缓存)", usageHits.Load())
	}
	for i := 0; i < 2; i++ {
		if _, err := client.FetchCatalog(context.Background(), base); err != nil {
			t.Fatalf("FetchCatalog: %v", err)
		}
	}
	if catalogHits.Load() != 1 {
		t.Errorf("catalog hits = %d, want 1 (缓存)", catalogHits.Load())
	}
}

func TestQuotaClientExpiredKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"type":"authentication_error","code":"api_key_expired","message":"This API key has expired."}}`)
	}))
	defer srv.Close()

	client := NewQuotaClient(time.Second)
	_, err := client.FetchUsage(context.Background(), srv.URL+"/inference/go", "k")
	if err == nil || !strings.Contains(err.Error(), "已过期") {
		t.Fatalf("err = %v, want 过期提示", err)
	}
}
