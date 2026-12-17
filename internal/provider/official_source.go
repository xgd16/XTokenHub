package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"

	"xtokenhub/internal/model"
)

const officialDocumentMaxBody = 4 << 20

// OfficialModelMetadata 是服务端从当前可调用渠道的官方模型目录读取的结构化事实。
// 它不包含渠道凭据，也不会把原始响应直接返回给浏览器。
type OfficialModelMetadata struct {
	Channel                    string
	Model                      string
	DisplayName                string
	ContextWindow              *int
	MaxOutputTokens            *int
	SupportedReasoningEfforts  []string
	RecommendedReasoningEffort string
	ResponsesAPI               *bool
	Streaming                  *bool
	ToolCalls                  *bool
	SourceURL                  string
}

// HasTechnicalFacts 判断官方目录是否真的给出了可用于模型配置的事实。
// 部分厂家只返回模型 ID，这种响应不能单独算“研究成功”。
func (m *OfficialModelMetadata) HasTechnicalFacts() bool {
	if m == nil {
		return false
	}
	return m.ContextWindow != nil ||
		m.MaxOutputTokens != nil ||
		len(m.SupportedReasoningEfforts) > 0 ||
		m.RecommendedReasoningEffort != "" ||
		m.ResponsesAPI != nil ||
		m.Streaming != nil ||
		m.ToolCalls != nil
}

// OfficialSourceClient 负责两类可信度最高的公开/官方资料：
//  1. 当前 XTokenHub 渠道对应厂家的官方 /models 目录；
//  2. 已知官方文档站的静态页面。
type OfficialSourceClient struct {
	client *http.Client
}

func NewOfficialSourceClient(timeout time.Duration) *OfficialSourceClient {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &OfficialSourceClient{client: &http.Client{Timeout: timeout}}
}

// ModelMetadata 从渠道对应的官方模型目录读取指定模型的结构化规格。
func (c *OfficialSourceClient) ModelMetadata(
	ctx context.Context,
	channel model.Channel,
	modelName string,
) (*OfficialModelMetadata, error) {
	candidates, err := officialMetadataCandidates(channel.BaseURL)
	if err != nil {
		return nil, err
	}
	modelName = strings.TrimSpace(modelName)
	var failures []string
	for _, endpoint := range candidates {
		metadata, fetchErr := c.fetchMetadataAt(ctx, endpoint, channel)
		if fetchErr == nil {
			for i := range metadata {
				if metadata[i].Model == modelName {
					result := metadata[i]
					result.Channel = channel.Name
					result.SourceURL = endpoint
					return &result, nil
				}
			}
			failures = append(failures, fmt.Sprintf("%s 未包含模型 %s", endpoint, modelName))
			continue
		}
		failures = append(failures, fetchErr.Error())
	}
	if len(failures) == 0 {
		return nil, fmt.Errorf("官方模型目录没有可用端点")
	}
	return nil, fmt.Errorf("读取 %s 官方模型目录失败: %s", channel.Name, strings.Join(failures, "；"))
}

func officialMetadataCandidates(baseURL string) ([]string, error) {
	if IsOpenCodeGo(baseURL) {
		origin, err := originOf(baseURL)
		if err != nil {
			return nil, err
		}
		return []string{origin + openCodeGoCatalogPath}, nil
	}
	return modelListCandidates(baseURL)
}

func (c *OfficialSourceClient) fetchMetadataAt(
	ctx context.Context,
	endpoint string,
	channel model.Channel,
) ([]OfficialModelMetadata, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("构造官方模型目录请求: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if !IsOpenCodeGo(channel.BaseURL) {
		for k, v := range APIHeaders(channel.Provider, openCodeUpstreamKey(channel.BaseURL, channel.APIKey)) {
			req.Header.Set(k, v)
		}
	}
	applyOpenCodeHeaders(channel.BaseURL, req.Header)

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, officialDocumentMaxBody))
	if err != nil {
		return nil, fmt.Errorf("读取 %s: %w", endpoint, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GET %s → HTTP %d: %s", endpoint, resp.StatusCode, clipRunes(ExtractErrorDetail(body), 240))
	}
	return parseOfficialMetadata(body)
}

type officialWireModel struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	ContextWindow   int64  `json:"context_window"`
	MaxOutputTokens int64  `json:"max_output_tokens"`
	Limit           *struct {
		Context int64 `json:"context"`
		Output  int64 `json:"output"`
	} `json:"limit"`
	Effort *struct {
		SupportedLevels []string `json:"supported_levels"`
		DefaultLevel    string   `json:"default_level"`
		DefaultEffort   string   `json:"default_effort"`
	} `json:"effort"`
	Capabilities *struct {
		Tools *struct {
			Supported *bool `json:"supported"`
		} `json:"tools"`
		Reasoning *struct {
			Supported *bool    `json:"supported"`
			Effort    []string `json:"effort"`
		} `json:"reasoning"`
	} `json:"capabilities"`
	API             map[string]json.RawMessage `json:"api"`
	APICapabilities map[string]json.RawMessage `json:"api_capabilities"`
	RecommendedAPI  string                     `json:"recommended_api"`
}

func parseOfficialMetadata(body []byte) ([]OfficialModelMetadata, error) {
	var envelope struct {
		Data []officialWireModel `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("解析官方模型目录: %w", err)
	}
	out := make([]OfficialModelMetadata, 0, len(envelope.Data))
	for _, raw := range envelope.Data {
		id := strings.TrimSpace(raw.ID)
		if id == "" {
			continue
		}
		meta := OfficialModelMetadata{
			Model:       id,
			DisplayName: strings.TrimSpace(raw.Name),
		}
		contextWindow := raw.ContextWindow
		if raw.Limit != nil && raw.Limit.Context > 0 {
			contextWindow = raw.Limit.Context
		}
		maxOutput := raw.MaxOutputTokens
		if raw.Limit != nil && raw.Limit.Output > 0 {
			maxOutput = raw.Limit.Output
		}
		meta.ContextWindow = positiveTokenLimit(contextWindow)
		meta.MaxOutputTokens = positiveTokenLimit(maxOutput)

		if raw.Effort != nil {
			meta.SupportedReasoningEfforts = cleanReasoningLevels(raw.Effort.SupportedLevels)
			meta.RecommendedReasoningEffort = strings.ToLower(strings.TrimSpace(
				firstNonEmpty(raw.Effort.DefaultLevel, raw.Effort.DefaultEffort),
			))
		}
		if raw.Capabilities != nil && raw.Capabilities.Reasoning != nil {
			if len(meta.SupportedReasoningEfforts) == 0 &&
				(raw.Capabilities.Reasoning.Supported == nil || *raw.Capabilities.Reasoning.Supported) {
				meta.SupportedReasoningEfforts = cleanReasoningLevels(raw.Capabilities.Reasoning.Effort)
			}
			if raw.Capabilities.Tools != nil && raw.Capabilities.Tools.Supported != nil {
				value := *raw.Capabilities.Tools.Supported
				meta.ToolCalls = &value
			}
		} else if raw.Capabilities != nil && raw.Capabilities.Tools != nil && raw.Capabilities.Tools.Supported != nil {
			value := *raw.Capabilities.Tools.Supported
			meta.ToolCalls = &value
		}

		responses := false
		for _, apis := range []map[string]json.RawMessage{raw.API, raw.APICapabilities} {
			for key := range apis {
				lower := strings.ToLower(strings.TrimSpace(key))
				if lower == "responses" || lower == "openai_responses" || lower == "responses_api" {
					responses = true
				}
			}
		}
		if strings.Contains(strings.ToLower(raw.RecommendedAPI), "responses") {
			responses = true
		}
		if responses {
			meta.ResponsesAPI = boolPointer(true)
		}
		out = append(out, meta)
	}
	return out, nil
}

func cleanReasoningLevels(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func positiveTokenLimit(value int64) *int {
	if value <= 0 || value > 16_000_000 {
		return nil
	}
	n := int(value)
	return &n
}

func boolPointer(value bool) *bool {
	return &value
}

// FetchDocument 直接读取受信任的官方文档 URL，并把 HTML 转成可读纯文本。
// 调用方只应把由渠道域名推导或用户明确填写的官方地址传进来，不能开放给任意网页。
func (c *OfficialSourceClient) FetchDocument(
	ctx context.Context,
	rawURL string,
) (*AnySearchExtract, error) {
	rawURL = strings.TrimSpace(rawURL)
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("官方文档地址必须是 HTTP(S) URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造官方文档请求: %w", err)
	}
	req.Header.Set("Accept", "text/markdown, text/html;q=0.9, text/plain;q=0.8, application/json;q=0.5")
	req.Header.Set("User-Agent", "XTokenHub-Codex-Research/1.0")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, officialDocumentMaxBody))
	if err != nil {
		return nil, fmt.Errorf("读取 %s: %w", rawURL, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GET %s → HTTP %d", rawURL, resp.StatusCode)
	}

	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	title := parsed.Host
	text := ""
	if strings.Contains(contentType, "html") || (!strings.Contains(contentType, "text/plain") &&
		!strings.Contains(contentType, "markdown") &&
		!strings.Contains(contentType, "json")) {
		title, text, err = extractHTMLDocument(body)
		if err != nil {
			return nil, fmt.Errorf("解析 %s: %w", rawURL, err)
		}
	} else {
		text = compactDocumentText(string(body))
	}
	text = clipRunes(text, anySearchExtractRunes)
	if utf8.RuneCountInString(text) < 80 {
		return nil, fmt.Errorf("%s 未返回足够可读正文", finalURL)
	}
	return &AnySearchExtract{
		Title:   clipRunes(title, 300),
		URL:     finalURL,
		Content: text,
	}, nil
}

func extractHTMLDocument(body []byte) (string, string, error) {
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return "", "", err
	}
	title := ""
	findFirstNode(doc, func(node *html.Node) bool {
		if node.Type == html.ElementNode && strings.EqualFold(node.Data, "title") {
			title = compactDocumentText(nodeText(node))
			return true
		}
		return false
	})

	main := findFirstElement(doc, "main")
	if main == nil {
		main = findFirstElement(doc, "article")
	}
	text := renderVisibleText(main)
	if utf8.RuneCountInString(text) < 200 {
		bodyNode := findFirstElement(doc, "body")
		if bodyNode == nil {
			bodyNode = doc
		}
		text = renderVisibleText(bodyNode)
	}
	return title, text, nil
}

func findFirstElement(root *html.Node, name string) *html.Node {
	var found *html.Node
	findFirstNode(root, func(node *html.Node) bool {
		if node.Type == html.ElementNode && strings.EqualFold(node.Data, name) {
			found = node
			return true
		}
		return false
	})
	return found
}

func findFirstNode(root *html.Node, match func(*html.Node) bool) bool {
	if root == nil {
		return false
	}
	if match(root) {
		return true
	}
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		if findFirstNode(child, match) {
			return true
		}
	}
	return false
}

func nodeText(root *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node == nil {
			return
		}
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
			b.WriteByte(' ')
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return b.String()
}

func renderVisibleText(root *html.Node) string {
	if root == nil {
		return ""
	}
	skip := map[string]bool{
		"script": true, "style": true, "noscript": true, "svg": true,
		"template": true, "nav": true, "footer": true, "aside": true,
	}
	block := map[string]bool{
		"address": true, "article": true, "blockquote": true, "br": true,
		"div": true, "dl": true, "dt": true, "dd": true, "figcaption": true,
		"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
		"hr": true, "li": true, "main": true, "ol": true, "p": true, "pre": true,
		"section": true, "table": true, "tr": true, "ul": true,
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node == nil {
			return
		}
		if node.Type == html.ElementNode {
			tag := strings.ToLower(node.Data)
			if skip[tag] {
				return
			}
			if block[tag] {
				b.WriteByte('\n')
			}
			if tag == "td" || tag == "th" {
				b.WriteString(" | ")
			}
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
			if block[tag] {
				b.WriteByte('\n')
			}
			return
		}
		if node.Type == html.TextNode {
			text := strings.TrimSpace(node.Data)
			if text != "" {
				b.WriteString(text)
				b.WriteByte(' ')
			}
		}
	}
	walk(root)
	return compactDocumentText(b.String())
}

func compactDocumentText(raw string) string {
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		out = append(out, strings.Join(fields, " "))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
