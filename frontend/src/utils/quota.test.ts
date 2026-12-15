import { describe, expect, it } from 'vitest'
import type { ChannelBalance, QuotaEstimate, QuotaMeter } from '../api/channel'
import {
  bindingWindowLabel,
  quotaBasisText,
  quotaCallsText,
  quotaColor,
  quotaTokensText,
  quotaTone,
  quotaWindowCallsText,
  quotaWindowSummary,
  remainingPercent,
} from './quota'

const meter = (percent: number, status = 'ok'): QuotaMeter => ({
  status,
  percent,
  resets_at: '2026-12-13T12:42:22Z',
})

const estimate = (over: Partial<QuotaEstimate> = {}): QuotaEstimate => ({
  model: 'deepseek-v4.1-flash',
  plan: 'go',
  remaining_usd: 96,
  remaining_percent: 96,
  binding_window: 'monthly',
  limited: false,
  remaining_calls: 12345,
  remaining_tokens: 180_000_000,
  remaining_prompt_tokens: 170_000_000,
  remaining_completion_tokens: 10_000_000,
  window_usd: 20,
  window_percent: 20,
  window_calls: 2571,
  window_tokens: 37_500_000,
  avg_tokens_per_call: 14580,
  avg_cost_per_call: 0.0078,
  requests_per_day: 44.6,
  remaining_days: 276.8,
  samples: 312,
  basis: '7d',
  confidence: 'high',
  ...over,
})

const entry = (over: Partial<ChannelBalance> = {}): ChannelBalance => ({
  channel_id: 7,
  channel_name: 'OpenCodeGo',
  provider: 'opencode_go',
  supported: true,
  ok: true,
  usage: {
    plan: 'go',
    rolling: meter(0),
    weekly: meter(5),
    monthly: meter(4),
    models: [],
    fetched_at: '2026-11-17T08:00:00Z',
  },
  estimate: estimate(),
  estimates: [estimate()],
  ...over,
})

describe('quota helpers', () => {
  it('remainingPercent 按窗口自身额度算剩余', () => {
    expect(remainingPercent(meter(4))).toBe(96)
    expect(remainingPercent(meter(120))).toBe(0)
    expect(remainingPercent(undefined)).toBe(0)
  })

  it('quotaTone 分档', () => {
    expect(quotaTone(80)).toBe('ok')
    expect(quotaTone(30)).toBe('warn')
    expect(quotaTone(5)).toBe('danger')
    expect(quotaColor(80)).not.toBe(quotaColor(5))
  })

  it('quotaWindowSummary 展示三窗口剩余', () => {
    expect(quotaWindowSummary(entry())).toBe('月 96% · 周 95% · 5h 100%')
    expect(quotaWindowSummary(undefined)).toBe('—')
  })

  it('calls / tokens / window 文案', () => {
    expect(quotaCallsText(entry())).toBe('≈ 12.3K 次')
    expect(quotaTokensText(entry())).toBe('180.00M tokens')
    expect(quotaWindowCallsText(entry())).toBe('≈ 2.6K 次')
    expect(quotaWindowCallsText(entry({ estimate: estimate({ limited: true }) }))).toBe('已限流')
    expect(quotaCallsText(entry({ estimate: undefined }))).toBe('—')
  })

  it('bindingWindowLabel / quotaBasisText', () => {
    expect(bindingWindowLabel('weekly')).toBe('周窗口')
    expect(bindingWindowLabel('rolling')).toBe('5 小时窗口')
    expect(bindingWindowLabel('monthly')).toBe('本月额度')
    const text = quotaBasisText(entry())
    expect(text).toContain('近 7 天')
    expect(text).toContain('样本 312 次')
    expect(quotaBasisText(entry({ estimate: undefined }))).toContain('只显示额度百分比')
  })
})
