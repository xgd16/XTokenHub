import type { ChannelBalance, QuotaMeter } from '../api/channel'
import { compactNumber } from './format'

/** OpenCode Go 额度展示辅助（与后端 provider/opencode_go.go 口径一致）。 */

/** 某窗口剩余百分比：percent 是「已用」，按各自窗口额度计。 */
export function remainingPercent(meter?: QuotaMeter): number {
  if (!meter) return 0
  const used = Number.isFinite(meter.percent) ? meter.percent : 0
  return Math.max(0, Math.min(100, 100 - used))
}

export type QuotaTone = 'ok' | 'warn' | 'danger'

/** 剩余比例对应色调：>50% 绿、20%-50% 黄、<20% 红。 */
export function quotaTone(percent: number): QuotaTone {
  if (percent >= 50) return 'ok'
  if (percent >= 20) return 'warn'
  return 'danger'
}

const TONE_COLORS: Record<QuotaTone, string> = {
  ok: 'var(--jade, #3ecf8e)',
  warn: 'var(--amber, #f5a524)',
  danger: 'var(--coral, #f27059)',
}

export function quotaColor(percent: number): string {
  return TONE_COLORS[quotaTone(percent)]
}

/** 卡片行：月 96% · 周 95% · 5h 100%（均为剩余百分比）。 */
export function quotaWindowSummary(entry?: ChannelBalance): string {
  const u = entry?.usage
  if (!u) return '—'
  const fmt = (m?: QuotaMeter) => `${remainingPercent(m).toFixed(remainingPercent(m) < 10 ? 1 : 0)}%`
  return `月 ${fmt(u.monthly)} · 周 ${fmt(u.weekly)} · 5h ${fmt(u.rolling)}`
}

/** 主模型剩余可调用次数；无估算返回 "—"。 */
export function quotaCallsText(entry?: ChannelBalance): string {
  const est = entry?.estimate
  if (!est || !(est.remaining_calls > 0)) return '—'
  return `≈ ${compactNumber(est.remaining_calls)} 次`
}

/** 主模型剩余可消耗 token。 */
export function quotaTokensText(entry?: ChannelBalance): string {
  const est = entry?.estimate
  if (!est || !(est.remaining_tokens > 0)) return '—'
  return `${compactNumber(est.remaining_tokens)} tokens`
}

/** 当前限流窗口还能调用多少次（与本月总量区分）。 */
export function quotaWindowCallsText(entry?: ChannelBalance): string {
  const est = entry?.estimate
  if (!est) return '—'
  if (est.limited) return '已限流'
  if (!(est.window_calls > 0)) return '—'
  return `≈ ${compactNumber(est.window_calls)} 次`
}

/** 窗口名中文。 */
export function bindingWindowLabel(w?: string): string {
  switch (w) {
    case 'weekly':
      return '周窗口'
    case 'rolling':
      return '5 小时窗口'
    default:
      return '本月额度'
  }
}

/** 估算口径说明（卡片 tooltip / 抽屉脚注共用）。 */
export function quotaBasisText(entry?: ChannelBalance): string {
  const est = entry?.estimate
  if (!est) return '暂无本网关调用样本，只显示额度百分比'
  const parts = [
    `按本网关近 ${est.basis === '7d' ? '7 天' : est.basis}调用画像估算`,
    `单次约 ${compactNumber(est.avg_tokens_per_call)} tokens`,
    `样本 ${est.samples} 次`,
  ]
  if (est.remaining_days > 0) {
    parts.push(est.remaining_days >= 365 ? '按当前用量可用一年以上' : `约可用 ${est.remaining_days.toFixed(1)} 天`)
  }
  if (est.binding_window !== 'monthly') parts.push(`当前最先触发：${bindingWindowLabel(est.binding_window)}`)
  return parts.join(' · ')
}
