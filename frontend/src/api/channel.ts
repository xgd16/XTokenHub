import { request, type PageData } from './http'

export type Protocol = 'chat_completions' | 'responses' | 'messages'
export type ProviderType = 'openai_compatible' | 'anthropic'
export type ForwardMode = 'native_passthrough' | 'converted'

export const PROTOCOLS: { value: Protocol; label: string; path: string }[] = [
  { value: 'chat_completions', label: 'Chat Completions', path: '/v1/chat/completions' },
  { value: 'responses', label: 'Responses', path: '/v1/responses' },
  { value: 'messages', label: 'Messages', path: '/v1/messages' },
]

export const PROVIDERS: { value: ProviderType; label: string }[] = [
  { value: 'openai_compatible', label: 'OpenAI 兼容（Bearer）' },
  { value: 'anthropic', label: 'Anthropic 兼容（x-api-key）' },
]

/** 新建渠道默认值：按 BaseURL 自动推断接口风格。 */
export const PROVIDER_AUTO = 'auto'

export const protocolLabel = (p: string) => PROTOCOLS.find((x) => x.value === p)?.label ?? p

/** OpenCode Go 订阅档位。 */
export type QuotaPlan = 'go' | 'go-plus' | 'go-teams'

export const QUOTA_PLANS: { value: QuotaPlan; label: string }[] = [
  { value: 'go', label: 'Go（$10/月）' },
  { value: 'go-plus', label: 'Go Plus（$40/月）' },
  { value: 'go-teams', label: 'Go Teams（$20/人/月）' },
]

/** BaseURL 是否指向 OpenCode Go（与后端 provider.IsOpenCodeGo 同口径）。 */
export function isOpenCodeGoURL(baseURL: string): boolean {
  try {
    const u = new URL(baseURL)
    if (!/(^|\.)opencode\.ai$/i.test(u.hostname)) return false
    const segs = u.pathname.split('/').filter(Boolean)
    return segs.length >= 2 && (segs[0] === 'inference' || segs[0] === 'zen') && segs[1] === 'go'
  } catch {
    return false
  }
}

export interface Channel {
  id: number
  name: string
  provider: ProviderType
  base_url: string
  api_key: string
  models: string
  native_protocols: string
  priority: number
  weight: number
  status: 0 | 1
  remark: string
  /** OpenCode Go 档位；非 Go 渠道为空。 */
  quota_plan?: QuotaPlan | ''
  last_probe_at: string | null
  probe_result: string
  created_at: string
  updated_at: string
}

export interface ChannelInput {
  name: string
  /** 省略时后端按 base_url 自动推断接口风格。 */
  provider?: ProviderType
  base_url: string
  api_key: string
  models?: string[]
  native_protocols?: Protocol[]
  priority?: number
  weight?: number
  status?: 0 | 1
  remark?: string
  /** OpenCode Go 档位（仅 Go 渠道生效）。 */
  quota_plan?: QuotaPlan
}

export interface ProbeItem {
  protocol: Protocol
  ok: boolean
  status: number
  detail: string
}

export interface ProbeReport {
  probe_model: string
  native_protocols: Protocol[]
  items: ProbeItem[]
  probed_at: string
}

export interface LookupModelsInput {
  /** 省略时后端按 base_url 自动推断接口风格。 */
  provider?: ProviderType
  base_url: string
  api_key: string
}

/** 上游账户余额（DeepSeek 走官方 API；MiMo 走网页控制台 Cookie 重放）。 */
export interface BalanceInfo {
  provider: 'deepseek' | 'mimo'
  is_available: boolean
  currency: string
  total: number
  granted: number
  topped_up: number
  fetched_at: string
}

/** OpenCode Go 单个用量窗口（percent 相对该窗口自身额度）。 */
export interface QuotaMeter {
  status: 'ok' | 'rate-limited' | string
  percent: number
  resets_at: string
}

/** Go 目录模型（价格单位 USD / 百万 token）。 */
export interface QuotaModel {
  id: string
  name: string
  context: number
  max_output: number
  input_per_million: number
  output_per_million: number
  cache_read_per_million: number
  monthly_usd?: Record<string, number>
}

/** 渠道额度快照。 */
export interface QuotaInfo {
  plan: QuotaPlan
  rolling: QuotaMeter
  weekly: QuotaMeter
  monthly: QuotaMeter
  models: QuotaModel[]
  fetched_at: string
  catalog_at?: string
  catalog_error?: string
}

/** 额度换算结果：Remaining* 是本月总量，Window* 是当前限流窗口可用量。 */
export interface QuotaEstimate {
  model: string
  plan: QuotaPlan
  remaining_usd: number
  remaining_percent: number
  binding_window: 'monthly' | 'weekly' | 'rolling'
  limited: boolean
  remaining_calls: number
  remaining_tokens: number
  remaining_prompt_tokens: number
  remaining_completion_tokens: number
  window_usd: number
  window_percent: number
  window_calls: number
  window_tokens: number
  avg_tokens_per_call: number
  avg_cost_per_call: number
  requests_per_day: number
  remaining_days: number
  samples: number
  basis: string
  confidence: 'low' | 'medium' | 'high'
  note?: string
}

/** 单渠道余额/额度查询结果；supported=false 表示该 BaseURL 无对应接口。 */
export interface ChannelBalance {
  channel_id: number
  channel_name: string
  provider: string
  supported: boolean
  ok: boolean
  balance?: BalanceInfo
  /** OpenCode Go 三窗口用量。 */
  usage?: QuotaInfo
  /** 主模型（近 7 天用量最大）的额度换算。 */
  estimate?: QuotaEstimate
  /** 每个已配置/有调用模型的换算结果。 */
  estimates?: QuotaEstimate[]
  error?: string
  fetched_at?: string
}

export const channelApi = {  list: (params?: { page?: number; per_page?: number }) =>
    request<PageData<Channel>>({ url: '/api/v1/channels', method: 'GET', params }),
  get: (id: number) => request<Channel>({ url: `/api/v1/channels/${id}`, method: 'GET' }),
  create: (input: ChannelInput) =>
    request<Channel>({ url: '/api/v1/channels', method: 'POST', data: input }),
  update: (id: number, input: ChannelInput) =>
    request<Channel>({ url: `/api/v1/channels/${id}`, method: 'PUT', data: input }),
  remove: (id: number) => request<null>({ url: `/api/v1/channels/${id}`, method: 'DELETE' }),
  probe: (id: number, probeModel?: string) =>
    request<ProbeReport>({ url: `/api/v1/channels/${id}/probe`, method: 'POST', data: { model: probeModel } }),
  /** 用给定凭据拉取上游模型列表（渠道可尚未创建）。 */
  lookupModels: (input: LookupModelsInput) =>
    request<{ models: string[] }>({ url: '/api/v1/channels/lookup-models', method: 'POST', data: input }),
  /** 批量查询渠道上游账户余额 / OpenCode Go 额度（TTL 缓存）。 */
  balances: () =>
    request<{ items: ChannelBalance[] }>({ url: '/api/v1/channels/balances', method: 'GET' }),
  /** OpenCode Go 富模型目录（价格 / 上下文 / 各档月额度），供渠道编辑时选模型。 */
  quotaCatalog: (baseURL: string) =>
    request<{ models: QuotaModel[] }>({
      url: '/api/v1/channels/quota/catalog',
      method: 'GET',
      params: { base_url: baseURL },
    }),
}

export function parseCSV(csv: string): string[] {
  return csv ? csv.split(',').map((s) => s.trim()).filter(Boolean) : []
}

export function nativeProtocolsOf(ch: Channel): Protocol[] {
  return parseCSV(ch.native_protocols) as Protocol[]
}
