import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Alert,
  App,
  Button,
  Drawer,
  Input,
  InputNumber,
  Select,
  Space,
  Table,
  Tag,
  Tooltip,
  Typography,
} from 'antd'
import type { TableColumnsType } from 'antd'
import {
  ApiOutlined,
  CheckCircleOutlined,
  CloseCircleOutlined,
  ExperimentOutlined,
  ReloadOutlined,
  RobotOutlined,
  SafetyCertificateOutlined,
} from '@ant-design/icons'
import { codexApi, type CodexProfile, type CodexProposal, type CodexResearchJob, type CodexSettings } from '../api/codex'
import { keyApi, maskKey, type APIKey } from '../api/key'
import { PageHero } from '../components/PageHero'
import { Reveal } from '../utils/motion'
import './../styles/codex.css'

const { Text, Paragraph } = Typography

const EFFORTS = ['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max']
const SUMMARIES = ['auto', 'concise', 'detailed', 'none']
const VERBOSITIES = ['low', 'medium', 'high']

interface ModelRow {
  model: string
  profile?: CodexProfile
}

function formatTime(value?: string) {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString('zh-CN', { hour12: false })
}

function statusTag(profile?: CodexProfile, active = false) {
  if (active) return <Tag color="processing">研究中</Tag>
  if (!profile) return <Tag>未研究</Tag>
  if (profile.status === 'approved') {
    return (
      <Tag color="success" icon={<CheckCircleOutlined />}>
        已审核
      </Tag>
    )
  }
  return (
    <Tag color="warning" icon={<ExperimentOutlined />}>
      待审核
    </Tag>
  )
}

function variantLabel(profile?: CodexProfile) {
  if (profile?.status === 'approved') return '优化配置'
  return '基础配置'
}

/** Web 策展台：保存 Codex 默认 Key/模型，配置 AnySearch，再让已保存模型研究并审核。 */
export default function Codex() {
  const { message } = App.useApp()
  const [settings, setSettings] = useState<CodexSettings | null>(null)
  const [profiles, setProfiles] = useState<CodexProfile[]>([])
  const [keys, setKeys] = useState<APIKey[]>([])
  const [draftKeyID, setDraftKeyID] = useState<number>()
  const [draftModel, setDraftModel] = useState('')
  const [anySearchInput, setAnySearchInput] = useState('')
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [job, setJob] = useState<CodexResearchJob | null>(null)
  const [reviewing, setReviewing] = useState<CodexProfile | null>(null)
  const [reviewDraft, setReviewDraft] = useState<CodexProposal | null>(null)
  const [savingReview, setSavingReview] = useState(false)
  const pollToken = useRef(0)
  const pollingJobID = useRef('')

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [nextSettings, nextProfiles, recentJobs, keyPage] = await Promise.all([
        codexApi.settings(),
        codexApi.profiles(),
        codexApi.jobs(),
        keyApi.list({ page: 1, per_page: 200 }),
      ])
      setSettings(nextSettings)
      setProfiles(nextProfiles)
      const running = recentJobs.find((item) => item.status === 'queued' || item.status === 'running')
      if (running) setJob(running)
      setKeys((keyPage.items ?? []).filter((item) => item.status === 1))
      setDraftKeyID(nextSettings.default_key_id || undefined)
      setDraftModel(nextSettings.default_model)
    } catch (error) {
      message.error((error as Error).message)
    } finally {
      setLoading(false)
    }
  }, [message])

  useEffect(() => {
    void load()
    return () => {
      pollToken.current += 1
    }
  }, [load])

  const pollJob = useCallback(
    async (started: CodexResearchJob) => {
      const token = ++pollToken.current
      setJob(started)
      let current = started
      while (
        token === pollToken.current &&
        (current.status === 'queued' || current.status === 'running')
      ) {
        await new Promise((resolve) => window.setTimeout(resolve, 1500))
        if (token !== pollToken.current) return
        current = await codexApi.job(current.id)
        setJob(current)
      }
      if (token !== pollToken.current) return
      if (current.status === 'succeeded') {
        message.success('研究完成，请在档案中审核后应用')
      } else if (current.status === 'failed') {
        message.error(current.error || '研究失败')
      }
      await load()
    },
    [load, message],
  )

  useEffect(() => {
    if (!job || (job.status !== 'queued' && job.status !== 'running')) return
    if (pollingJobID.current === job.id) return
    pollingJobID.current = job.id
    void pollJob(job).finally(() => {
      if (pollingJobID.current === job.id) pollingJobID.current = ''
    })
  }, [job, pollJob])

  const startResearch = async (model: string) => {
    try {
      const started = await codexApi.research(model)
      setJob(started)
    } catch (error) {
      message.error((error as Error).message)
    }
  }

  const cancelResearch = async () => {
    if (!job) return
    try {
      const cancelled = await codexApi.cancel(job.id)
      pollToken.current += 1
      setJob(cancelled)
      await load()
    } catch (error) {
      message.error((error as Error).message)
    }
  }

  const saveDefault = async () => {
    if (!draftKeyID || !draftModel) {
      message.warning('请选择已启用的 Key 和可调用模型')
      return
    }
    setSaving(true)
    try {
      const next = await codexApi.updateDefault(draftKeyID, draftModel)
      setSettings(next)
      message.success('已保存；后续研究 Agent 将使用这个模型')
    } catch (error) {
      message.error((error as Error).message)
    } finally {
      setSaving(false)
    }
  }

  const saveAnySearch = async () => {
    if (!anySearchInput.trim()) {
      message.warning('请输入新的 AnySearch Key')
      return
    }
    setSaving(true)
    try {
      const next = await codexApi.updateAnySearch(anySearchInput.trim())
      setSettings(next)
      setAnySearchInput('')
      message.success('AnySearch Key 已保存，服务端不会再次回显原文')
    } catch (error) {
      message.error((error as Error).message)
    } finally {
      setSaving(false)
    }
  }

  const testAnySearch = async () => {
    setTesting(true)
    try {
      await codexApi.testAnySearch()
      message.success('AnySearch 连接正常')
    } catch (error) {
      message.error((error as Error).message)
    } finally {
      setTesting(false)
    }
  }

  const openReview = (profile: CodexProfile) => {
    setReviewing(profile)
    setReviewDraft(structuredClone(profile.reviewed ?? profile.pending))
  }

  const saveReview = async (approve: boolean) => {
    if (!reviewing || !reviewDraft) return
    setSavingReview(true)
    try {
      const pending = reviewing.pending
      const manual = new Set(reviewDraft.manual_fields ?? [])
      const compare = [
        'context_window',
        'max_output_tokens',
        'recommended_reasoning_effort',
        'recommended_reasoning_summary',
        'recommended_verbosity',
      ] as const
      for (const field of compare) {
        if (reviewDraft[field] !== pending[field]) manual.add(field)
      }
      const proposal = { ...reviewDraft, manual_fields: [...manual] }
      await codexApi.review(reviewing.id, proposal, approve)
      message.success(approve ? '已审核，将通过菜单栏下发优化配置' : '草稿已保存')
      setReviewing(null)
      setReviewDraft(null)
      await load()
    } catch (error) {
      message.error((error as Error).message)
    } finally {
      setSavingReview(false)
    }
  }

  const rows = useMemo<ModelRow[]>(() => {
    const models = [...(settings?.available_models ?? [])]
    const byModel = new Map(profiles.filter((p) => p.provider === 'XTokenHub').map((p) => [p.model, p]))
    for (const profile of byModel.values()) {
      if (!models.includes(profile.model)) models.push(profile.model)
    }
    return models.sort().map((model) => ({ model, profile: byModel.get(model) }))
  }, [settings?.available_models, profiles])

  const activeModel = job && (job.status === 'queued' || job.status === 'running') ? job.model : ''
  const canResearch =
    !!settings?.default_model &&
    settings.anysearch_configured &&
    !activeModel

  const columns: TableColumnsType<ModelRow> = [
    {
      title: '模型',
      dataIndex: 'model',
      render: (value, row) => (
        <Space orientation="vertical" size={2}>
          <Text strong className="mono">
            {row.profile?.reviewed?.display_name || row.profile?.pending.display_name || value}
          </Text>
          <Text type="secondary" className="mono codex-model-id">
            {value}
          </Text>
        </Space>
      ),
    },
    {
      title: '研究状态',
      width: 130,
      render: (_, row) => statusTag(row.profile, activeModel === row.model),
    },
    {
      title: '可应用版本',
      width: 130,
      render: (_, row) => (
        <span className="codex-plan-version">{variantLabel(row.profile)}</span>
      ),
    },
    {
      title: '上下文',
      width: 140,
      render: (_, row) => {
        const proposal = row.profile?.reviewed ?? row.profile?.pending
        return proposal?.context_window
          ? proposal.context_window.toLocaleString()
          : <span className="codex-muted">未确认</span>
      },
    },
    {
      title: '最大输出',
      width: 140,
      render: (_, row) => {
        const proposal = row.profile?.reviewed ?? row.profile?.pending
        return proposal?.max_output_tokens
          ? proposal.max_output_tokens.toLocaleString()
          : <span className="codex-muted">未确认</span>
      },
    },
    {
      title: '最近研究',
      width: 170,
      render: (_, row) => (
        <span className="codex-muted">{formatTime(row.profile?.researched_at)}</span>
      ),
    },
    {
      title: '操作',
      width: 190,
      render: (_, row) => (
        <Space>
          {row.profile && (
            <Button size="small" onClick={() => openReview(row.profile!)}>
              查看 / 审核
            </Button>
          )}
          <Tooltip title={!canResearch ? '先保存默认模型、配置 AnySearch，并等待当前任务结束' : '优先读取官方模型目录与官网文档，再用 AnySearch 补充检索'}>
            <span>
              <Button
                size="small"
                type={row.profile ? 'default' : 'primary'}
                icon={<RobotOutlined />}
                disabled={!canResearch}
                onClick={() => void startResearch(row.model)}
              >
                {row.profile ? '重新研究' : '研究'}
              </Button>
            </span>
          </Tooltip>
        </Space>
      ),
    },
  ]

  const jobActive = !!activeModel

  return (
    <Reveal className="obs-page codex-page">
      <PageHero
        eyebrow="codex · 模型配置"
        title="Codex 模型"
        desc="研究优先读取当前渠道的官方模型目录与官网文档，AnySearch 作为补充检索；失败不会覆盖成空档案。审核通过且可调用的模型会随菜单栏同步进本地 Codex 模型目录。"
        readouts={[
          { label: '可调用模型', value: settings?.available_models.length ?? 0, tone: 'accent' },
          { label: '已审核档案', value: profiles.filter((p) => p.status === 'approved').length },
          { label: 'Agent 模型', value: settings?.default_model || '未保存' },
        ]}
        actions={
          <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void load()}>
            刷新
          </Button>
        }
      />

      <div className="codex-grid">
        <section className="obs-panel codex-defaults">
          <div className="codex-section-title">
            <ApiOutlined />
            <div>
              <strong>默认连接</strong>
              <span>菜单栏“应用 Web 默认配置”会领取这里选中的 Key 和模型。</span>
            </div>
          </div>
          <div className="codex-form-row">
            <label>
              默认 API Key
              <Select
                value={draftKeyID}
                placeholder="选择一个已启用密钥"
                onChange={setDraftKeyID}
                options={keys.map((key) => ({
                  value: key.id,
                  label: `${key.name} · ${maskKey(key.key)}`,
                }))}
              />
            </label>
            <label>
              默认模型
              <Select
                showSearch
                value={draftModel || undefined}
                placeholder="从可调用清单选择"
                onChange={setDraftModel}
                options={(settings?.available_models ?? []).map((model) => ({ value: model, label: model }))}
                optionFilterProp="label"
              />
            </label>
          </div>
          <div className="codex-form-foot">
            <Text type="secondary">
              保存后的模型同时是 Codex 默认模型和研究 Agent 的推理模型；未保存的下拉选项不会触发研究切换。
            </Text>
            <Button type="primary" loading={saving} onClick={() => void saveDefault()}>
              保存默认配置
            </Button>
          </div>
        </section>

        <section className="obs-panel codex-anysearch">
          <div className="codex-section-title">
            <SafetyCertificateOutlined />
            <div>
              <strong>AnySearch</strong>
              <span>AnySearch 用于补充搜索和正文提取；官方模型目录与官网文档会先自动读取。</span>
            </div>
            <Tag color={settings?.anysearch_configured ? 'success' : 'default'}>
              {settings?.anysearch_configured ? `已配置 ${settings.anysearch_hint}` : '未配置'}
            </Tag>
          </div>
          <div className="codex-secret-row">
            <Input.Password
              value={anySearchInput}
              onChange={(event) => setAnySearchInput(event.target.value)}
              placeholder={settings?.anysearch_configured ? '输入新 Key 以替换现有凭据' : '输入 AnySearch API Key'}
              autoComplete="new-password"
            />
            <Button loading={saving} onClick={() => void saveAnySearch()}>保存 Key</Button>
            <Button
              icon={<ExperimentOutlined />}
              loading={testing}
              disabled={!settings?.anysearch_configured}
              onClick={() => void testAnySearch()}
            >
              测试连接
            </Button>
          </div>
          <Text type="secondary">
            Key 只写入服务端；页面与浏览器只拿得到末四位，Codex 计划中不会携带该凭据。
          </Text>
        </section>
      </div>

      {job && (
        <Alert
          className="codex-job"
          type={job.status === 'failed' ? 'error' : job.status === 'succeeded' ? 'success' : 'info'}
          showIcon
          icon={jobActive ? <RobotOutlined spin /> : undefined}
          message={`${job.provider} · ${job.model}`}
          description={
            <div className="codex-job-line">
              <span>
                {job.status === 'failed' ? (job.error || job.progress) : job.progress}
                {jobActive && ` · 已调用工具 ${job.tool_calls}/8`}
              </span>
              {jobActive && (
                <Button size="small" danger icon={<CloseCircleOutlined />} onClick={() => void cancelResearch()}>
                  取消
                </Button>
              )}
            </div>
          }
        />
      )}

      <div className="obs-panel codex-models">
        <div className="codex-table-head">
          <div>
            <strong>模型档案</strong>
            <span>“优化配置”只会来自已审核档案；没有档案时菜单栏仍可应用模型和 provider 的基础配置。</span>
          </div>
          {!settings?.anysearch_configured && <Tag color="warning">先配置 AnySearch 才能研究</Tag>}
        </div>
        <Table<ModelRow>
          rowKey="model"
          loading={loading}
          dataSource={rows}
          columns={columns}
          pagination={rows.length > 20 ? { pageSize: 20 } : false}
          scroll={{ x: 1040 }}
        />
      </div>

      <Drawer
        title={`审核模型配置 · ${reviewing?.model ?? ''}`}
        width={680}
        open={!!reviewing && !!reviewDraft}
        onClose={() => {
          setReviewing(null)
          setReviewDraft(null)
        }}
        extra={
          <Space>
            <Button loading={savingReview} onClick={() => void saveReview(false)}>保存草稿</Button>
            <Button type="primary" loading={savingReview} onClick={() => void saveReview(true)}>
              审核通过
            </Button>
          </Space>
        }
      >
        {reviewDraft && reviewing && (
          <div className="codex-review">
            <Alert
              type={reviewing.conflict_count > 0 ? 'warning' : 'info'}
              showIcon
              message={reviewing.conflict_count > 0 ? `发现 ${reviewing.conflict_count} 项来源冲突` : '审核说明'}
              description="以下值只有经你确认后才会成为菜单栏的“优化配置”。留空表示不覆盖 Codex 当前对应值；推理强度、摘要和详略采用固定枚举。最大输出 Token 仅作模型档案记录，Codex 当前没有可写入的官方配置项。"
            />
            <div className="codex-review-summary">
              <Text type="secondary">研究摘要</Text>
              <Paragraph>{reviewing.summary || '—'}</Paragraph>
            </div>
            <div className="codex-review-form">
              <label>
                上下文窗口
                <InputNumber
                  min={1024}
                  max={16_000_000}
                  step={1024}
                  value={reviewDraft.context_window ?? null}
                  placeholder="未确认"
                  onChange={(value) =>
                    setReviewDraft({ ...reviewDraft, context_window: typeof value === 'number' ? value : null })
                  }
                />
              </label>
              <label>
                最大输出 Token（仅记录）
                <InputNumber
                  min={1}
                  max={16_000_000}
                  step={1024}
                  value={reviewDraft.max_output_tokens ?? null}
                  placeholder="未确认"
                  onChange={(value) =>
                    setReviewDraft({ ...reviewDraft, max_output_tokens: typeof value === 'number' ? value : null })
                  }
                />
              </label>
              <label>
                推荐推理强度
                <Select
                  allowClear
                  value={reviewDraft.recommended_reasoning_effort || undefined}
                  placeholder="不写入"
                  options={EFFORTS.map((value) => ({ value, label: value }))}
                  onChange={(value) => setReviewDraft({ ...reviewDraft, recommended_reasoning_effort: value || '' })}
                />
              </label>
              <label>
                推理摘要
                <Select
                  allowClear
                  value={reviewDraft.recommended_reasoning_summary || undefined}
                  placeholder="不写入"
                  options={SUMMARIES.map((value) => ({ value, label: value }))}
                  onChange={(value) => setReviewDraft({ ...reviewDraft, recommended_reasoning_summary: value || '' })}
                />
              </label>
              <label>
                输出详略
                <Select
                  allowClear
                  value={reviewDraft.recommended_verbosity || undefined}
                  placeholder="不写入"
                  options={VERBOSITIES.map((value) => ({ value, label: value }))}
                  onChange={(value) => setReviewDraft({ ...reviewDraft, recommended_verbosity: value || '' })}
                />
              </label>
            </div>

            <div className="codex-facts">
              <h4>兼容性提示</h4>
              <Space wrap>
                <Tag color={reviewDraft.compatibility.responses_api ? 'success' : 'default'}>
                  Responses {reviewDraft.compatibility.responses_api ? '支持' : '未确认'}
                </Tag>
                <Tag>流式 {reviewDraft.compatibility.streaming ? '支持' : '未确认'}</Tag>
                <Tag>工具调用 {reviewDraft.compatibility.tool_calls ? '支持' : '未确认'}</Tag>
              </Space>
            </div>

            {(reviewDraft.conflicts?.length ?? 0) > 0 && (
              <div className="codex-facts codex-conflicts">
                <h4>来源冲突</h4>
                {reviewDraft.conflicts!.map((item, index) => <p key={index}>{item}</p>)}
              </div>
            )}
            {(reviewDraft.unknowns?.length ?? 0) > 0 && (
              <div className="codex-facts">
                <h4>未能确认</h4>
                {reviewDraft.unknowns!.map((item, index) => <p key={index}>{item}</p>)}
              </div>
            )}
            <div className="codex-facts">
              <h4>实际访问来源</h4>
              {reviewDraft.sources?.length ? (
                <ul className="codex-sources">
                  {reviewDraft.sources.map((source) => (
                    <li key={source.url}>
                      <span className="codex-source-main">
                        {source.official && <Tag color="success">官网</Tag>}
                        <a href={source.url} target="_blank" rel="noreferrer">{source.title || source.url}</a>
                      </span>
                      <span>{formatTime(source.accessed_at)}</span>
                    </li>
                  ))}
                </ul>
              ) : (
                <Text type="secondary">没有成功访问的来源。</Text>
              )}
            </div>
            {(reviewDraft.manual_fields?.length ?? 0) > 0 && (
              <Alert type="info" showIcon message={`包含人工修改：${reviewDraft.manual_fields!.join('、')}`} />
            )}
          </div>
        )}
      </Drawer>
    </Reveal>
  )
}
