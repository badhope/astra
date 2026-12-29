import { useCallback, useEffect, useMemo, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { formatQuota } from '@/lib/format'
import { toast } from 'sonner'

type ChainModel = {
  model: string
  upstream: string
  mapped: boolean
  groups: string[]
  enabled_groups: string[]
  missing_ability: boolean
  has_pricing: boolean
  has_ratio: boolean
  model_ratio?: number
  has_price: boolean
  price?: number
  completion_ratio?: number
  has_cache_ratio: boolean
  cache_ratio?: number
}

type ChainChannel = {
  id: number
  name: string
  status: number
  type: number
  type_name: string
  base_url: string
  tag: string
  groups: string[]
  priority: number
  weight: number
  used_quota: number
  balance: number
  balance_amount: number | null
  balance_currency: string
  balance_unlimited: boolean
  balance_reported: boolean
  balance_updated_time: number
  balance_error?: string
  balance_detail?: any
  models: ChainModel[]
  model_count: number
  ability_count: number
  enabled_ability_count: number
  issue_count: number
  issues: string[]
  missing_models?: string[]
  extra_models?: string[]
  mapping_extras?: string[]
  missing_pricing?: string[]
  pending_pricing_models?: string[]
  suffix_warnings?: string[]
}

type ChainSummary = {
  total_channels: number
  enabled_channels: number
  disabled_channels: number
  balance_reported: number
  balance_missing: number
  issue_channels: number
  issue_count: number
  channel_model_count: number
  distinct_models: number
  ability_count: number
  enabled_ability_count: number
  generated_at: number
}

type Inventory = {
  summary: ChainSummary
  channels: ChainChannel[]
}

type FilterKey = 'all' | 'active' | 'inactive' | 'issues' | 'balance'

function unwrap(res: any) {
  const body = res?.data ?? res
  return body?.data ?? body
}

function errMsg(e: any): string {
  return (
    e?.response?.data?.message ||
    e?.response?.data?.message_key ||
    e?.message ||
    '请求失败'
  )
}

function fmtTime(sec?: number) {
  if (!sec) return '—'
  const d = new Date(sec * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function fmtNum(n?: number) {
  if (n === undefined || n === null || Number.isNaN(Number(n))) return '—'
  return String(Number(Number(n).toFixed(4)))
}

function balanceInfo(c: ChainChannel) {
  if (c.balance_unlimited) {
    return { text: '无限', sub: '上游不限额', tone: 'text-emerald-600 dark:text-emerald-400' }
  }
  if (c.balance_amount !== null && c.balance_amount !== undefined) {
    const cur = c.balance_currency || 'USD'
    const prefix = cur === 'USD' ? '$' : cur === 'CNY' ? '¥' : `${cur} `
    return {
      text: `${prefix}${Number(c.balance_amount).toFixed(2)}`,
      sub: c.balance_updated_time ? `更新于 ${fmtTime(c.balance_updated_time).slice(5)}` : '已上报',
      tone: Number(c.balance_amount) <= 5 ? 'text-amber-600 dark:text-amber-400' : '',
    }
  }
  if (c.balance_error) {
    return {
      text: '查询失败',
      sub: c.balance_error.slice(0, 42),
      tone: 'text-red-600 dark:text-red-400',
    }
  }
  return { text: '未上报', sub: '上游未提供余额', tone: 'text-muted-foreground' }
}

function modelPricing(m: ChainModel) {
  if (m.missing_ability) {
    return m.has_pricing
      ? { main: '已定价 · 未上架', sub: '当前不可调用' }
      : { main: '待定价 · 未上架', sub: '当前不可调用，不会计费' }
  }
  if (m.has_price) return { main: `按次 $${fmtNum(m.price)}`, sub: '' }
  if (m.has_ratio) {
    const bits = [`倍率 ${fmtNum(m.model_ratio)}`]
    if (m.completion_ratio !== undefined) bits.push(`输出×${fmtNum(m.completion_ratio)}`)
    if (m.has_cache_ratio) bits.push(`缓存×${fmtNum(m.cache_ratio)}`)
    return { main: bits[0], sub: bits.slice(1).join(' · ') }
  }
  return { main: '未配置定价', sub: '会按默认倍率计费', bad: true }
}

function StatBox(props: { label: string; value: string; sub?: string; bad?: boolean }) {
  return (
    <div className='bg-card rounded-lg border p-3.5'>
      <div className='text-muted-foreground text-xs font-medium tracking-wide'>{props.label}</div>
      <div className='mt-1.5 font-mono text-xl font-bold tracking-tight tabular-nums'>{props.value}</div>
      {props.sub ? (
        <div className={`mt-1 text-xs ${props.bad ? 'text-red-600 dark:text-red-400' : 'text-muted-foreground'}`}>
          {props.sub}
        </div>
      ) : null}
    </div>
  )
}

export function ChannelChainTab() {
  const [data, setData] = useState<Inventory | null>(null)
  const [loading, setLoading] = useState(true)
  const [q, setQ] = useState('')
  const [filter, setFilter] = useState<FilterKey>('all')
  const [expanded, setExpanded] = useState<Set<number>>(new Set())

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get('/api/astra/admin/channel-chain')
      const payload = unwrap(res)
      if (!payload?.channels) throw new Error('返回数据格式不正确')
      setData(payload as Inventory)
    } catch (e) {
      toast.error(`加载渠道链路失败：${  errMsg(e)}`)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  const channels = data?.channels || []
  const summary = data?.summary

  const filtered = useMemo(() => {
    const k = q.trim().toLowerCase()
    return channels.filter((c) => {
      if (filter === 'active' && Number(c.status) !== 1) return false
      if (filter === 'inactive' && Number(c.status) === 1) return false
      if (filter === 'issues' && Number(c.issue_count) === 0) return false
      if (filter === 'balance' && !c.balance_reported) return false
      if (!k) return true
      const haystack = [
        String(c.id),
        c.name,
        c.tag,
        c.base_url,
        c.type_name,
        (c.groups || []).join(' '),
        ...(c.models || []).flatMap((m) => [m.model, m.upstream, (m.groups || []).join(' ')]),
      ]
        .join(' ')
        .toLowerCase()
      return haystack.includes(k)
    })
  }, [channels, q, filter])

  const allShownExpanded = filtered.length > 0 && filtered.every((c) => expanded.has(c.id))

  const toggle = (id: number) => {
    setExpanded((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  const toggleAll = () => {
    setExpanded((prev) => {
      const next = new Set(prev)
      if (allShownExpanded) {
        filtered.forEach((c) => next.delete(c.id))
      } else {
        filtered.forEach((c) => next.add(c.id))
      }
      return next
    })
  }

  const filterButtons: Array<{ key: FilterKey; label: string }> = [
    { key: 'all', label: '全部' },
    { key: 'active', label: '启用中' },
    { key: 'inactive', label: '已停用' },
    { key: 'issues', label: '有异常' },
    { key: 'balance', label: '有余额' },
  ]

  return (
    <div className='space-y-3'>
      <div className='grid grid-cols-2 gap-2.5 lg:grid-cols-4'>
        <StatBox
          label='渠道总数'
          value={summary ? String(summary.total_channels) : '—'}
          sub={summary ? `${summary.enabled_channels} 启用 · ${summary.disabled_channels} 停用` : undefined}
        />
        <StatBox
          label='已上报余额'
          value={summary ? String(summary.balance_reported) : '—'}
          sub={summary ? `${summary.balance_missing} 个上游未提供余额` : undefined}
        />
        <StatBox
          label='在售模型'
          value={summary ? String(summary.distinct_models) : '—'}
          sub={
            summary
              ? `${summary.channel_model_count} 条渠道模型 · ${summary.enabled_ability_count} 条可路由`
              : undefined
          }
        />
        <StatBox
          label='一致性异常'
          value={summary ? String(summary.issue_channels) : '—'}
          sub={summary ? `共 ${summary.issue_count} 项提示` : undefined}
          bad={Boolean(summary && summary.issue_count > 0)}
        />
      </div>

      <div className='flex flex-wrap items-center gap-2'>
        <Input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder='搜索渠道 / 编号 / 标签 / 分组 / 模型 / 上游模型名…'
          className='h-9 w-full sm:max-w-md'
        />
        <div className='flex flex-wrap items-center gap-1'>
          {filterButtons.map((f) => (
            <Button
              key={f.key}
              size='sm'
              variant={filter === f.key ? 'default' : 'outline'}
              className='h-8 px-2.5 text-xs'
              onClick={() => setFilter(f.key)}
            >
              {f.label}
            </Button>
          ))}
        </div>
        <div className='ml-auto flex items-center gap-1.5'>
          <Button variant='outline' size='sm' onClick={toggleAll} disabled={filtered.length === 0}>
            {allShownExpanded ? '全部收起' : '全部展开'}
          </Button>
          <Button variant='outline' size='sm' onClick={load} disabled={loading}>
            {loading ? '刷新中…' : '刷新'}
          </Button>
        </div>
      </div>

      {loading && !data ? (
        <Card className='py-12 text-center text-sm text-muted-foreground'>加载中…</Card>
      ) : filtered.length === 0 ? (
        <Card className='py-12 text-center text-sm text-muted-foreground'>没有匹配的渠道</Card>
      ) : (
        <div className='space-y-2.5'>
          {filtered.map((c) => {
            const enabled = Number(c.status) === 1
            const isOpen = expanded.has(c.id)
            const bal = balanceInfo(c)
            return (
              <Card key={c.id} className='gap-0 p-3.5 sm:p-4'>
                <div className='flex flex-wrap items-start justify-between gap-3'>
                  <div className='min-w-0 flex-1'>
                    <div className='flex flex-wrap items-center gap-1.5'>
                      <span className='text-sm font-semibold'>{c.name}</span>
                      <span
                        className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ${
                          enabled
                            ? 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'
                            : 'bg-red-500/10 text-red-600 dark:text-red-400'
                        }`}
                      >
                        <span className={`size-1.5 rounded-full ${enabled ? 'bg-emerald-500' : 'bg-red-500'}`} />
                        {enabled ? '启用' : '停用'}
                      </span>
                      <span className='text-muted-foreground font-mono text-[11px]'>#{c.id}</span>
                      {c.tag ? (
                        <span className='bg-muted text-muted-foreground rounded px-1.5 py-0.5 text-[10px]'>{c.tag}</span>
                      ) : null}
                      {c.issue_count > 0 ? (
                        <span className='rounded-full bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300'>
                          {c.issue_count} 项提示
                        </span>
                      ) : (
                        <span className='rounded-full bg-emerald-500/10 px-2 py-0.5 text-[11px] text-emerald-600 dark:text-emerald-400'>
                          一致
                        </span>
                      )}
                    </div>
                    <div className='text-muted-foreground mt-1 break-all text-[11px]'>
                      {c.type_name} · {c.base_url || '未配置上游地址'}
                    </div>
                    <div className='text-muted-foreground mt-0.5 break-all text-[11px]'>
                      分组：{(c.groups || []).join(' / ') || '—'} · 优先级 {c.priority} ·{' '}
                      {c.model_count} 个模型（{c.enabled_ability_count} 条可路由）· 已用 {formatQuota(Number(c.used_quota) || 0)}
                    </div>
                  </div>
                  <div className='flex items-center gap-3'>
                    <div className='text-right'>
                      <div className='text-muted-foreground text-[10px]'>上游余额</div>
                      <div className={`font-mono text-sm font-semibold ${bal.tone || ''}`}>{bal.text}</div>
                      <div className='text-muted-foreground max-w-[190px] truncate text-[10px]' title={bal.sub}>
                        {bal.sub}
                      </div>
                    </div>
                    <Button
                      variant='outline'
                      size='sm'
                      className='h-8 shrink-0 px-2.5 text-xs'
                      onClick={() => toggle(c.id)}
                    >
                      {isOpen ? '收起模型' : `展开模型 (${c.model_count})`}
                    </Button>
                  </div>
                </div>

                {c.issues.length > 0 ? (
                  <div className='mt-2.5 rounded-md border border-amber-500/30 bg-amber-500/10 px-2.5 py-2 text-[11px] text-amber-800 dark:text-amber-300'>
                    <div className='font-medium'>一致性提示</div>
                    <ul className='mt-1 list-disc space-y-0.5 pl-4'>
                      {c.issues.map((issue, i) => (
                        <li key={i}>{issue}</li>
                      ))}
                    </ul>
                    {c.extra_models && c.extra_models.length > 0 ? (
                      <div className='mt-1 break-all opacity-90'>冗余路由模型：{c.extra_models.join('、')}</div>
                    ) : null}
                    {c.missing_models && c.missing_models.length > 0 ? (
                      <div className='mt-0.5 break-all opacity-90'>未进入路由表的模型：{c.missing_models.join('、')}</div>
                    ) : null}
                    {c.missing_pricing && c.missing_pricing.length > 0 ? (
                      <div className='mt-0.5 break-all opacity-90'>缺少定价：{c.missing_pricing.join('、')}</div>
                    ) : null}
                  </div>
                ) : null}

                {c.pending_pricing_models && c.pending_pricing_models.length > 0 ? (
                  <div className='text-muted-foreground mt-1.5 break-all text-[11px]'>
                    待定价未上架（{c.pending_pricing_models.length}）：{c.pending_pricing_models.join('、')}
                  </div>
                ) : null}

                {isOpen ? (
                  c.models.length === 0 ? (
                    <div className='text-muted-foreground mt-2.5 rounded-md border border-dashed p-3 text-center text-xs'>
                      这个渠道没有配置模型
                    </div>
                  ) : (
                    <div className='mt-2.5 grid gap-1.5'>
                      {c.models.map((m) => {
                        const pricing = modelPricing(m)
                        return (
                          <div
                            key={m.model}
                            className='bg-muted/20 flex flex-col justify-between gap-1.5 rounded-md border px-2.5 py-2 text-xs sm:flex-row sm:items-center'
                          >
                            <div className='min-w-0'>
                              <div className='flex flex-wrap items-center gap-1.5'>
                                <span className='font-mono font-medium break-all'>{m.model}</span>
                                {m.missing_ability && !m.has_pricing ? (
                                  <span className='bg-muted text-muted-foreground rounded px-1.5 py-0.5 text-[10px]'>
                                    待定价未上架
                                  </span>
                                ) : m.missing_ability ? (
                                  <span className='rounded bg-red-500/10 px-1.5 py-0.5 text-[10px] text-red-600 dark:text-red-400'>
                                    无路由
                                  </span>
                                ) : null}
                                {!m.has_pricing && !m.missing_ability ? (
                                  <span className='rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-700 dark:text-amber-300'>
                                    缺定价
                                  </span>
                                ) : null}
                              </div>
                              <div className='text-muted-foreground mt-0.5 break-all text-[11px]'>
                                {m.mapped ? `→ 上游 ${m.upstream || m.model}` : '→ 直连，不重命名'}
                              </div>
                              <div className='text-muted-foreground mt-0.5 break-all text-[10px]'>
                                路由分组：{(m.groups || []).join(' / ') || '无'}
                                {m.enabled_groups && m.enabled_groups.length !== m.groups.length
                                  ? ` · 启用：${m.enabled_groups.join(' / ') || '无'}`
                                  : ''}
                              </div>
                            </div>
                            <div className='shrink-0 text-left font-mono text-[11px] sm:text-right'>
                              <div className={pricing.bad ? 'text-amber-700 dark:text-amber-300' : ''}>
                                {pricing.main}
                              </div>
                              {pricing.sub ? (
                                <div className='text-muted-foreground mt-0.5 text-[10px]'>{pricing.sub}</div>
                              ) : null}
                            </div>
                          </div>
                        )
                      })}
                    </div>
                  )
                ) : null}
              </Card>
            )
          })}
        </div>
      )}

      <div className='text-muted-foreground text-[11px]'>
        共 {filtered.length} 个渠道
        {summary?.generated_at ? ` · 数据生成于 ${fmtTime(summary.generated_at)}` : ''}
        。余额显示的是上游渠道余额，未上报表示当前上游没有余额查询接口；模型链路按「公共模型名 → 上游映射名」展示。
      </div>
    </div>
  )
}