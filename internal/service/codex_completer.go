package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"

	"xtokenhub/internal/gateway"
	"xtokenhub/internal/model"
	"xtokenhub/internal/provider"
)

// GatewayCodexCompleter 把研究 Agent 的补全输入送回 XTokenHub 自己的网关执行器。
// 这样模型选择、渠道权重/优先级、故障转移、协议转换、计价和请求日志都与真实 Codex
// 请求一致；调用身份固定为内部 "Codex Research Agent"，不冒用 Web 选择的客户端 Key。
type GatewayCodexCompleter struct {
	exec *gateway.Executor
}

func NewGatewayCodexCompleter(exec *gateway.Executor) *GatewayCodexCompleter {
	return &GatewayCodexCompleter{exec: exec}
}

func (c *GatewayCodexCompleter) Complete(ctx context.Context, modelName, system, user string) (string, error) {
	if c == nil || c.exec == nil {
		return "", fmt.Errorf("网关补全器未配置")
	}
	prompt := strings.TrimSpace(system) + "\n\n" + strings.TrimSpace(user)
	protocols, err := c.exec.PreferredInboundProtocols(ctx, modelName)
	if err != nil {
		return "", fmt.Errorf("读取模型原生协议失败: %w", err)
	}
	if len(protocols) == 0 {
		// 未探测协议的旧渠道交给网关按既有转换规则处理。
		protocols = []model.Protocol{
			model.ProtocolResponses,
			model.ProtocolChatCompletions,
			model.ProtocolMessages,
		}
	}
	var failures []string
	for _, protocol := range protocols {
		text, callErr := c.completeOnce(ctx, protocol, modelName, prompt)
		if callErr == nil {
			return text, nil
		}
		failures = append(failures, fmt.Sprintf("%s: %v", protocol, callErr))
	}
	return "", fmt.Errorf("内部模型调用失败（%s）", strings.Join(failures, "；"))
}

func (c *GatewayCodexCompleter) completeOnce(
	ctx context.Context,
	protocol model.Protocol,
	modelName, prompt string,
) (string, error) {
	body, err := internalCompletionBody(protocol, modelName, prompt)
	if err != nil {
		return "", fmt.Errorf("构造内部补全请求: %w", err)
	}
	conv, params, err := provider.ParseRequest(protocol, body)
	if err != nil {
		return "", fmt.Errorf("解析内部补全请求: %w", err)
	}
	rec := httptest.NewRecorder()
	c.exec.Handle(ctx, rec, &gateway.Request{
		Protocol:  protocol,
		Conv:      &conv,
		Params:    params,
		Body:      body,
		ClientIP:  "127.0.0.1",
		UserAgent: "XTokenHub-Codex-Research/1.0",
		SessionID: "codex-research-agent",
		KeyName:   "Codex Research Agent",
	})
	if rec.Code < 200 || rec.Code >= 300 {
		return "", fmt.Errorf("HTTP %d: %s", rec.Code, clipServiceText(rec.Body.String(), 500))
	}
	result, err := provider.ParseUpstreamResponse(protocol, rec.Body.Bytes())
	if err != nil {
		return "", fmt.Errorf("解析模型响应: %w", err)
	}
	text := strings.TrimSpace(result.Text)
	if text == "" {
		return "", fmt.Errorf("模型返回空内容")
	}
	return text, nil
}

func internalCompletionBody(protocol model.Protocol, modelName, prompt string) ([]byte, error) {
	var payload map[string]any
	switch protocol {
	case model.ProtocolResponses:
		payload = map[string]any{"model": modelName, "input": prompt}
	case model.ProtocolChatCompletions:
		payload = map[string]any{
			"model": modelName,
			"messages": []map[string]string{
				{"role": "user", "content": prompt},
			},
			"stream": false,
		}
	case model.ProtocolMessages:
		payload = map[string]any{
			"model":      modelName,
			"max_tokens": 4096,
			"messages": []map[string]string{
				{"role": "user", "content": prompt},
			},
		}
	default:
		return nil, fmt.Errorf("不支持的内部补全协议: %s", protocol)
	}
	return json.Marshal(payload)
}

func clipServiceText(s string, limit int) string {
	r := []rune(strings.TrimSpace(s))
	if limit > 0 && len(r) > limit {
		return string(r[:limit])
	}
	return string(r)
}
