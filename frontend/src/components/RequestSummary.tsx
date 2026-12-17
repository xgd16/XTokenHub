import type { ReactNode } from 'react'
import { Spin, Tag, Tooltip } from 'antd'
import type { RequestLog } from '../api/log'
import { agentShort, compactCN, duration, modeShort, percent, protocolRoute, protocolRouteTitle, tokenSpeed } from '../utils/format'

export interface RequestSummaryData {
  model?: string
  reasoning_effort?: string
  reasoning_budget_tokens?: number
  stream?: boolean
  max_tokens?: number
  temperature?: number
  top_p?: number
  message_count?: number
  system_prompt?: boolean
  payload_bytes?: number
  tool_calls_turn?: number
  tool_calls_total?: number
  tool_results_turn?: number
  tool_definitions?: number
  response_tool_calls?: number
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/** 解析网关保存的轻量请求摘要；空值或非法 JSON 返回 null。 */
export function parseRequestSummary(raw?: string): RequestSummaryData | null {
  if (!raw?.trim()) return null
  try {
    const value: unknown = JSON.parse(raw)
    if (!isRecord(value)) return null
    const str = (key: string) => (typeof value[key] === 'string' ? (value[key] as string) : undefined)
    const num = (key: string) => (typeof value[key] === 'number' ? (value[key] as number) : undefined)
    const bool = (key: string) => (typeof value[key] === 'boolean' ? (value[key] as boolean) : undefined)
    return {
      model: str('model'),
      reasoning_effort: str('reasoning_effort'),
      reasoning_budget_tokens: num('reasoning_budget_tokens'),
      stream: bool('stream'),
      max_tokens: num('max_tokens'),
      temperature: num('temperature'),
      top_p: num('top_p'),
      message_count: num('message_count'),
      system_prompt: bool('system_prompt'),
      payload_bytes: num('payload_bytes'),
      tool_calls_turn: num('tool_calls_turn'),
      tool_calls_total: num('tool_calls_total'),
      tool_results_turn: num('tool_results_turn'),
      tool_definitions: num('tool_definitions'),
      response_tool_calls: num('response_tool_calls'),
    }
  } catch {
    return null
  }
}

function formatBytes(bytes?: number): string {
  if (bytes == null) return '—'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(bytes < 10 * 1024 ? 1 : 0)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}

function reasoningText(summary: RequestSummaryData | null): string {
  const effort = summary?.reasoning_effort?.trim()
  if (!effort) return '未指定'
  let label = effort
  switch (effort.toLowerCase()) {
    case 'none':
      label = '关闭'
      break
    case 'minimal':
      label = '极低'
      break
    case 'low':
      label = '低'
      break
    case 'medium':
      label = '中'
      break
    case 'high':
      label = '高'
      break
    case 'xhigh':
      label = '超高'
      break
    case 'max':
      label = '最高'
      break
    case 'enabled':
      label = '已开启'
      break
    case 'disabled':
      label = '已关闭'
      break
  }
  const budget = summary?.reasoning_budget_tokens
  return budget && budget > 0 ? `${label} · 预算 ${compactCN(budget)}` : label
}

function Section({ title, children, aside }: { title: string; children: ReactNode; aside?: ReactNode }) {
  return (
    <section className="req-section">
      <div className="req-section-head">
        <span>{title}</span>
        {aside}
      </div>
      {children}
    </section>
  )
}

function Metric({
  label,
  value,
  hint,
  tone,
  title,
}: {
  label: string
  value: ReactNode
  hint?: ReactNode
  tone?: 'accent' | 'cyan' | 'warn'
  title?: string
}) {
  const content = (
    <div className={`req-metric${tone ? ` is-${tone}` : ''}`}>
      <span className="req-metric-label">{label}</span>
      <span className="mono req-metric-value">{value}</span>
      {hint != null && <span className="req-metric-hint">{hint}</span>}
    </div>
  )
  return title ? <Tooltip title={title}>{content}</Tooltip> : content
}

/** 请求详情：上层展示请求基础信息，下层展示模型上下文摘要与运行用量。 */
export default function RequestSummary({
  log,
  summary: rawSummary,
  costText,
  costHint,
  loading,
  pending,
}: {
  log: RequestLog
  summary?: string
  costText?: string
  costHint?: string
  loading?: boolean
  pending?: boolean
}) {
  const summary = parseRequestSummary(rawSummary)
  const model = summary?.model || log.model || '—'
  const temperature =
    summary?.temperature != null || summary?.top_p != null
      ? `温度 ${summary?.temperature ?? '—'} · Top P ${summary?.top_p ?? '—'}`
      : '未指定'
  const responseCalls = pending ? '—' : `${summary?.response_tool_calls ?? 0} 次`
  const historyCalls = Math.max((summary?.tool_calls_total ?? 0) - (summary?.tool_calls_turn ?? 0), 0)
  const status = pending ? (
    <Tag color="processing" style={{ background: 'transparent' }}>运行中</Tag>
  ) : log.error ? (
    <Tooltip title={log.error}>
      <Tag color="error" style={{ background: 'transparent', maxWidth: 240, overflow: 'hidden', textOverflow: 'ellipsis' }}>
        {log.upstream_status || 'ERR'} · {log.error}
      </Tag>
    </Tooltip>
  ) : (
    <Tag color="success" style={{ background: 'transparent' }}>{log.upstream_status || '—'}</Tag>
  )

  return (
    <div className="req-summary">
      <div className="req-summary-head">
        <div className="req-summary-tags">
          <Tooltip title={protocolRouteTitle(log)}>
            <Tag color="cyan" style={{ background: 'transparent', marginInlineEnd: 0 }}>{protocolRoute(log)}</Tag>
          </Tooltip>
          {log.forward_mode && <span className="req-chip">{modeShort(log.forward_mode)}</span>}
          {status}
        </div>
        {log.session_id && (
          <Tooltip title={log.session_id}>
            <span className="mono req-session-id">会话 {log.session_id.slice(0, 12)}{log.session_id.length > 12 ? '…' : ''}</span>
          </Tooltip>
        )}
      </div>

      <Section title="请求基础信息">
        <div className="req-metric-grid">
          <Metric label="模型" value={model} tone="accent" />
          <Metric label="思考强度" value={reasoningText(summary)} tone="cyan" />
          <Metric label="流式输出" value={log.stream ? 'SSE 流式' : '非流式'} />
          <Metric
            label="本轮新调用工具"
            value={responseCalls}
            hint={pending ? '等待模型响应' : '来自本次模型响应'}
            tone={!pending && (summary?.response_tool_calls ?? 0) > 0 ? 'accent' : undefined}
          />
          <Metric label="最大输出" value={summary?.max_tokens ? `${compactCN(summary.max_tokens)} tokens` : '上游默认'} />
          <Metric label="采样参数" value={temperature} />
          <Metric label="渠道" value={log.channel_name || '—'} />
          <Metric label="调用方" value={log.key_name || '（匿名）'} />
        </div>
      </Section>

      <Section title="模型上下文">
        {loading ? (
          <div className="req-summary-state">
            <Spin size="small" />
            <span>正在读取模型上下文摘要…</span>
          </div>
        ) : !summary ? (
          <div className="req-summary-state">该请求未记录上下文摘要（历史日志或历史版本）。</div>
        ) : (
          <div className="req-metric-grid">
            <Metric label="上下文消息" value={`${summary.message_count ?? 0} 条`} />
            <Metric
              label="输入 Tokens"
              value={pending ? '—' : compactCN(log.prompt_tokens)}
              hint={pending ? '等待上游响应' : undefined}
            />
            <Metric label="上下文大小" value={formatBytes(summary.payload_bytes)} hint="原始请求体" />
            <Metric label="系统提示" value={summary.system_prompt ? '已包含' : '无'} />
            <Metric label="本轮工具调用" value={`${summary.tool_calls_turn ?? 0} 次`} hint="上下文中已发生" />
            <Metric label="工具结果" value={`${summary.tool_results_turn ?? 0} 个`} />
            <Metric label="可用工具" value={`${summary.tool_definitions ?? 0} 个`} />
            <Metric label="历史工具调用" value={`${historyCalls} 次`} />
          </div>
        )}
      </Section>

      <Section title="运行与用量">
        <div className="req-metric-grid">
          <Metric
            label="Tokens"
            value={pending ? '—' : compactCN(log.total_tokens)}
            hint={pending ? undefined : `入 ${compactCN(log.prompt_tokens)} · 出 ${compactCN(log.completion_tokens)}`}
          />
          <Metric
            label="缓存命中"
            value={pending ? '—' : log.cached_tokens > 0 ? `${compactCN(log.cached_tokens)} (${percent(log.cache_hit_rate ?? 0, 0)})` : '—'}
            hint={pending ? undefined : `写入 ${compactCN(log.cache_write_tokens)}`}
          />
          <Metric label="耗时" value={pending ? '进行中…' : duration(log.duration_ms)} />
          <Metric label="输出速度" value={pending ? '—' : tokenSpeed(log.completion_tokens, log.duration_ms)} />
          {costText && <Metric label="花费" value={costText} hint={costHint} />}
          <Metric label="客户端" value={agentShort(log.user_agent)} title={log.user_agent || '未提供 User-Agent'} />
          <Metric label="IP" value={log.client_ip || '—'} />
        </div>
      </Section>
    </div>
  )
}
