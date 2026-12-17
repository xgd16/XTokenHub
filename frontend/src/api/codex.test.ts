import { beforeEach, describe, expect, it, vi } from 'vitest'
import { codexApi } from './codex'
import { request } from './http'

vi.mock('./http', () => ({ request: vi.fn() }))

const mockRequest = vi.mocked(request)

describe('codexApi', () => {
  beforeEach(() => mockRequest.mockReset())

  it('默认配置只提交 key id 与模型，不把密钥放入管理设置接口', async () => {
    mockRequest.mockResolvedValue({} as never)
    await codexApi.updateDefault(7, 'acme-one')
    expect(mockRequest).toHaveBeenCalledWith({
      url: '/api/v1/codex/settings',
      method: 'PUT',
      data: { default_key_id: 7, default_model: 'acme-one' },
    })
  })

  it('AnySearch Key 使用只写接口', async () => {
    mockRequest.mockResolvedValue({} as never)
    await codexApi.updateAnySearch('as-secret')
    expect(mockRequest).toHaveBeenCalledWith({
      url: '/api/v1/codex/anysearch',
      method: 'PUT',
      data: { key: 'as-secret' },
    })
  })

  it('模型研究任务和公开研究任务走不同入口', async () => {
    mockRequest.mockResolvedValue({} as never)
    await codexApi.research('acme-one')
    expect(mockRequest).toHaveBeenLastCalledWith({
      url: '/api/v1/codex/profiles/research',
      method: 'POST',
      data: { provider: 'XTokenHub', model: 'acme-one' },
    })
  })

  it('审核请求保留完整建议和通过状态', async () => {
    mockRequest.mockResolvedValue({} as never)
    const proposal = {
      schema_version: 1,
      provider: 'XTokenHub',
      model: 'acme-one',
      display_name: 'Acme One',
      max_output_tokens: 32768,
      compatibility: { responses_api: true, streaming: true, tool_calls: true },
      manual_fields: ['recommended_reasoning_effort'],
    }
    await codexApi.review(9, proposal, true)
    expect(mockRequest).toHaveBeenCalledWith({
      url: '/api/v1/codex/profiles/9/review',
      method: 'POST',
      data: { proposal, approve: true },
    })
  })
})
