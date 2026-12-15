package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"xtokenhub/internal/model"
)

// OpenCode Go 额度查询与估算。
//
// Go 订阅的用量不像余额那样有绝对金额，只暴露三个窗口的已用百分比：
//
//	GET {origin}/inference/go/v1/usage  → rolling/weekly/monthly
//
// 百分比必须结合目录里的「该模型 100% 对应多少美元」才能换算金额：
//
//	GET {origin}/inference/go/v1/models → limit/cost/go.monthly_usage
//
// 这两个端点未出现在官方公开文档里，但 OpenCode 客户端与 Console 实际使用它们；
// 这里集中封装，端点变化只需改本文件。
const (
	openCodeGoUsagePath   = "/inference/go/v1/usage"
	openCodeGoCatalogPath = "/inference/go/v1/models"

	// openCodeGoUsageTTL 用量缓存：同一 API Key 可能被多个渠道复用，短缓存避免重复请求。
	openCodeGoUsageTTL = 60 * time.Second
	// openCodeGoCatalogTTL 模型目录缓存：目录变化很慢，长缓存即可。
	openCodeGoCatalogTTL = 6 * time.Hour
	// openCodeGoErrTTL 失败短缓存：上游故障时避免每次刷新都打满超时。
	openCodeGoErrTTL = 30 * time.Second
)

// IsOpenCodeGo 判断 BaseURL 是否指向 OpenCode Go（含新旧两种挂载前缀）：
//
//	https://opencode.ai/inference/go
//	https://opencode.ai/inference/go/openai
//	https://opencode.ai/zen/go
func IsOpenCodeGo(baseURL string) bool {
	root, ok := NormalizeBaseURL(baseURL)
	if !ok {
		return false
	}
	u, err := url.Parse(root)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host != "opencode.ai" && !strings.HasSuffix(host, ".opencode.ai") {
		return false
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(segs) < 2 {
		return false
	}
	switch segs[0] {
	case "inference", "zen":
		return segs[1] == "go"
	}
	return false
}

// QuotaMeter 单个用量窗口。
type QuotaMeter struct {
	Status   string    `json:"status"`    // ok | rate-limited
	Percent  float64   `json:"percent"`   // 已用百分比（相对该窗口自身额度）
	ResetsAt time.Time `json:"resets_at"` // 窗口重置时间（UTC）
}

// Remaining 该窗口剩余百分比。
func (m QuotaMeter) Remaining() float64 {
	return clampPercent(100 - m.Percent)
}

// QuotaUsage 三个窗口的用量快照。
type QuotaUsage struct {
	Rolling   QuotaMeter `json:"rolling"`
	Weekly    QuotaMeter `json:"weekly"`
	Monthly   QuotaMeter `json:"monthly"`
	FetchedAt time.Time  `json:"fetched_at"`
}

// QuotaModel Go 目录里的一个模型（价格单位：USD / 百万 token）。
type QuotaModel struct {
	ID                  string             `json:"id"`
	Name                string             `json:"name"`
	Context             int64              `json:"context"`
	MaxOutput           int64              `json:"max_output"`
	InputPerMillion     float64            `json:"input_per_million"`
	OutputPerMillion    float64            `json:"output_per_million"`
	CacheReadPerMillion float64            `json:"cache_read_per_million"`
	MonthlyUSD          map[string]float64 `json:"monthly_usd"` // 档位 -> 100% 额度（美元）

	multipliers []quotaMultiplier
}

// MonthlyAllowance 当前档位 100% 对应的美元值；缺失返回 0。
func (m QuotaModel) MonthlyAllowance(plan string) float64 {
	if len(m.MonthlyUSD) == 0 {
		return 0
	}
	return m.MonthlyUSD[model.NormalizeQuotaPlan(plan)]
}

// AverageMultiplier 按时段规则求一周内的平均倍率（峰时 2x 等）。
// 没有规则时返回 1。
func (m QuotaModel) AverageMultiplier(now time.Time) float64 {
	if len(m.multipliers) == 0 {
		return 1
	}
	utc := now.UTC()
	day := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	offset := (int(day.Weekday()) + 6) % 7 // 周一 = 0
	start := day.AddDate(0, 0, -offset)
	sum := 0.0
	for h := 0; h < 7*24; h++ {
		at := start.Add(time.Duration(h) * time.Hour)
		factor := 1.0
		for i := range m.multipliers {
			if m.multipliers[i].activeAt(at) && m.multipliers[i].Factor > factor {
				factor = m.multipliers[i].Factor
			}
		}
		sum += factor
	}
	return sum / (7 * 24)
}

// QuotaInfo 渠道额度快照（余额行里 provider=opencode_go 时使用）。
type QuotaInfo struct {
	Plan         string       `json:"plan"`
	Rolling      QuotaMeter   `json:"rolling"`
	Weekly       QuotaMeter   `json:"weekly"`
	Monthly      QuotaMeter   `json:"monthly"`
	Models       []QuotaModel `json:"models"`
	FetchedAt    time.Time    `json:"fetched_at"`
	CatalogAt    *time.Time   `json:"catalog_at,omitempty"`
	CatalogError string       `json:"catalog_error,omitempty"`
}

// CallProfile 某个模型在一段时间内的调用画像（按上游计费口径分组）。
type CallProfile struct {
	Model            string
	Style            model.UsageStyle
	Requests         int64
	PromptTokens     int64
	CompletionTokens int64
	CachedTokens     int64
	CacheWriteTokens int64
}

// QuotaEstimate 额度换算结果。
//
// Remaining* 是「本计费周期还剩多少」；Window* 是「当前限流窗口内还能用多少」。
// 5h/周窗口是速率限制（月额度的 20% / 50%），不是总预算，所以两者分开给出：
// 只有窗口用量逼近上限时 Window* 才会小于 Remaining*。
type QuotaEstimate struct {
	Model            string  `json:"model"`
	Plan             string  `json:"plan"`
	RemainingUSD     float64 `json:"remaining_usd"`
	RemainingPercent float64 `json:"remaining_percent"` // 月额度剩余百分比
	BindingWindow    string  `json:"binding_window"`    // monthly | weekly | rolling（当前最先触发的）
	Limited          bool    `json:"limited"`           // 是否有窗口已限流

	RemainingCalls  int64 `json:"remaining_calls"`
	RemainingTokens int64 `json:"remaining_tokens"`
	RemainingPrompt int64 `json:"remaining_prompt_tokens"`
	RemainingOutput int64 `json:"remaining_completion_tokens"`

	WindowUSD     float64 `json:"window_usd"`
	WindowPercent float64 `json:"window_percent"`
	WindowCalls   int64   `json:"window_calls"`
	WindowTokens  int64   `json:"window_tokens"`

	AvgTokensPerCall int64   `json:"avg_tokens_per_call"`
	AvgCostPerCall   float64 `json:"avg_cost_per_call"`
	RequestsPerDay   float64 `json:"requests_per_day"`
	RemainingDays    float64 `json:"remaining_days"`
	Samples          int64   `json:"samples"`
	Basis            string  `json:"basis"`      // 7d
	Confidence       string  `json:"confidence"` // low | medium | high
	Note             string  `json:"note,omitempty"`
}

// QuotaEstimateInput 估算输入。
type QuotaEstimateInput struct {
	Plan     string
	Usage    QuotaUsage
	Model    QuotaModel
	Profiles []CallProfile // 同一模型的多种计费口径
	Now      time.Time
}

// EstimateQuota 把剩余额度百分比换算成金额、可调用次数与 token。
//
// 口径：
//   - 月窗口决定总预算；5h = 月额度 20%，周 = 50%，二者是速率限制；
//   - Remaining* 按「月额度剩余」算；Window* 按「最先触发的限流窗口」算；
//   - 单次成本 = 画像的 token 均值 × 目录价格 × 一周平均峰谷倍率；
//   - 样本不足/模型无价/目录缺档位时降级为「只给百分比」，不编造次数。
func EstimateQuota(in QuotaEstimateInput) QuotaEstimate {
	plan := model.NormalizeQuotaPlan(in.Plan)
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	out := QuotaEstimate{Model: in.Model.ID, Plan: plan, Basis: "7d", Confidence: "low"}

	monthlyFrac := in.Usage.Monthly.Remaining() / 100
	weeklyRate := in.Usage.Weekly.Remaining() / 100 * 0.5
	rollingRate := in.Usage.Rolling.Remaining() / 100 * 0.2
	windowFrac := monthlyFrac
	out.BindingWindow = "monthly"
	if weeklyRate < windowFrac {
		windowFrac, out.BindingWindow = weeklyRate, "weekly"
	}
	if rollingRate < windowFrac {
		windowFrac, out.BindingWindow = rollingRate, "rolling"
	}
	if in.Usage.Monthly.Status == "rate-limited" || in.Usage.Monthly.Percent >= 100 {
		out.Limited = true
	}
	if in.Usage.Weekly.Status == "rate-limited" || in.Usage.Weekly.Percent >= 100 {
		out.Limited = true
	}
	if in.Usage.Rolling.Status == "rate-limited" || in.Usage.Rolling.Percent >= 100 {
		out.Limited = true
	}
	out.RemainingPercent = round2(monthlyFrac * 100)
	out.WindowPercent = round2(windowFrac * 100)

	capUSD := in.Model.MonthlyAllowance(plan)
	if capUSD <= 0 {
		out.Note = "该模型在当前档位的额度表中没有月额度，仅显示百分比"
		return out
	}
	out.RemainingUSD = round2(capUSD * monthlyFrac)
	out.WindowUSD = round2(capUSD * windowFrac)

	var totalReq, totalPrompt, totalCompletion int64
	var totalCost float64
	for _, p := range in.Profiles {
		if p.Requests <= 0 {
			continue
		}
		uncached := p.PromptTokens - p.CachedTokens
		if p.Style == model.UsageStyleAnthropic {
			uncached = p.PromptTokens
		}
		if uncached < 0 {
			uncached = 0
		}
		cost := float64(uncached)*in.Model.InputPerMillion +
			float64(p.CachedTokens)*in.Model.CacheReadPerMillion +
			float64(p.CacheWriteTokens)*in.Model.InputPerMillion +
			float64(p.CompletionTokens)*in.Model.OutputPerMillion
		totalCost += cost / 1e6
		totalReq += p.Requests
		totalPrompt += p.PromptTokens
		totalCompletion += p.CompletionTokens
	}
	if totalReq <= 0 {
		out.Note = "近 7 天没有本网关的调用样本，暂不估算次数"
		return out
	}
	out.Samples = totalReq
	out.AvgTokensPerCall = int64(math.Round(float64(totalPrompt+totalCompletion) / float64(totalReq)))
	out.RequestsPerDay = round2(float64(totalReq) / 7)
	perCall := totalCost / float64(totalReq)
	perCall *= in.Model.AverageMultiplier(now)
	out.AvgCostPerCall = round6(perCall)
	if perCall <= 0 {
		out.Note = "模型未配置价格，无法把额度换算成次数"
		return out
	}
	out.RemainingCalls = int64(out.RemainingUSD / perCall)
	out.RemainingTokens = out.RemainingCalls * out.AvgTokensPerCall
	out.RemainingPrompt = int64(float64(out.RemainingCalls) * float64(totalPrompt) / float64(totalReq))
	out.RemainingOutput = int64(float64(out.RemainingCalls) * float64(totalCompletion) / float64(totalReq))
	out.WindowCalls = int64(out.WindowUSD / perCall)
	out.WindowTokens = out.WindowCalls * out.AvgTokensPerCall
	if out.Limited {
		out.WindowCalls = 0
		out.WindowTokens = 0
	}
	if out.RequestsPerDay > 0 {
		out.RemainingDays = round1(float64(out.RemainingCalls) / out.RequestsPerDay)
	}
	switch {
	case totalReq >= 20:
		out.Confidence = "high"
	case totalReq >= 3:
		out.Confidence = "medium"
	}
	return out
}

// QuotaClient OpenCode Go 用量/目录客户端（带内存缓存）。
type QuotaClient struct {
	http           *http.Client
	usageTTL       time.Duration
	catalogTTL     time.Duration
	now            func() time.Time
	originOverride string // 测试/私有部署覆盖 origin（空 = 从 BaseURL 推导）

	mu       sync.Mutex
	usage    map[string]quotaUsageCache
	catalogs map[string]quotaCatalogCache
}

type quotaUsageCache struct {
	usage   *QuotaUsage
	err     error
	expires time.Time
}

type quotaCatalogCache struct {
	catalog *QuotaCatalog
	err     error
	expires time.Time
}

// QuotaCatalog Go 模型目录。
type QuotaCatalog struct {
	Models    []QuotaModel
	FetchedAt time.Time
}

// NewQuotaClient 构造额度客户端；timeout <= 0 取 15 秒。
func NewQuotaClient(timeout time.Duration) *QuotaClient {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &QuotaClient{
		http:       &http.Client{Timeout: timeout},
		usageTTL:   openCodeGoUsageTTL,
		catalogTTL: openCodeGoCatalogTTL,
		now:        time.Now,
		usage:      map[string]quotaUsageCache{},
		catalogs:   map[string]quotaCatalogCache{},
	}
}

// SetNow 覆盖时钟（测试注入）。
func (c *QuotaClient) SetNow(f func() time.Time) {
	if f != nil {
		c.now = f
	}
}

// SetOriginOverride 覆盖请求 origin（测试或私有部署注入；空串恢复按 BaseURL 推导）。
func (c *QuotaClient) SetOriginOverride(origin string) {
	c.originOverride = strings.TrimRight(strings.TrimSpace(origin), "/")
}

func (c *QuotaClient) resolveOrigin(baseURL string) (string, error) {
	if c.originOverride != "" {
		return c.originOverride, nil
	}
	return originOf(baseURL)
}

// FetchUsage 查询某个 API Key 的三窗口用量。相同 origin + key 在 TTL 内复用。
func (c *QuotaClient) FetchUsage(ctx context.Context, baseURL, apiKey string) (*QuotaUsage, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("未配置 OpenCode Go API Key")
	}
	origin, err := c.resolveOrigin(baseURL)
	if err != nil {
		return nil, err
	}
	cacheKey := origin + "|" + keyDigest(apiKey)
	now := c.now()
	c.mu.Lock()
	if hit, ok := c.usage[cacheKey]; ok && hit.expires.After(now) {
		c.mu.Unlock()
		if hit.err != nil {
			return nil, hit.err
		}
		return hit.usage, nil
	}
	c.mu.Unlock()

	usage, ferr := c.fetchUsage(ctx, origin, apiKey)
	ttl := c.usageTTL
	if ferr != nil {
		ttl = openCodeGoErrTTL
	}
	c.mu.Lock()
	c.usage[cacheKey] = quotaUsageCache{usage: usage, err: ferr, expires: c.now().Add(ttl)}
	c.mu.Unlock()
	return usage, ferr
}

func (c *QuotaClient) fetchUsage(ctx context.Context, origin, apiKey string) (*QuotaUsage, error) {
	endpoint := origin + openCodeGoUsagePath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("构造用量请求: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", endpoint, err)
	}
	defer Drain(resp)
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("OpenCode Go API Key 无效或已过期（HTTP 401）：%s", openCodeGoAuthHint(body))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GET %s → HTTP %d: %s", endpoint, resp.StatusCode, ExtractErrorDetail(body))
	}
	var raw struct {
		Usage struct {
			Rolling quotaMeterJSON `json:"rolling"`
			Weekly  quotaMeterJSON `json:"weekly"`
			Monthly quotaMeterJSON `json:"monthly"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("解析用量响应: %w", err)
	}
	// 三个窗口缺一不可：字段缺失通常意味着上游改版，宁可报错也不展示半截数据。
	if raw.Usage.Rolling.ResetsAt == "" && raw.Usage.Weekly.ResetsAt == "" && raw.Usage.Monthly.ResetsAt == "" {
		return nil, fmt.Errorf("用量响应缺少窗口数据: %s", truncate(string(body), 200))
	}
	return &QuotaUsage{
		Rolling:   raw.Usage.Rolling.toMeter(),
		Weekly:    raw.Usage.Weekly.toMeter(),
		Monthly:   raw.Usage.Monthly.toMeter(),
		FetchedAt: c.now(),
	}, nil
}

// FetchCatalog 拉取模型目录。按 origin 缓存。
func (c *QuotaClient) FetchCatalog(ctx context.Context, baseURL string) (*QuotaCatalog, error) {
	origin, err := c.resolveOrigin(baseURL)
	if err != nil {
		return nil, err
	}
	now := c.now()
	c.mu.Lock()
	if hit, ok := c.catalogs[origin]; ok && hit.expires.After(now) {
		c.mu.Unlock()
		if hit.err != nil {
			return nil, hit.err
		}
		return hit.catalog, nil
	}
	c.mu.Unlock()

	catalog, ferr := c.fetchCatalog(ctx, origin)
	ttl := c.catalogTTL
	if ferr != nil {
		ttl = openCodeGoErrTTL
	}
	c.mu.Lock()
	c.catalogs[origin] = quotaCatalogCache{catalog: catalog, err: ferr, expires: c.now().Add(ttl)}
	c.mu.Unlock()
	return catalog, ferr
}

func (c *QuotaClient) fetchCatalog(ctx context.Context, origin string) (*QuotaCatalog, error) {
	endpoint := origin + openCodeGoCatalogPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("构造目录请求: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", endpoint, err)
	}
	defer Drain(resp)
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GET %s → HTTP %d: %s", endpoint, resp.StatusCode, ExtractErrorDetail(body))
	}
	catalog, err := ParseQuotaCatalog(body)
	if err != nil {
		return nil, err
	}
	catalog.FetchedAt = c.now()
	return catalog, nil
}

// quotaMeterJSON 上游用量窗口（时间字符串）。
type quotaMeterJSON struct {
	Status   string  `json:"status"`
	Percent  float64 `json:"percent"`
	ResetsAt string  `json:"resetsAt"`
}

func (m quotaMeterJSON) toMeter() QuotaMeter {
	at, _ := time.Parse(time.RFC3339, strings.TrimSpace(m.ResetsAt))
	return QuotaMeter{Status: strings.TrimSpace(m.Status), Percent: clampPercent(m.Percent), ResetsAt: at}
}

// ParseQuotaCatalog 解析 /inference/go/v1/models 的富模型列表。
func ParseQuotaCatalog(body []byte) (*QuotaCatalog, error) {
	var raw struct {
		Data []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Type  string `json:"type"`
			Limit struct {
				Context int64 `json:"context"`
				Output  int64 `json:"output"`
			} `json:"limit"`
			Cost struct {
				Text *struct {
					Input struct {
						Price float64 `json:"price"`
						Cache *struct {
							Read float64 `json:"read"`
						} `json:"cache"`
					} `json:"input"`
					Output struct {
						Price float64 `json:"price"`
					} `json:"output"`
				} `json:"text"`
				Multipliers []quotaMultiplier `json:"multipliers"`
			} `json:"cost"`
			Go *struct {
				MonthlyUsage map[string]float64 `json:"monthly_usage"`
			} `json:"go"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("解析 Go 模型目录: %w", err)
	}
	out := &QuotaCatalog{Models: make([]QuotaModel, 0, len(raw.Data))}
	for _, m := range raw.Data {
		if strings.TrimSpace(m.ID) == "" {
			continue
		}
		if t := strings.ToLower(strings.TrimSpace(m.Type)); t != "" && t != "chat" {
			continue
		}
		qm := QuotaModel{
			ID:        m.ID,
			Name:      firstNonEmpty(m.Name, m.ID),
			Context:   m.Limit.Context,
			MaxOutput: m.Limit.Output,
		}
		if m.Cost.Text != nil {
			qm.InputPerMillion = m.Cost.Text.Input.Price
			qm.OutputPerMillion = m.Cost.Text.Output.Price
			if m.Cost.Text.Input.Cache != nil {
				qm.CacheReadPerMillion = m.Cost.Text.Input.Cache.Read
			}
		}
		qm.multipliers = m.Cost.Multipliers
		if m.Go != nil {
			qm.MonthlyUSD = m.Go.MonthlyUsage
		}
		out.Models = append(out.Models, qm)
	}
	if len(out.Models) == 0 {
		return nil, fmt.Errorf("Go 模型目录为空")
	}
	return out, nil
}

// quotaMultiplier 峰谷倍率规则（OpenCode 目录用 UTC 星期 + 小时区间描述）。
type quotaMultiplier struct {
	When struct {
		Days struct {
			In []string `json:"in"`
		} `json:"utc_days"`
		Any []struct {
			All []struct {
				Hours struct {
					GTE string `json:"gte"`
					LT  string `json:"lt"`
				} `json:"utc_hours"`
			} `json:"all"`
		} `json:"any"`
	} `json:"when"`
	Factor float64 `json:"factor"`
}

// activeAt 判断某一时刻是否命中规则。
func (m quotaMultiplier) activeAt(t time.Time) bool {
	utc := t.UTC()
	if len(m.When.Days.In) > 0 {
		day := strings.ToLower(utc.Weekday().String()[:3])
		found := false
		for _, d := range m.When.Days.In {
			if strings.HasPrefix(strings.ToLower(d), day) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if len(m.When.Any) == 0 {
		return true
	}
	minutes := utc.Hour()*60 + utc.Minute()
	for _, group := range m.When.Any {
		all := true
		for _, cond := range group.All {
			start, ok1 := parseClock(cond.Hours.GTE, 0)
			end, ok2 := parseClock(cond.Hours.LT, 24*60)
			if !ok1 || !ok2 {
				all = false
				break
			}
			inRange := start <= end && minutes >= start && minutes < end
			if start > end { // 跨零点
				inRange = minutes >= start || minutes < end
			}
			if !inRange {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

func parseClock(s string, def int) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return def, true
	}
	parts := strings.SplitN(s, ":", 2)
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 24 {
		return 0, false
	}
	m := 0
	if len(parts) == 2 {
		m, err = strconv.Atoi(parts[1])
		if err != nil || m < 0 || m > 59 {
			return 0, false
		}
	}
	if h == 24 && m > 0 {
		return 0, false
	}
	return h*60 + m, true
}

// originOf 取 BaseURL 的 scheme://host，忽略挂载路径（Go 的端点固定在主域名）。
func originOf(baseURL string) (string, error) {
	root, ok := NormalizeBaseURL(baseURL)
	if !ok {
		return "", errInvalidBaseURL(baseURL)
	}
	u, err := url.Parse(root)
	if err != nil {
		return "", errInvalidBaseURL(baseURL)
	}
	return u.Scheme + "://" + u.Host, nil
}

func keyDigest(key string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(key)))
	return hex.EncodeToString(sum[:8])
}

// openCodeGoAuthHint 从 401 包体中提取可读原因（如 api_key_expired）。
func openCodeGoAuthHint(body []byte) string {
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil {
		if e.Error.Code == "api_key_expired" {
			return "API Key 已过期，请在 Console 创建新 Key 并更新渠道"
		}
		if e.Error.Message != "" {
			return e.Error.Message
		}
	}
	return truncate(ExtractErrorDetail(body), 200)
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }
