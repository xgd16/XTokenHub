package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	anySearchMaxBody          = 2 << 20
	anySearchExtractRunes     = 24000
	anySearchEndpointCooldown = 2 * time.Minute
	anySearchDefaultBaseURL   = "https://api.anysearch.com"
	anySearchChinaBaseURL     = "https://api.cn.anysearch.com"
)

// AnySearchResult 是搜索工具返回的一条网页摘要。
type AnySearchResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
}

// AnySearchExtract 是页面提取工具返回的正文。调用方必须把它视为不可信数据。
type AnySearchExtract struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
}

// AnySearchClient 是 AnySearch 官方 REST API 的最小适配器，只暴露研究 Agent
// 需要的搜索、正文提取和凭据验证，不提供任意 HTTP 请求能力。
type AnySearchClient struct {
	endpoints []string
	client    *http.Client
	now       func() time.Time

	mu        sync.Mutex
	sticky    int
	downUntil []time.Time
}

func NewAnySearchClient(timeout time.Duration) *AnySearchClient {
	if configured := strings.TrimRight(strings.TrimSpace(os.Getenv("ANYSEARCH_API_BASE_URL")), "/"); configured != "" {
		// 显式覆盖地址通常表示部署者提供了自建代理或指定区域节点；
		// 不能把同一把 Key 再发送到其他主机。
		return NewAnySearchClientWithEndpoints(timeout, []string{configured})
	}
	return NewAnySearchClientWithEndpoints(timeout, []string{anySearchDefaultBaseURL, anySearchChinaBaseURL})
}

// NewAnySearchClientWithEndpoints 构造带官方节点回退的 AnySearch 客户端。
// 主节点失败时会暂时冷却并切换下一官方节点，避免研究 Agent 在每一步重复等待同一超时。
func NewAnySearchClientWithEndpoints(timeout time.Duration, endpoints []string) *AnySearchClient {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	clean := make([]string, 0, len(endpoints))
	seen := map[string]bool{}
	for _, endpoint := range endpoints {
		endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
		if endpoint == "" || seen[endpoint] {
			continue
		}
		seen[endpoint] = true
		clean = append(clean, endpoint)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = dialer.DialContext
	transport.TLSHandshakeTimeout = 8 * time.Second
	transport.ResponseHeaderTimeout = timeout
	transport.ExpectContinueTimeout = time.Second
	return &AnySearchClient{
		endpoints: clean,
		client: &http.Client{
			Timeout:   timeout,
			Transport: transport,
		},
		now:       time.Now,
		downUntil: make([]time.Time, len(clean)),
	}
}

type anySearchEnvelope[T any] struct {
	Data      T      `json:"data"`
	Message   string `json:"message"`
	Code      any    `json:"code"`
	RequestID string `json:"request_id"`
}

type anySearchResultWire struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
	Snippet string `json:"snippet"`
}

type anySearchHTTPError struct {
	Endpoint string
	Status   int
	Message  string
}

func (e *anySearchHTTPError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("%s HTTP %d: %s", e.Endpoint, e.Status, e.Message)
	}
	return fmt.Sprintf("%s HTTP %d", e.Endpoint, e.Status)
}

func (a *AnySearchClient) Search(ctx context.Context, key, query string, maxResults int) ([]AnySearchResult, error) {
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("搜索词不能为空")
	}
	if maxResults <= 0 {
		maxResults = 5
	}
	if maxResults > 10 {
		maxResults = 10
	}
	payload := map[string]any{"query": query, "max_results": maxResults}
	var env anySearchEnvelope[struct {
		Results []anySearchResultWire `json:"results"`
	}]
	if err := a.post(ctx, "/v1/search", key, payload, &env); err != nil {
		return nil, err
	}
	wire := env.Data.Results
	if len(wire) > 10 {
		wire = wire[:10]
	}
	results := make([]AnySearchResult, 0, len(wire))
	for i := range wire {
		content := firstNonEmpty(wire[i].Content, wire[i].Snippet)
		results = append(results, AnySearchResult{
			Title:   clipRunes(wire[i].Title, 300),
			URL:     strings.TrimSpace(wire[i].URL),
			Content: clipRunes(content, 1800),
		})
	}
	return results, nil
}

func (a *AnySearchClient) Extract(ctx context.Context, key, url string) (*AnySearchExtract, error) {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return nil, fmt.Errorf("只允许提取 HTTP(S) 网页")
	}
	var env anySearchEnvelope[AnySearchExtract]
	if err := a.post(ctx, "/v1/extract", key, map[string]string{"url": url}, &env); err != nil {
		return nil, err
	}
	data := env.Data
	data.Title = clipRunes(data.Title, 300)
	data.Content = clipRunes(data.Content, anySearchExtractRunes)
	return &data, nil
}

// Test 用一次最小搜索验证凭据与网络；不返回搜索内容，避免意外进入日志或界面。
func (a *AnySearchClient) Test(ctx context.Context, key string) error {
	_, err := a.Search(ctx, key, "OpenAI Codex", 1)
	return err
}

func (a *AnySearchClient) post(ctx context.Context, path, key string, payload any, out any) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return fmt.Errorf("AnySearch Key 尚未配置")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("构造 AnySearch 请求: %w", err)
	}
	if len(a.endpoints) == 0 {
		return fmt.Errorf("AnySearch 未配置可用端点")
	}

	a.mu.Lock()
	order := make([]int, 0, len(a.endpoints))
	for offset := 0; offset < len(a.endpoints); offset++ {
		index := (a.sticky + offset) % len(a.endpoints)
		if a.now().Before(a.downUntil[index]) {
			continue
		}
		order = append(order, index)
	}
	a.mu.Unlock()

	if len(order) == 0 {
		return fmt.Errorf("AnySearch 官方节点均在失败冷却期内，请稍后重试")
	}

	failures := make([]string, 0, len(order))
	for _, index := range order {
		endpoint := a.endpoints[index]
		err := a.postAt(ctx, endpoint, path, key, body, out)
		if err == nil {
			a.mu.Lock()
			a.sticky = index
			a.downUntil[index] = time.Time{}
			for i := range a.downUntil {
				a.downUntil[i] = time.Time{}
			}
			a.mu.Unlock()
			return nil
		}
		failures = append(failures, err.Error())

		var httpErr *anySearchHTTPError
		if errors.As(err, &httpErr) {
			// 4xx 通常与账号/Key/地区绑定有关，不应在当前实际操作中反复打满配额；
			// 但 401/403 可能是节点与 Key 地区不匹配，仍尝试下一个官方节点。
			if httpErr.Status == http.StatusPaymentRequired || httpErr.Status == http.StatusTooManyRequests {
				return fmt.Errorf("AnySearch 请求失败: %w", err)
			}
			if httpErr.Status == http.StatusUnauthorized || httpErr.Status == http.StatusForbidden {
				a.markDown(index, anySearchEndpointCooldown)
				continue
			}
			if httpErr.Status >= 500 {
				a.markDown(index, anySearchEndpointCooldown)
				continue
			}
			continue
		}
		// 连接、TLS 或响应读取失败：冷却该节点再试其他官方节点。
		a.markDown(index, anySearchEndpointCooldown)
	}
	if len(failures) == 1 {
		return fmt.Errorf("AnySearch 请求失败: %s", failures[0])
	}
	return fmt.Errorf("AnySearch 所有官方节点均不可用: %s", strings.Join(failures, "；"))
}

func (a *AnySearchClient) postAt(
	ctx context.Context,
	endpoint, path, key string,
	body []byte,
	out any,
) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("构造 AnySearch 请求: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, anySearchMaxBody))
	if err != nil {
		return fmt.Errorf("%s 读取响应: %w", endpoint, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var message struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &message)
		return &anySearchHTTPError{
			Endpoint: endpoint,
			Status:   resp.StatusCode,
			Message:  clipRunes(message.Message, 300),
		}
	}
	var envelope struct {
		Code      any    `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("%s 解析响应: %w", endpoint, err)
	}
	if !anySearchCodeOK(envelope.Code) {
		message := clipRunes(envelope.Message, 300)
		if message == "" {
			message = "AnySearch 返回失败状态"
		}
		if envelope.RequestID != "" {
			message += " (request_id=" + envelope.RequestID + ")"
		}
		return fmt.Errorf("%s: %s", endpoint, message)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s 解析响应: %w", endpoint, err)
	}
	return nil
}

func (a *AnySearchClient) markDown(index int, ttl time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if index >= 0 && index < len(a.downUntil) {
		a.downUntil[index] = a.now().Add(ttl)
	}
}

func anySearchCodeOK(code any) bool {
	if code == nil {
		return true
	}
	switch value := code.(type) {
	case float64:
		return value == 0
	case int:
		return value == 0
	case string:
		return strings.TrimSpace(value) == "0"
	default:
		return false
	}
}

func clipRunes(s string, limit int) string {
	s = strings.TrimSpace(s)
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:limit]))
}
