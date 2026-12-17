import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { RequestLog } from '../api/log'
import RequestSummary, { parseRequestSummary } from './RequestSummary'

const baseLog = {
  id: 1,
  created_at: '2026-12-17T08:00:00Z',
  protocol: 'chat_completions',
  forward_mode: 'native_passthrough',
  channel_id: 1,
  channel_name: 'main',
  key_id: 1,
  key_name: 'codex',
  model: 'gpt-5',
  stream: true,
  prompt_tokens: 1200,
  completion_tokens: 120,
  total_tokens: 1320,
  cached_tokens: 400,
  cache_write_tokens: 0,
  cache_hit_rate: 1 / 3,
  cost_usd: 0.01,
  duration_ms: 2500,
  upstream_status: 200,
  client_ip: '10.0.0.2',
  user_agent: 'codex_cli_rs/0.9',
  session_id: 'session-1234567890',
  error: '',
} as RequestLog

describe('RequestSummary', () => {
  it('基础信息在上，模型上下文在下，并展示本轮新调用工具数', () => {
    const raw = JSON.stringify({
      model: 'gpt-5',
      reasoning_effort: 'xhigh',
      stream: true,
      max_tokens: 8192,
      temperature: 0.2,
      top_p: 0.9,
      message_count: 8,
      system_prompt: true,
      payload_bytes: 24576,
      tool_calls_turn: 2,
      tool_calls_total: 5,
      tool_results_turn: 2,
      tool_definitions: 7,
      response_tool_calls: 3,
    })
    const { container } = render(<RequestSummary log={baseLog} summary={raw} />)

    const titles = Array.from(container.querySelectorAll('.req-section-head')).map((node) => node.textContent)
    expect(titles).toEqual(['请求基础信息', '模型上下文', '运行与用量'])
    expect(screen.getByText('超高')).toBeTruthy()
    expect(screen.getByText('SSE 流式')).toBeTruthy()
    expect(screen.getByText('来自本次模型响应')).toBeTruthy()
    expect(screen.getByText('8 条')).toBeTruthy()
    expect(screen.getByText('24 KB')).toBeTruthy()
    expect(screen.getByText('2 次')).toBeTruthy()
    expect(screen.getAllByText('3 次')).toHaveLength(2)
  })

  it('历史日志没有摘要时仍保留基础信息和运行信息', () => {
    render(<RequestSummary log={baseLog} />)
    expect(screen.getByText('gpt-5')).toBeTruthy()
    expect(screen.getByText('该请求未记录上下文摘要（历史日志或历史版本）。')).toBeTruthy()
    expect(screen.getByText('1320')).toBeTruthy()
  })

  it('加载摘要时只在上下文区域展示加载态', () => {
    render(<RequestSummary log={baseLog} loading />)
    expect(screen.getByText('正在读取模型上下文摘要…')).toBeTruthy()
    expect(screen.getByText('gpt-5')).toBeTruthy()
  })

  it('Anthropic thinking 预算与 disabled 状态可读渲染', () => {
    const enabled = parseRequestSummary(
      JSON.stringify({ reasoning_effort: 'enabled', reasoning_budget_tokens: 4096 }),
    )
    expect(enabled?.reasoning_effort).toBe('enabled')
    render(<RequestSummary log={baseLog} summary={JSON.stringify(enabled)} />)
    expect(screen.getByText('已开启 · 预算 4096')).toBeTruthy()
  })
})
