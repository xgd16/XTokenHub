import { Alert, Button, Drawer, Progress, Space, Table, Tag, Tooltip } from 'antd'
import type { TableColumnsType } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { Channel, ChannelBalance, QuotaEstimate, QuotaMeter } from '../api/channel'
import { QUOTA_PLANS } from '../api/channel'
import { compactNumber, fullTime } from '../utils/format'
import { bindingWindowLabel, quotaBasisText, quotaColor, remainingPercent } from '../utils/quota'

/** OpenCode Go 额度抽屉：三窗口进度 + 每模型可调用量换算。 */
export function QuotaDrawer(props: {
  open: boolean
  channel: Channel | null
  entry?: ChannelBalance
  refreshing: boolean
  onRefresh: () => void
  onClose: () => void
}) {
  const { open, channel, entry, refreshing, onRefresh, onClose } = props
  const usage = entry?.usage
  const planLabel = QUOTA_PLANS.find((p) => p.value === usage?.plan)?.label ?? usage?.plan ?? 'Go'

  const meterRows: { key: string; title: string; hint: string; meter?: QuotaMeter }[] = [
    { key: 'rolling', title: '5 小时窗口', hint: '月额度的 20%', meter: usage?.rolling },
    { key: 'weekly', title: '本周窗口', hint: '月额度的 50%，周一 00:00 UTC 重置', meter: usage?.weekly },
    { key: 'monthly', title: '本月额度', hint: '随付费周期重置', meter: usage?.monthly },
  ]

  const columns: TableColumnsType<QuotaEstimate> = [
    {
      title: '模型',
      dataIndex: 'model',
      key: 'model',
      render: (v: string) => <span className="mono" style={{ fontSize: 12 }}>{v}</span>,
    },
    {
      title: '本月剩余',
      key: 'remaining',
      align: 'right',
      render: (_, r) => (
        <Tooltip title={`剩余 ${r.remaining_percent.toFixed(1)}% · $${r.remaining_usd.toFixed(2)}`}>
          <span className="mono" style={{ fontSize: 12 }}>${r.remaining_usd.toFixed(2)}</span>
        </Tooltip>
      ),
    },
    {
      title: '可调用',
      key: 'calls',
      align: 'right',
      render: (_, r) =>
        r.remaining_calls > 0 ? (
          <Tooltip title={`约 ${compactNumber(r.remaining_tokens)} tokens · 单次约 ${compactNumber(r.avg_tokens_per_call)} tokens`}>
            <span className="mono" style={{ fontSize: 12 }}>≈ {compactNumber(r.remaining_calls)} 次</span>
          </Tooltip>
        ) : (
          <span style={{ color: 'var(--text-faint)', fontSize: 12 }}>—</span>
        ),
    },
    {
      title: '当前窗口',
      key: 'window',
      align: 'right',
      render: (_, r) => {
        if (r.limited) return <Tag color="red">已限流</Tag>
        if (!(r.window_calls > 0)) return <span style={{ color: 'var(--text-faint)', fontSize: 12 }}>—</span>
        return (
          <Tooltip title={`当前最先触发：${bindingWindowLabel(r.binding_window)}，约 ${compactNumber(r.window_tokens)} tokens`}>
            <span className="mono" style={{ fontSize: 12 }}>≈ {compactNumber(r.window_calls)} 次</span>
          </Tooltip>
        )
      },
    },
    {
      title: '样本',
      dataIndex: 'samples',
      key: 'samples',
      align: 'right',
      width: 84,
      render: (v: number, r) => (
        <Tooltip title={`近 7 天 ${v} 次调用 · 置信度 ${r.confidence}`}>
          <span className="mono" style={{ color: 'var(--text-faint)', fontSize: 12 }}>{v} 次</span>
        </Tooltip>
      ),
    },
  ]

  return (
    <Drawer
      title={channel ? `Go 额度 · ${channel.name}` : 'Go 额度'}
      open={open}
      onClose={onClose}
      width={620}
      destroyOnHidden
      extra={
        <Space>
          <Button size="small" icon={<ReloadOutlined />} loading={refreshing} onClick={onRefresh}>
            刷新
          </Button>
        </Space>
      }
    >
      {!entry ? (
        <Alert type="info" showIcon message="额度查询中…" />
      ) : !entry.supported ? (
        <Alert type="warning" showIcon message="该渠道不支持额度查询" />
      ) : !entry.ok ? (
        <Alert type="error" showIcon message="额度查询失败" description={entry.error || '未知错误'} />
      ) : (
        <Space direction="vertical" size={18} style={{ width: '100%' }}>
          <Space size={8} wrap>
            <Tag color="green">{planLabel}</Tag>
            <span style={{ color: 'var(--text-faint)', fontSize: 12 }}>
              拉取于 {entry.fetched_at ? fullTime(entry.fetched_at) : '—'}
              {usage?.catalog_at ? ` · 目录 ${fullTime(usage.catalog_at)}` : ''}
            </span>
          </Space>

          {usage?.catalog_error && (
            <Alert type="warning" showIcon message="模型目录拉取失败，暂不换算次数" description={usage.catalog_error} />
          )}

          <div style={{ display: 'grid', gap: 14 }}>
            {meterRows.map((row) => {
              const used = Math.max(0, Math.min(100, row.meter?.percent ?? 0))
              const left = remainingPercent(row.meter)
              return (
                <div key={row.key}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', gap: 8 }}>
                    <span style={{ fontSize: 13 }}>
                      {row.title}
                      <span style={{ color: 'var(--text-faint)', fontSize: 11, marginLeft: 6 }}>{row.hint}</span>
                    </span>
                    <span className="mono" style={{ fontSize: 12, color: quotaColor(left) }}>
                      剩余 {left.toFixed(left < 10 ? 1 : 0)}% · 已用 {used.toFixed(0)}%
                    </span>
                  </div>
                  <Progress
                    percent={used}
                    showInfo={false}
                    strokeColor={quotaColor(left)}
                    trailColor="var(--border-faint)"
                    size="small"
                  />
                  <div style={{ color: 'var(--text-faint)', fontSize: 11 }}>
                    {row.meter?.resets_at ? `重置于 ${fullTime(row.meter.resets_at)}` : '重置时间未知'}
                    {row.meter?.status === 'rate-limited' ? ' · 当前已限流' : ''}
                  </div>
                </div>
              )
            })}
          </div>

          <div>
            <div style={{ fontSize: 13, marginBottom: 8 }}>按模型换算</div>
            <Table<QuotaEstimate>
              size="small"
              rowKey="model"
              pagination={false}
              columns={columns}
              dataSource={entry.estimates ?? (entry.estimate ? [entry.estimate] : [])}
              locale={{ emptyText: '渠道模型不在 Go 目录中，暂无法换算' }}
            />
          </div>

          {entry.estimate?.note && <Alert type="info" showIcon message={entry.estimate.note} />}
          <div style={{ color: 'var(--text-faint)', fontSize: 12, lineHeight: 1.7 }}>
            {quotaBasisText(entry)}
            <br />
            额度百分比来自 OpenCode Go 官方用量接口；「可调用」按本网关近 7 天 token 画像 × 目录价格估算，
            不含其它客户端在同一 Key 上的调用，仅作参考。
          </div>
        </Space>
      )}
    </Drawer>
  )
}
