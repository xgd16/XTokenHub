import { request } from './http'

export type CodexProfileStatus = 'pending' | 'approved'

export interface CodexSource {
  title: string
  url: string
  accessed_at: string
  official?: boolean
}

export interface CodexCompatibility {
  responses_api: boolean
  streaming: boolean
  tool_calls: boolean
  confidence?: string
}

/** 可写 Codex 的字段采用固定白名单；其余字段只作审核信息。 */
export interface CodexProposal {
  schema_version: number
  provider: string
  model: string
  display_name: string
  context_window?: number | null
  max_output_tokens?: number | null
  recommended_reasoning_effort?: string
  recommended_reasoning_summary?: string
  recommended_verbosity?: string
  supported_reasoning_efforts?: string[]
  compatibility: CodexCompatibility
  confidence?: Record<string, string>
  conflicts?: string[]
  unknowns?: string[]
  manual_fields?: string[]
  sources?: CodexSource[]
}

export interface CodexProfile {
  id: number
  provider: string
  model: string
  status: CodexProfileStatus
  pending: CodexProposal
  reviewed?: CodexProposal
  summary: string
  conflict_count: number
  researched_at?: string
  reviewed_at?: string
}

export interface CodexSettings {
  instance_id: string
  default_key_id: number
  default_model: string
  available_models: string[]
  anysearch_configured: boolean
  anysearch_hint: string
  updated_at: string
}

export interface CodexResearchJob {
  id: string
  scope: 'xhub' | 'public'
  provider: string
  model: string
  docs_url: string
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled'
  progress: string
  tool_calls: number
  result?: CodexProposal
  error?: string
  created_at: string
  started_at?: string
  finished_at?: string
}

export const codexApi = {
  settings: () => request<CodexSettings>({ url: '/api/v1/codex/settings', method: 'GET' }),
  updateDefault: (default_key_id: number, default_model: string) =>
    request<CodexSettings>({
      url: '/api/v1/codex/settings',
      method: 'PUT',
      data: { default_key_id, default_model },
    }),
  updateAnySearch: (key: string) =>
    request<CodexSettings>({ url: '/api/v1/codex/anysearch', method: 'PUT', data: { key } }),
  testAnySearch: () =>
    request<{ ok: boolean }>({ url: '/api/v1/codex/anysearch/test', method: 'POST' }),
  profiles: () => request<CodexProfile[]>({ url: '/api/v1/codex/profiles', method: 'GET' }),
  jobs: () => request<CodexResearchJob[]>({ url: '/api/v1/codex/research', method: 'GET' }),
  research: (model: string) =>
    request<CodexResearchJob>({
      url: '/api/v1/codex/profiles/research',
      method: 'POST',
      data: { provider: 'XTokenHub', model },
    }),
  job: (id: string) =>
    request<CodexResearchJob>({ url: `/api/v1/codex/research/${encodeURIComponent(id)}`, method: 'GET' }),
  cancel: (id: string) =>
    request<CodexResearchJob>({
      url: `/api/v1/codex/research/${encodeURIComponent(id)}/cancel`,
      method: 'POST',
    }),
  review: (id: number, proposal: CodexProposal, approve: boolean) =>
    request<CodexProfile>({
      url: `/api/v1/codex/profiles/${id}/review`,
      method: 'POST',
      data: { proposal, approve },
    }),
}
