package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"xtokenhub/internal/config"
	"xtokenhub/internal/eventbus"
	"xtokenhub/internal/gateway"
	"xtokenhub/internal/handler/admin"
	gwhandler "xtokenhub/internal/handler/gateway"
	mcp "xtokenhub/internal/handler/mcp"
	memoryhandler "xtokenhub/internal/handler/memory"
	"xtokenhub/internal/model"
	"xtokenhub/internal/provider"
	"xtokenhub/internal/repository"
	"xtokenhub/internal/router"
	"xtokenhub/internal/service"
	"xtokenhub/internal/tests/testutil"
	"xtokenhub/internal/ws"
)

// newTestEnv 构建完整路由 + 内存依赖 + mock 上游（网关不强制鉴权，便于既有用例直连）。
func newTestEnv(t *testing.T) (*gin.Engine, *httptest.Server) {
	t.Helper()
	engine, srv, _ := newTestEnvOpts(t, false)
	return engine, srv
}

// newTestEnvOpts 同 newTestEnv，可控制网关密钥强制开关并返回密钥服务。
func newTestEnvOpts(t *testing.T, requireKey bool) (*gin.Engine, *httptest.Server, *service.KeyService) {
	t.Helper()
	_, engine, srv, keySvc := newTestEnvFull(t, requireKey)
	return engine, srv, keySvc
}

// newTestEnvWithDB 同 newTestEnv，并额外返回底层数据库，供需要断言落库结果的用例使用。
func newTestEnvWithDB(t *testing.T) (*gorm.DB, *gin.Engine, *httptest.Server) {
	t.Helper()
	db, engine, srv, _ := newTestEnvFull(t, false)
	return db, engine, srv
}

// newTestEnvFull 构建完整路由 + 内存依赖 + 计价服务，返回全部句柄。
func newTestEnvFull(t *testing.T, requireKey bool) (*gorm.DB, *gin.Engine, *httptest.Server, *service.KeyService) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := testutil.NewMemoryDB(t)
	bus := eventbus.New()
	t.Cleanup(bus.Wait)

	chRepo := repository.NewChannelRepository(db)
	keyRepo := repository.NewAPIKeyRepository(db)
	logRepo := repository.NewRequestLogRepository(db)
	prober := provider.NewProber(2 * time.Second)
	upstreamTimeout := 5 * time.Second

	channelSvc := service.NewChannelService(chRepo, prober, bus)
	keySvc := service.NewKeyService(keyRepo)
	logSvc := service.NewLogService(logRepo)
	statsSvc := service.NewStatsService(logRepo, testutil.SeedDailyStats(t, db))
	// 计价：价格表存内存库，价格源用桩（不联网）；网关侧同步注入以覆盖写入时计费
	costSvc := service.NewCostService(
		repository.NewModelPriceRepository(db),
		logRepo,
		repository.NewBillingSettingsRepository(db),
		testutil.NewStubPricingSource(testPricingEntries()...),
		service.CostOptions{Enabled: true, InitialBilling: model.BillingSettings{DisplayCurrency: model.CurrencyUSD, USDRate: 7.2}},
	)
	// 价格表为空时 EnsureDefaults 会用桩源同步一次，顺带种子化计费设置
	if err := costSvc.EnsureDefaults(context.Background()); err != nil {
		t.Fatalf("初始化计价服务: %v", err)
	}
	// 节假日年历：桩源不联网
	holidaySvc := service.NewHolidayService(
		repository.NewHolidayDateRepository(db),
		testutil.NewStubHolidayFetcher(),
		service.HolidayOptions{Enabled: true},
	)
	// 记忆库：Agent API + 控制台 + MCP 三面共用；分类用桩（不联网）
	memoryRepo := repository.NewMemoryRepository(db)
	memoryNsRepo := repository.NewMemoryNamespaceRepository(db)
	memoryLinkRepo := repository.NewMemoryLinkRepository(db)
	memorySettingsRepo := repository.NewMemorySettingsRepository(db)
	memorySvc := service.NewMemoryService(memoryRepo, memoryNsRepo, memoryLinkRepo, memorySettingsRepo, service.MemoryOptions{})
	if err := memorySvc.EnsureDefaults(context.Background()); err != nil {
		t.Fatalf("播种记忆库设置: %v", err)
	}
	memoryClassifier := service.NewMemoryClassifier(memoryRepo, memoryNsRepo, memorySettingsRepo, chRepo,
		&stubClassifierLLM{}, memorySvc, service.MemoryClassifyOptions{})
	exec := gateway.NewExecutor(chRepo, logRepo, bus, upstreamTimeout)
	exec.SetPricing(costSvc)
	// 思维档位改写：规则存内存库并接入网关出站链路
	reasoningSvc := service.NewReasoningRewriteService(repository.NewReasoningRewriteRepository(db))
	exec.SetRewrites(reasoningSvc)
	hub := ws.NewHub(30*time.Second, 10*time.Second)

	engine := gin.New()
	engine.Use(gin.Recovery())
	// 嵌入一个假的静态 FS（index.html + assets/app.js）
	var memFS fstest.MapFS = fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<html>SPA</html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log(1)")},
	}
	router.Register(engine, &router.Deps{
		Cfg:            &config.Config{},
		Channels:       admin.NewChannelHandler(channelSvc),
		Keys:           admin.NewKeyHandler(keySvc),
		Logs:           admin.NewLogHandler(logSvc),
		Stats:          admin.NewStatsHandler(statsSvc),
		Pricing:        admin.NewPricingHandler(costSvc),
		Holidays:       admin.NewHolidayHandler(holidaySvc),
		ReasonRewrites: admin.NewReasoningRewriteHandler(reasoningSvc),
		WS:             admin.NewWSHandler(hub),
		Gateway:        gwhandler.NewHandler(exec, keySvc, requireKey, 1<<20),
		WebFS:          memFS,
		// 记忆库三面：Agent API 鉴权跟随 requireKey，控制台沿用无鉴权
		MemoryEnabled: true,
		MemoryAgent: memoryhandler.NewHandler(memorySvc, memoryhandler.Options{
			Source: string(model.MemorySourceAPI), KeyRequired: requireKey, Keys: keySvc,
		}),
		MemoryConsole: memoryhandler.NewHandler(memorySvc, memoryhandler.Options{
			Source: string(model.MemorySourceConsole),
		}),
		MemoryAdmin: admin.NewMemoryHandler(memorySvc, memoryClassifier),
		MemoryMCP:   mcp.NewHandler(memorySvc, keySvc, requireKey),
	})

	srv := httptest.NewServer(engine)
	t.Cleanup(func() {
		hub.Close()
		srv.Close()
	})
	return db, engine, srv, keySvc
}

// stubClassifierLLM 分类补全桩：固定返回空归类，不联网。
type stubClassifierLLM struct{}

// Classify 实现 service.ClassifierLLM。
func (s *stubClassifierLLM) Classify(_ context.Context, _ *model.Channel, _, _, _ string) (string, error) {
	return `{"assignments":[]}`, nil
}

// testPricingEntries 测试价格表：一个 OpenAI 系模型 + 一个带长上下文分档的 Anthropic 系模型。
func testPricingEntries() []provider.ModelPriceEntry {
	return []provider.ModelPriceEntry{
		{
			Model: "gpt-4o", Provider: "openai",
			InputCostPerToken: 0.0000025, OutputCostPerToken: 0.00001,
			CacheReadCostPerToken: 0.00000125,
		},
		{
			Model: "claude-sonnet-4", Provider: "anthropic",
			InputCostPerToken: 0.000003, OutputCostPerToken: 0.000015,
			CacheReadCostPerToken: 0.0000003, CacheWriteCostPerToken: 0.00000375,
			ThresholdTokens:        200000,
			InputCostAbovePerToken: 0.000006, OutputCostAbovePerToken: 0.0000225,
		},
	}
}

func doJSON(t *testing.T, srv *httptest.Server, method, path string, body any) (int, map[string]any, []byte) {
	t.Helper()
	var reader *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = strings.NewReader(string(b))
	} else {
		reader = strings.NewReader("")
	}
	req, _ := http.NewRequest(method, srv.URL+path, reader)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io_readAll(resp)
	var env map[string]any
	_ = json.Unmarshal(raw, &env)
	return resp.StatusCode, env, raw
}

func io_readAll(resp *http.Response) ([]byte, error) {
	return io.ReadAll(resp.Body)
}

func TestAdminChannelCRUD(t *testing.T) {
	_, srv := newTestEnv(t)

	// 创建
	code, env, _ := doJSON(t, srv, "POST", "/api/v1/channels", map[string]any{
		"name": "openai-main", "provider": "openai_compatible",
		"base_url": "https://api.openai.com", "api_key": "sk-1",
		"models": []string{"gpt-4o"}, "priority": 10,
	})
	if code != 200 || env["code"] != float64(0) {
		t.Fatalf("create: %d %v", code, env)
	}
	ch := env["data"].(map[string]any)
	id := int64(ch["id"].(float64))

	// 列表
	code, env, _ = doJSON(t, srv, "GET", "/api/v1/channels", nil)
	if code != 200 || env["code"] != float64(0) {
		t.Fatalf("list: %d", code)
	}
	page := env["data"].(map[string]any)
	if page["total"] != float64(1) {
		t.Errorf("total = %v", page["total"])
	}

	// 更新
	code, env, _ = doJSON(t, srv, "PUT", "/api/v1/channels/"+itoa(id), map[string]any{
		"name": "openai-main", "provider": "openai_compatible",
		"base_url": "https://api2.openai.com", "api_key": "sk-2", "priority": 5,
	})
	if code != 200 || env["code"] != float64(0) {
		t.Fatalf("update: %d %v", code, env)
	}

	// 详情
	_, env, _ = doJSON(t, srv, "GET", "/api/v1/channels/"+itoa(id), nil)
	if env["data"].(map[string]any)["base_url"] != "https://api2.openai.com" {
		t.Errorf("update 未生效: %v", env["data"])
	}

	// 删除
	code, _, _ = doJSON(t, srv, "DELETE", "/api/v1/channels/"+itoa(id), nil)
	if code != 200 {
		t.Fatalf("delete: %d", code)
	}
	code, env, _ = doJSON(t, srv, "GET", "/api/v1/channels/"+itoa(id), nil)
	if code != 404 {
		t.Errorf("删除后 get 应 404: %d", code)
	}

	// 参数错误
	code, _, _ = doJSON(t, srv, "POST", "/api/v1/channels", map[string]any{"name": ""})
	if code != 400 {
		t.Errorf("非法参数应 400: %d", code)
	}
}

func itoa(n int64) string {
	return json.Number(int64String(n)).String()
}

func int64String(n int64) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	if neg {
		return "-" + digits
	}
	return digits
}

func TestAdminStatsEndpoints(t *testing.T) {
	_, srv := newTestEnv(t)
	for _, path := range []string{
		"/api/v1/stats/summary?hours=24",
		"/api/v1/stats/trend?days=7",
		"/api/v1/stats/by-model?hours=24",
		"/api/v1/stats/by-channel?hours=24",
		"/api/v1/stats/live-sessions?limit=20",
		"/api/v1/logs?page=1&per_page=10",
	} {
		code, env, _ := doJSON(t, srv, "GET", path, nil)
		if code != 200 || env["code"] != float64(0) {
			t.Errorf("GET %s: %d %v", path, code, env)
		}
	}
}

func TestGatewayEndpointsValidation(t *testing.T) {
	_, srv := newTestEnv(t)

	// 非法 JSON -> 400
	code, _, raw := doJSON(t, srv, "POST", "/v1/chat/completions", map[string]any{"bad": 1})
	if code != 400 {
		t.Errorf("非法请求应 400: %d body=%s", code, raw)
	}
	// anthropic 协议缺 max_tokens -> 400
	code, _, _ = doJSON(t, srv, "POST", "/v1/messages", map[string]any{
		"model": "claude", "messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	if code != 400 {
		t.Errorf("缺 max_tokens 应 400: %d", code)
	}
	// responses 协议缺 input -> 400
	code, _, _ = doJSON(t, srv, "POST", "/v1/responses", map[string]any{"model": "m"})
	if code != 400 {
		t.Errorf("缺 input 应 400: %d", code)
	}
	// 无渠道 -> 503 + 错误日志落库（通过 logs 接口验证）
	code, _, raw = doJSON(t, srv, "POST", "/v1/chat/completions", map[string]any{
		"model": "gpt-4o", "messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	if code != 503 {
		t.Errorf("无渠道应 503: %d %s", code, raw)
	}
	_, env, _ := doJSON(t, srv, "GET", "/api/v1/logs", nil)
	items := env["data"].(map[string]any)["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("无渠道请求应记录日志: %d", len(items))
	}
	item := items[0].(map[string]any)
	if _, ok := item["request_summary"]; ok {
		t.Error("日志列表不应携带详情专用字段 request_summary")
	}
	// 请求详情接口按需返回轻量摘要，不包含消息正文。
	id := int(item["id"].(float64))
	code, detailEnv, raw := doJSON(t, srv, "GET", fmt.Sprintf("/api/v1/logs/%d", id), nil)
	if code != 200 || detailEnv["code"] != float64(0) {
		t.Fatalf("GET 日志详情: %d %s", code, raw)
	}
	detail := detailEnv["data"].(map[string]any)
	summary, _ := detail["request_summary"].(string)
	if !strings.Contains(summary, `"model":"gpt-4o"`) || strings.Contains(summary, `"hi"`) {
		t.Errorf("详情摘要错误: %q", summary)
	}
}

// TestLiveSessionsEndpointContract 校验会话聚合接口的 JSON 字段与前端类型一致，
// 且带 session_id 的请求被合并为一行、合计覆盖全部请求。
func TestLiveSessionsEndpointContract(t *testing.T) {
	_, srv := newTestEnv(t)

	// 通过网关发起 3 次同会话请求（无渠道 -> 503，但日志照常落库）
	for i := 0; i < 3; i++ {
		req, _ := http.NewRequest("POST", srv.URL+"/v1/chat/completions",
			strings.NewReader(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Session-Id", "sess-contract")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}

	_, env, raw := doJSON(t, srv, "GET", "/api/v1/stats/live-sessions?limit=20", nil)
	if env["code"] != float64(0) {
		t.Fatalf("接口失败: %s", raw)
	}
	items, ok := env["data"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("应返回 1 个会话组, got %s", raw)
	}
	g := items[0].(map[string]any)
	// 前端 LiveSession 契约字段
	for _, k := range []string{
		"key", "session_id", "requests", "prompt_tokens", "completion_tokens",
		"total_tokens", "cached_tokens", "total_ms", "errors",
		"first_at", "last_at", "user_agent", "key_name", "models", "channels", "protocols", "modes",
	} {
		if _, ok := g[k]; !ok {
			t.Errorf("响应缺少字段 %q: %s", k, raw)
		}
	}
	if g["session_id"] != "sess-contract" {
		t.Errorf("session_id = %v, want sess-contract", g["session_id"])
	}
	if g["requests"] != float64(3) {
		t.Errorf("requests = %v, want 3（同会话合并）", g["requests"])
	}
	if g["key"] != "sess:sess-contract" {
		t.Errorf("key = %v, want sess:sess-contract", g["key"])
	}
}

// mockNativeUpstream 带原生 chat 端点的上游。
func mockNativeUpstream(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"c1","choices":[{"message":{"role":"assistant","content":"pong"}}],
			"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestGatewayEndToEndPassthrough(t *testing.T) {
	_, srv := newTestEnv(t)
	up := mockNativeUpstream(t)

	// 建渠道并探测
	code, env, _ := doJSON(t, srv, "POST", "/api/v1/channels", map[string]any{
		"name": "mock", "provider": "openai_compatible", "base_url": up.URL, "api_key": "k",
	})
	if code != 200 {
		t.Fatalf("create: %d", code)
	}
	id := int64(env["data"].(map[string]any)["id"].(float64))
	code, env, _ = doJSON(t, srv, "POST", "/api/v1/channels/"+itoa(id)+"/probe", nil)
	if code != 200 || env["code"] != float64(0) {
		t.Fatalf("probe: %d %v", code, env)
	}

	// 网关请求（原生协议 -> 透传）
	req, _ := http.NewRequest("POST", srv.URL+"/v1/chat/completions",
		strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "claude-cli/2.0.1 (external, cli)")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw := make([]byte, 4096)
	n, _ := resp.Body.Read(raw)
	if !strings.Contains(string(raw[:n]), `"content":"pong"`) {
		t.Errorf("透传响应: %s", raw[:n])
	}

	// 日志记录了透传模式、usage 与调用方 User-Agent
	_, env, _ = doJSON(t, srv, "GET", "/api/v1/logs", nil)
	item := env["data"].(map[string]any)["items"].([]any)[0].(map[string]any)
	if item["forward_mode"] != "native_passthrough" || item["prompt_tokens"] != float64(3) {
		t.Errorf("日志错误: %v", item)
	}
	if item["user_agent"] != "claude-cli/2.0.1 (external, cli)" {
		t.Errorf("user_agent 未记录: %v", item["user_agent"])
	}
}

func TestStaticSPA(t *testing.T) {
	_, srv := newTestEnv(t)

	// 静态资源直出
	resp, err := http.Get(srv.URL + "/assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b := make([]byte, 64)
	n, _ := resp.Body.Read(b)
	if !strings.Contains(string(b[:n]), "console.log") {
		t.Errorf("静态资源: %s", b[:n])
	}

	// SPA fallback
	resp2, err := http.Get(srv.URL + "/some/spa/route")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	b2 := make([]byte, 64)
	n2, _ := resp2.Body.Read(b2)
	if !strings.Contains(string(b2[:n2]), "SPA") {
		t.Errorf("SPA fallback: %s", b2[:n2])
	}

	// /api 未知路径 -> 404 JSON（不 fallback 到 HTML）
	resp3, err := http.Get(srv.URL + "/api/v1/unknown")
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != 404 {
		t.Errorf("未知 api 应 404: %d", resp3.StatusCode)
	}
}

func TestHealthz(t *testing.T) {
	_, srv := newTestEnv(t)
	code, env, _ := doJSON(t, srv, "GET", "/healthz", nil)
	if code != 200 || env["status"] != "ok" {
		t.Errorf("healthz: %d %v", code, env)
	}
}
