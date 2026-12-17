package gateway

import (
	"encoding/json"
	"strings"

	"xtokenhub/internal/model"
	"xtokenhub/internal/provider"
)

// summarizeRequest 从已解析的请求结构生成轻量摘要，不保存消息正文、系统提示
// 或工具参数。上下文数量统计以最后一条用户消息为「本轮」起点。
func summarizeRequest(req *Request) model.RequestSummary {
	if req == nil {
		return model.RequestSummary{}
	}
	reasoning := req.Params.ReasoningLabel
	if reasoning == "" {
		reasoning = req.Params.Reasoning
	}
	summary := model.RequestSummary{
		Model:                 req.Params.Model,
		ReasoningEffort:       reasoning,
		ReasoningBudgetTokens: req.Params.ReasoningBudgetTokens,
		Stream:                req.Params.Stream,
		MaxTokens:             req.Params.MaxTokens,
		Temperature:           req.Params.Temperature,
		TopP:                  req.Params.TopP,
		PayloadBytes:          len(req.Body),
		ToolDefinitions:       len(req.Params.Tools),
	}
	if req.Conv == nil {
		return summary
	}

	summary.SystemPrompt = strings.TrimSpace(req.Conv.System) != ""
	messages := req.Conv.Messages
	summary.MessageCount = len(messages)

	turnStart := 0
	hasUser := false
	for i := range messages {
		summary.ToolCallsTotal += len(messages[i].ToolCalls)
		if messages[i].Role == provider.RoleUser {
			turnStart = i
			hasUser = true
		}
	}
	if !hasUser {
		turnStart = 0
	}
	for i := turnStart; i < len(messages); i++ {
		summary.ToolCallsTurn += len(messages[i].ToolCalls)
		if messages[i].Role == provider.RoleTool {
			summary.ToolResultsTurn++
		}
	}
	return summary
}

func encodeRequestSummary(log *model.RequestLog, summary model.RequestSummary) {
	b, err := json.Marshal(summary)
	if err == nil {
		log.RequestSummary = string(b)
	}
}

// setResponseToolCalls 在收到模型响应后补写本次新发起的工具调用数。
func setResponseToolCalls(log *model.RequestLog, count int) {
	if log == nil || count < 0 {
		return
	}
	var summary model.RequestSummary
	if log.RequestSummary != "" {
		if err := json.Unmarshal([]byte(log.RequestSummary), &summary); err != nil {
			summary = model.RequestSummary{}
		}
	}
	if summary.ResponseToolCalls == count && log.RequestSummary != "" {
		return
	}
	summary.ResponseToolCalls = count
	encodeRequestSummary(log, summary)
}
