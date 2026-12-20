// Xingji customization: lean operations console at /admin.
// Replaces the sprawling legacy admin navigation with one native page:
// overview -> channels -> users -> card codes -> models, plus links to the
// legacy pages only for advanced editing (channel secrets, model metadata...).
import { useCallback, useEffect, useMemo, useState } from 'react'

import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { formatQuota, parseQuotaFromDollars } from '@/lib/format'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'
import { toast } from 'sonner'

import { AgentIntegrationsTab } from './agent-integrations-tab'
import { AgentOpsTab } from './agent-ops-tab'
import { ChannelChainTab } from './channel-chain-tab'
import { FinanceTab, RiskTab } from './finance-tabs'
import { GongyiAccountsTab } from './gongyi-accounts-tab'
import { TicketsTab } from './tickets-tab'

type AdminTab = 'overview' | 'finance' | 'gongyi' | 'risk' | 'channels' | 'chain' | 'users' | 'tickets' | 'cards' | 'models' | 'pricing' | 'agent' | 'agentops' | 'logs' | 'settings'

const TABS: Array<{ id: AdminTab; label: string; hint: string; rootOnly?: boolean }> = [
  { id: 'overview', label: '总览', hint: '经营与用量' },
  { id: 'finance', label: '财务与护栏', hint: '利润 · 余额 · 调价', rootOnly: true },
  { id: 'gongyi', label: '公益站账号', hint: '邮箱 · 余额 · 签到', rootOnly: true },
  { id: 'risk', label: '风控', hint: '登录注册 · 封禁', rootOnly: true },
  { id: 'channels', label: '渠道', hint: '上游状态' },
  { id: 'chain', label: '渠道链路', hint: '余额 · 模型 · 映射' },
  { id: 'users', label: '用户', hint: '余额与状态' },
  { id: 'tickets', label: '工单', hint: '客服与反馈' },
  { id: 'cards', label: '卡密', hint: '生成与核销' },
  { id: 'models', label: '模型', hint: '在售清单' },
  { id: 'pricing', label: '价格与倍率', hint: '改价 · 预览 · 回滚', rootOnly: true },
  { id: 'agent', label: 'Agent 集成', hint: 'MCP · 授权 · 通知', rootOnly: true },
  { id: 'agentops', label: 'Agent 调度', hint: 'Worker · 队列 · 告警' },
  { id: 'logs', label: '日志', hint: '调用与审计' },
  { id: 'settings', label: '设置', hint: '站点基础', rootOnly: true },
]

function fmtTime(sec?: number) {
  if (!sec) return '—'
  const d = new Date(sec * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function unwrap(res: any) {
  const body = res?.data ?? res
  return body?.data ?? body
}

function bodyOf(res: any) {
  return res?.data ?? res
}

function errMsg(e: any): string {
  return (
    e?.response?.data?.message ||
    e?.response?.data?.message_key ||
    e?.message ||
    '请求失败'
  )
}

function StatCard(props: {
  label: string
  value: string
  sub?: string
  tone?: string
}) {
  return (
    <div className='bg-card rounded-lg border p-3.5 sm:p-4'>
      <div className='text-muted-foreground text-xs font-medium tracking-wide'>
        {props.label}
      </div>
      <div className='mt-1.5 font-mono text-xl font-bold tracking-tight tabular-nums sm:text-2xl'>
        {props.value}
      </div>
      {props.sub ? (
        <div className={`mt-1 text-xs ${props.tone || 'text-muted-foreground'}`}>
          {props.sub}
        </div>
      ) : null}
    </div>
  )
}

function StatusPill(props: { ok: boolean; okText?: string; badText?: string }) {
  return (
    <span
      className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ${
        props.ok
          ? 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'
          : 'bg-red-500/10 text-red-600 dark:text-red-400'
      }`}
    >
      <span
        className={`size-1.5 rounded-full ${props.ok ? 'bg-emerald-500' : 'bg-red-500'}`}
      />
      {props.ok ? props.okText || '正常' : props.badText || '停用'}
    </span>
  )
}

type ChannelForm = {
  id?: number
  name: string
  type: string
  base_url: string
  key: string
  models: string
  group: string
  priority: string
  weight: string
  tag: string
}

const EMPTY_CHANNEL_FORM: ChannelForm = {
  name: '',
  type: '1',
  base_url: '',
  key: '',
  models: '',
  group: 'universal-default',
  priority: '0',
  weight: '1',
  tag: '',
}

// ---------------------------------------------------------------------------
// Overview
// ---------------------------------------------------------------------------
function OverviewTab() {
  const [days, setDays] = useState(7)
  const [data, setData] = useState<any>(null)
  const [channels, setChannels] = useState<any[]>([])
  const [loading, setLoading] = useState(true)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [ins, ch] = await Promise.all([
        api.get('/api/data/insights', {
          params: { days, exclude_admin: 1 },
        }),
        api.get('/api/channel/', { params: { p: 1, page_size: 200 } }).catch(() => null),
      ])
      setData(unwrap(ins))
      const chItems = unwrap(ch)?.items
      if (Array.isArray(chItems)) setChannels(chItems)
    } catch (e) {
      toast.error('加载经营数据失败：' + errMsg(e))
    } finally {
      setLoading(false)
    }
  }, [days])

  useEffect(() => {
    load()
  }, [load])

  const daily: any[] = data?.daily || []
  const maxReq = Math.max(1, ...daily.map((d) => Number(d.requests) || 0))
  const enabledCh = channels.filter((c) => Number(c.status) === 1).length
  const totalCh = channels.length
  const chModels = channels.reduce((acc, c) => {
    const m = String(c.models || '').split(',').filter(Boolean).length
    return acc + m
  }, 0)
  const convRate =
    Number(data?.topup_users) > 0
      ? Math.round((Number(data?.retained_users) / Number(data?.topup_users)) * 100)
      : 0

  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='text-muted-foreground text-sm'>
          经营数据默认剔除管理员与内部自测账号；金额按站内额度换算。
        </div>
        <div className='flex gap-1 rounded-lg border p-1'>
          {[7, 30, 90].map((d) => (
            <button
              key={d}
              type='button'
              onClick={() => setDays(d)}
              className={`rounded-md px-3 py-1 text-xs font-medium ${
                days === d
                  ? 'bg-foreground text-background'
                  : 'text-muted-foreground hover:bg-muted'
              }`}
            >
              近 {d} 天
            </button>
          ))}
        </div>
      </div>

      {loading && !data ? (
        <div className='text-muted-foreground py-16 text-center text-sm'>加载中…</div>
      ) : (
        <>
          <div className='grid grid-cols-2 gap-3 lg:grid-cols-4'>
            <StatCard
              label='今日使用人数'
              value={String(data?.today_users ?? 0)}
              sub={`近 ${days} 天活跃 ${data?.active_users ?? 0} 人（不含游客/管理员）`}
            />
            <StatCard
              label='今日调用次数'
              value={Number(data?.today_requests ?? 0).toLocaleString()}
              sub={`近 ${days} 天 ${Number(data?.requests ?? 0).toLocaleString()} 次 · 日均 ${Math.round(Number(data?.requests ?? 0) / Math.max(1, days))} 次`}
            />
            <StatCard
              label='今日消耗额度'
              value={formatQuota(Number(data?.today_quota ?? 0))}
              sub={`近 ${days} 天共 ${formatQuota(Number(data?.quota ?? 0))} · 用户实际消费`}
            />
            <StatCard
              label='充值金额'
              value={formatQuota(Number(data?.topup_quota ?? 0))}
              sub={`${data?.topup_users ?? 0} 人 · ${data?.topup_count ?? 0} 笔兑换`}
            />
          </div>

          <div className='grid gap-4 lg:grid-cols-[minmax(0,1.5fr)_minmax(0,1fr)]'>
            <Card className='gap-0 overflow-hidden py-0'>
              <div className='border-b px-4 py-3'>
                <div className='text-sm font-semibold'>近 {days} 天调用趋势</div>
                <div className='text-muted-foreground mt-0.5 text-xs'>
                  柱高按每日成功调用次数，悬浮看当天完整数据
                </div>
              </div>
              <div className='p-4'>
                {daily.length === 0 ? (
                  <div className='text-muted-foreground py-10 text-center text-sm'>
                    这段时间还没有调用数据
                  </div>
                ) : (
                  <div className='flex h-44 items-end gap-1'>
                    {daily.map((d, i) => {
                      const h = Math.max(
                        3,
                        Math.round((Number(d.requests) / maxReq) * 100)
                      )
                      return (
                        <div
                          key={d.date + i}
                          className='group flex h-full min-w-0 flex-1 flex-col items-center justify-end gap-1'
                          title={`${d.date}｜调用 ${d.requests} 次｜活跃 ${d.users} 人｜消耗 ${formatQuota(Number(d.quota) || 0)}${Number(d.topup_quota) > 0 ? `｜充值 ${formatQuota(Number(d.topup_quota))}` : ''}`}
                        >
                          <div
                            className='bg-primary/70 group-hover:bg-primary w-full max-w-[26px] rounded-t transition-colors'
                            style={{ height: `${h}%` }}
                          />
                          {daily.length <= 14 || i % Math.ceil(daily.length / 10) === 0 ? (
                            <span className='text-muted-foreground scale-90 text-[9px] whitespace-nowrap'>
                              {String(d.date || '').slice(5)}
                            </span>
                          ) : (
                            <span className='h-[11px]' />
                          )}
                        </div>
                      )
                    })}
                  </div>
                )}
              </div>
            </Card>

            <Card className='gap-0 overflow-hidden py-0'>
              <div className='border-b px-4 py-3'>
                <div className='text-sm font-semibold'>站点状态</div>
              </div>
              <div className='space-y-3 p-4 text-sm'>
                <div className='flex items-center justify-between'>
                  <span className='text-muted-foreground'>在用渠道</span>
                  <span className='font-mono font-semibold'>
                    {enabledCh} / {totalCh}
                  </span>
                </div>
                <div className='flex items-center justify-between'>
                  <span className='text-muted-foreground'>渠道挂载模型（含重复）</span>
                  <span className='font-mono font-semibold'>{chModels}</span>
                </div>
                <div className='flex items-center justify-between'>
                  <span className='text-muted-foreground'>充值后留存</span>
                  <span className='font-mono font-semibold'>
                    {convRate}%
                    <span className='text-muted-foreground ml-1 text-xs font-normal'>
                      ({data?.retained_users ?? 0}/{data?.topup_users ?? 0})
                    </span>
                  </span>
                </div>
                <div className='text-muted-foreground border-t pt-3 text-xs leading-relaxed'>
                  渠道状态、测试与启停、卡密生成核销，都已经收进对应标签页；站内全部日常运营都在这一页完成。
                </div>
              </div>
            </Card>
          </div>

          <div className='grid gap-4 lg:grid-cols-2'>
            <Card className='gap-0 overflow-hidden py-0'>
              <div className='border-b px-4 py-3 text-sm font-semibold'>热门模型</div>
              <div className='max-h-80 overflow-auto'>
                <table className='w-full text-sm'>
                  <thead className='text-muted-foreground bg-muted/30 text-left text-xs'>
                    <tr>
                      <th className='px-4 py-2 font-medium'>模型</th>
                      <th className='px-3 py-2 text-right font-medium'>调用</th>
                      <th className='px-3 py-2 text-right font-medium'>用户</th>
                      <th className='px-4 py-2 text-right font-medium'>消耗</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(data?.models || []).slice(0, 12).map((m: any) => (
                      <tr key={m.model} className='border-t'>
                        <td className='max-w-[220px] truncate px-4 py-2 font-mono text-xs' title={m.model}>
                          {m.model}
                        </td>
                        <td className='px-3 py-2 text-right font-mono text-xs'>
                          {m.requests}
                        </td>
                        <td className='px-3 py-2 text-right font-mono text-xs'>
                          {m.users}
                        </td>
                        <td className='px-4 py-2 text-right font-mono text-xs'>
                          {formatQuota(Number(m.quota) || 0)}
                        </td>
                      </tr>
                    ))}
                    {(!data?.models || data.models.length === 0) && (
                      <tr>
                        <td colSpan={4} className='text-muted-foreground py-8 text-center text-sm'>
                          暂无数据
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </Card>

            <Card className='gap-0 overflow-hidden py-0'>
              <div className='border-b px-4 py-3 text-sm font-semibold'>活跃用户</div>
              <div className='max-h-80 overflow-auto'>
                <table className='w-full text-sm'>
                  <thead className='text-muted-foreground bg-muted/30 text-left text-xs'>
                    <tr>
                      <th className='px-4 py-2 font-medium'>用户</th>
                      <th className='px-3 py-2 text-right font-medium'>调用</th>
                      <th className='px-3 py-2 text-right font-medium'>消耗</th>
                      <th className='px-4 py-2 text-right font-medium'>最近活跃</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(data?.users || []).slice(0, 12).map((u: any) => (
                      <tr key={u.user_id} className='border-t'>
                        <td className='max-w-[170px] truncate px-4 py-2 text-xs font-medium' title={u.username}>
                          {u.username}
                        </td>
                        <td className='px-3 py-2 text-right font-mono text-xs'>
                          {u.requests}
                        </td>
                        <td className='px-3 py-2 text-right font-mono text-xs'>
                          {formatQuota(Number(u.quota) || 0)}
                        </td>
                        <td className='text-muted-foreground px-4 py-2 text-right text-xs whitespace-nowrap'>
                          {fmtTime(u.last_at).slice(5)}
                        </td>
                      </tr>
                    ))}
                    {(!data?.users || data.users.length === 0) && (
                      <tr>
                        <td colSpan={4} className='text-muted-foreground py-8 text-center text-sm'>
                          暂无数据
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </Card>
          </div>
        </>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Channels
// ---------------------------------------------------------------------------
function ChannelsTab() {
  const [items, setItems] = useState<any[]>([])
  const [loading, setLoading] = useState(true)
  const [q, setQ] = useState('')
  const [busyId, setBusyId] = useState<number | null>(null)
  const [form, setForm] = useState<ChannelForm | null>(null)
  const [savingChannel, setSavingChannel] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get('/api/channel/', {
        params: { p: 1, page_size: 300 },
      })
      const data = unwrap(res)
      setItems(Array.isArray(data?.items) ? data.items : [])
    } catch (e) {
      toast.error('加载渠道失败：' + errMsg(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  const filtered = useMemo(() => {
    const k = q.trim().toLowerCase()
    if (!k) return items
    return items.filter((c) =>
      [c.name, c.tag, c.group, c.base_url, String(c.id), c.models]
        .filter(Boolean)
        .some((v) => String(v).toLowerCase().includes(k))
    )
  }, [items, q])

  const toggleStatus = async (ch: any) => {
    const next = Number(ch.status) === 1 ? 2 : 1
    if (
      !window.confirm(
        `${next === 1 ? '启用' : '停用'}渠道「${ch.name}」？${next === 2 ? '停用后该线路不再接流量。' : ''}`
      )
    )
      return
    setBusyId(ch.id)
    try {
      const res = await api.post(`/api/channel/${ch.id}/status`, { status: next })
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '操作失败')
      toast.success(next === 1 ? '已启用' : '已停用')
      await load()
    } catch (e) {
      toast.error(errMsg(e))
    } finally {
      setBusyId(null)
    }
  }

  const testChannel = async (ch: any) => {
    setBusyId(ch.id)
    try {
      const res = await api.get(`/api/channel/test/${ch.id}`)
      const body = bodyOf(res)
      if (body?.success) {
        toast.success(
          `「${ch.name}」正常${body.time ? `，${Number(body.time).toFixed(2)}s` : ''}`
        )
      } else {
        toast.error(body?.message || '测试未通过')
      }
    } catch (e) {
      toast.error('测试失败：' + errMsg(e))
    } finally {
      setBusyId(null)
    }
  }

  const openEdit = (ch: any) => {
    setForm({
      id: ch.id,
      name: ch.name || '',
      type: String(ch.type ?? 1),
      base_url: ch.base_url || '',
      key: '',
      models: String(ch.models || '').split(',').filter(Boolean).join(','),
      group: ch.group || 'universal-default',
      priority: String(ch.priority ?? 0),
      weight: String(ch.weight ?? 1),
      tag: ch.tag || '',
    })
  }

  const saveChannel = async () => {
    if (!form) return
    if (!form.name.trim()) {
      toast.error('请填写渠道名称')
      return
    }
    if (!form.id && !form.key.trim()) {
      toast.error('新增渠道必须填写密钥')
      return
    }
    const normalize = (v: string) =>
      v
        .split(/[\s,，]+/)
        .map((x) => x.trim())
        .filter(Boolean)
        .join(',')
    const base: any = {
      name: form.name.trim(),
      type: Number(form.type) || 1,
      base_url: form.base_url.trim(),
      models: normalize(form.models),
      group: normalize(form.group),
      priority: Number(form.priority) || 0,
      weight: Number(form.weight) || 1,
      tag: form.tag.trim(),
    }
    setSavingChannel(true)
    try {
      let res: any
      if (form.id) {
        const payload: any = { id: form.id, ...base }
        if (form.key.trim()) payload.key = form.key.trim()
        res = await api.put('/api/channel/', payload)
      } else {
        res = await api.post('/api/channel/', {
          mode: 'single',
          channel: { ...base, key: form.key.trim(), status: 1 },
        })
      }
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '保存失败')
      toast.success(form.id ? '渠道已更新' : '渠道已新增')
      setForm(null)
      await load()
    } catch (e) {
      toast.error('保存渠道失败：' + errMsg(e))
    } finally {
      setSavingChannel(false)
    }
  }

  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <Input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder='搜索渠道名 / 标签 / 分组 / 模型…'
          className='h-9 w-full sm:max-w-sm'
        />
        <div className='flex items-center gap-2'>
          <Button variant='outline' size='sm' onClick={load} disabled={loading}>
            刷新
          </Button>
          <Button
            size='sm'
            onClick={() => setForm({ ...EMPTY_CHANNEL_FORM })}
          >
            新增渠道
          </Button>
        </div>
      </div>

      <Card className='gap-0 overflow-hidden py-0'>
        <div className='overflow-auto'>
          <table className='w-full text-sm'>
            <thead className='text-muted-foreground bg-muted/30 text-left text-xs'>
              <tr>
                <th className='px-3 py-2.5 font-medium'>渠道</th>
                <th className='px-3 py-2.5 font-medium'>状态</th>
                <th className='px-3 py-2.5 text-right font-medium'>优先级</th>
                <th className='px-3 py-2.5 text-right font-medium'>已用额度</th>
                <th className='px-3 py-2.5 text-right font-medium'>模型数</th>
                <th className='px-3 py-2.5 text-right font-medium'>上游余额</th>
                <th className='px-3 py-2.5 text-right font-medium'>操作</th>
              </tr>
            </thead>
            <tbody>
              {loading && (
                <tr>
                  <td colSpan={7} className='text-muted-foreground py-10 text-center text-sm'>
                    加载中…
                  </td>
                </tr>
              )}
              {!loading &&
                filtered.map((c) => {
                  const enabled = Number(c.status) === 1
                  const modelCount = String(c.models || '').split(',').filter(Boolean).length
                  const busy = busyId === c.id
                  return (
                    <tr key={c.id} className='border-t align-top'>
                      <td className='px-3 py-2.5'>
                        <div className='flex flex-wrap items-center gap-1.5'>
                          <span className='text-xs font-medium'>{c.name}</span>
                          {c.tag ? (
                            <span className='bg-muted text-muted-foreground rounded px-1.5 py-0.5 text-[10px]'>
                              {c.tag}
                            </span>
                          ) : null}
                        </div>
                        <div className='text-muted-foreground mt-0.5 text-[11px]'>
                          #{c.id} · {c.group || '—'}
                        </div>
                      </td>
                      <td className='px-3 py-2.5'>
                        <StatusPill ok={enabled} okText='启用' badText='停用' />
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {c.priority}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {formatQuota(Number(c.used_quota) || 0)}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {modelCount}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {Number(c.balance) > 0 ? `$${Number(c.balance).toFixed(2)}` : '—'}
                      </td>
                      <td className='px-3 py-2.5'>
                        <div className='flex flex-wrap justify-end gap-1.5'>
                          <Button
                            variant='outline'
                            size='sm'
                            className='h-7 px-2 text-xs'
                            disabled={busy}
                            onClick={() => openEdit(c)}
                          >
                            编辑
                          </Button>
                          <Button
                            variant='outline'
                            size='sm'
                            className='h-7 px-2 text-xs'
                            disabled={busy}
                            onClick={() => testChannel(c)}
                          >
                            {busy ? '…' : '测试'}
                          </Button>
                          <Button
                            variant='outline'
                            size='sm'
                            className='h-7 px-2 text-xs'
                            disabled={busy}
                            onClick={() => toggleStatus(c)}
                          >
                            {enabled ? '停用' : '启用'}
                          </Button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              {!loading && filtered.length === 0 && (
                <tr>
                  <td colSpan={7} className='text-muted-foreground py-10 text-center text-sm'>
                    没有匹配的渠道
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </Card>
      <div className='text-muted-foreground text-xs'>
        共 {filtered.length} 个渠道。支持测试线路、启用/停用；新增与编辑可点「新增渠道」或每条线路的「编辑」。
      </div>

      {form && (
        <div
          className='fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4'
          onClick={() => !savingChannel && setForm(null)}
        >
          <div
            className='bg-background max-h-[90vh] w-full max-w-2xl overflow-auto rounded-xl border p-5 shadow-lg'
            onClick={(e) => e.stopPropagation()}
          >
            <div className='text-base font-semibold'>
              {form.id ? `编辑渠道 #${form.id}` : '新增渠道'}
            </div>
            <div className='text-muted-foreground mt-1 text-xs'>
              常用 OpenAI 兼容渠道可直接在这里配置；更复杂的插件、映射、代理等参数沿用后端默认值。
            </div>
            <div className='mt-4 grid gap-3 sm:grid-cols-2'>
              <div>
                <label className='text-muted-foreground mb-1 block text-xs'>渠道名称</label>
                <Input
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  className='h-9'
                />
              </div>
              <div>
                <label className='text-muted-foreground mb-1 block text-xs'>渠道类型</label>
                <select
                  value={form.type}
                  onChange={(e) => setForm({ ...form, type: e.target.value })}
                  className='bg-background h-9 w-full rounded-md border px-2 text-xs'
                >
                  <option value='1'>OpenAI / 兼容</option>
                  <option value='8'>Custom</option>
                  <option value='14'>Anthropic</option>
                  <option value='24'>Gemini</option>
                  <option value='20'>OpenRouter</option>
                  <option value='41'>Vertex AI</option>
                  <option value='43'>DeepSeek</option>
                  <option value='57'>ChatGPT Subscription (Codex)</option>
                  <option value='58'>Advanced Custom</option>
                  <option value='60'>New API</option>
                  <option value='62'>vLLM</option>
                  <option value='63'>SGLang</option>
                </select>
              </div>
              <div className='sm:col-span-2'>
                <label className='text-muted-foreground mb-1 block text-xs'>
                  Base URL
                </label>
                <Input
                  value={form.base_url}
                  onChange={(e) => setForm({ ...form, base_url: e.target.value })}
                  placeholder='例如 https://api.example.com'
                  className='h-9'
                />
              </div>
              <div className='sm:col-span-2'>
                <label className='text-muted-foreground mb-1 block text-xs'>
                  密钥（{form.id ? '留空表示不修改' : '必填'}）
                </label>
                <Input
                  type='password'
                  value={form.key}
                  onChange={(e) => setForm({ ...form, key: e.target.value })}
                  placeholder={form.id ? '不换密钥就留空' : 'sk-...'}
                  className='h-9 font-mono text-xs'
                />
              </div>
              <div className='sm:col-span-2'>
                <label className='text-muted-foreground mb-1 block text-xs'>
                  模型列表（逗号或换行分隔）
                </label>
                <textarea
                  value={form.models}
                  onChange={(e) => setForm({ ...form, models: e.target.value })}
                  rows={3}
                  className='bg-background w-full rounded-md border px-2.5 py-2 font-mono text-xs'
                />
              </div>
              <div className='sm:col-span-2'>
                <label className='text-muted-foreground mb-1 block text-xs'>分组</label>
                <Input
                  value={form.group}
                  onChange={(e) => setForm({ ...form, group: e.target.value })}
                  className='h-9 font-mono text-xs'
                />
              </div>
              <div>
                <label className='text-muted-foreground mb-1 block text-xs'>优先级</label>
                <Input
                  type='number'
                  value={form.priority}
                  onChange={(e) => setForm({ ...form, priority: e.target.value })}
                  className='h-9'
                />
              </div>
              <div>
                <label className='text-muted-foreground mb-1 block text-xs'>权重</label>
                <Input
                  type='number'
                  value={form.weight}
                  onChange={(e) => setForm({ ...form, weight: e.target.value })}
                  className='h-9'
                />
              </div>
              <div className='sm:col-span-2'>
                <label className='text-muted-foreground mb-1 block text-xs'>标签（如 express / 兜底）</label>
                <Input
                  value={form.tag}
                  onChange={(e) => setForm({ ...form, tag: e.target.value })}
                  className='h-9'
                />
              </div>
            </div>
            <div className='mt-5 flex justify-end gap-2'>
              <Button
                variant='outline'
                size='sm'
                disabled={savingChannel}
                onClick={() => setForm(null)}
              >
                取消
              </Button>
              <Button size='sm' disabled={savingChannel} onClick={saveChannel}>
                {savingChannel ? '保存中…' : '保存渠道'}
              </Button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Users
// ---------------------------------------------------------------------------
function UsersTab() {
  const [items, setItems] = useState<any[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [keyword, setKeyword] = useState('')
  const [loading, setLoading] = useState(true)
  const [busyId, setBusyId] = useState<number | null>(null)
  const [quotaTarget, setQuotaTarget] = useState<any | null>(null)
  const [quotaMode, setQuotaMode] = useState<'add' | 'subtract' | 'override'>('add')
  const [quotaAmount, setQuotaAmount] = useState('')
  const [savingQuota, setSavingQuota] = useState(false)
  const pageSize = 30

  const load = useCallback(
    async (p = page, kw = keyword) => {
      setLoading(true)
      try {
        const res = await api.get('/api/user/search', {
          params: { keyword: kw.trim(), p, page_size: pageSize },
        })
        const data = unwrap(res)
        setItems(Array.isArray(data?.items) ? data.items : [])
        setTotal(Number(data?.total) || 0)
      } catch (e) {
        toast.error('加载用户失败：' + errMsg(e))
      } finally {
        setLoading(false)
      }
    },
    [page, keyword]
  )

  useEffect(() => {
    load(page, keyword)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page])

  const search = () => {
    setPage(1)
    load(1, keyword)
  }

  const toggleUser = async (u: any) => {
    const disabling = Number(u.status) === 1
    if (
      !window.confirm(
        `${disabling ? '禁用' : '启用'}用户「${u.username}」？${disabling ? '禁用后该用户无法登录和调用。' : ''}`
      )
    )
      return
    setBusyId(u.id)
    try {
      const res = await api.post('/api/user/manage', {
        id: u.id,
        action: disabling ? 'disable' : 'enable',
      })
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '操作失败')
      toast.success(disabling ? '已禁用' : '已启用')
      await load(page, keyword)
    } catch (e) {
      toast.error(errMsg(e))
    } finally {
      setBusyId(null)
    }
  }

  const submitQuota = async () => {
    if (!quotaTarget) return
    const amount = Number(quotaAmount)
    if (!Number.isFinite(amount) || amount < 0 || (quotaMode !== 'override' && amount <= 0) || (quotaMode === 'override' && amount < 0)) {
      toast.error('请输入正确的金额')
      return
    }
    const value = parseQuotaFromDollars(amount)
    if (quotaMode !== 'override' && value <= 0) {
      toast.error('金额太小，换算后额度为 0')
      return
    }
    setSavingQuota(true)
    try {
      const res = await api.post('/api/user/manage', {
        id: quotaTarget.id,
        action: 'add_quota',
        mode: quotaMode,
        value: Math.abs(value),
      })
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '调整失败')
      toast.success(
        `已${quotaMode === 'add' ? '增加' : quotaMode === 'subtract' ? '扣除' : '设置'} ${quotaTarget.username} 的额度`
      )
      setQuotaTarget(null)
      setQuotaAmount('')
      setQuotaMode('add')
      await load(page, keyword)
    } catch (e) {
      toast.error(errMsg(e))
    } finally {
      setSavingQuota(false)
    }
  }

  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const previewQuota =
    quotaMode === 'override'
      ? parseQuotaFromDollars(Number(quotaAmount) || 0)
      : parseQuotaFromDollars(Number(quotaAmount) || 0)

  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex w-full gap-2 sm:max-w-md'>
          <Input
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && search()}
            placeholder='搜索用户名 / 邮箱 / ID…'
            className='h-9'
          />
          <Button size='sm' className='h-9' onClick={search}>
            搜索
          </Button>
        </div>
        <div className='flex items-center gap-2'>
          <Button variant='outline' size='sm' onClick={() => load(page, keyword)} disabled={loading}>
            刷新
          </Button>

        </div>
      </div>

      <Card className='gap-0 overflow-hidden py-0'>
        <div className='overflow-auto'>
          <table className='w-full text-sm'>
            <thead className='text-muted-foreground bg-muted/30 text-left text-xs'>
              <tr>
                <th className='px-3 py-2.5 font-medium'>用户</th>
                <th className='px-3 py-2.5 font-medium'>分组</th>
                <th className='px-3 py-2.5 text-right font-medium'>余额</th>
                <th className='px-3 py-2.5 text-right font-medium'>累计消费</th>
                <th className='px-3 py-2.5 text-right font-medium'>请求数</th>
                <th className='px-3 py-2.5 font-medium'>状态</th>
                <th className='px-3 py-2.5 text-right font-medium'>操作</th>
              </tr>
            </thead>
            <tbody>
              {loading && (
                <tr>
                  <td colSpan={7} className='text-muted-foreground py-10 text-center text-sm'>
                    加载中…
                  </td>
                </tr>
              )}
              {!loading &&
                items.map((u) => {
                  const enabled = Number(u.status) === 1
                  const roleLabel =
                    Number(u.role) >= 100
                      ? '超级管理员'
                      : Number(u.role) >= 10
                        ? '管理员'
                        : ''
                  return (
                    <tr key={u.id} className='border-t align-top'>
                      <td className='px-3 py-2.5'>
                        <div className='flex flex-wrap items-center gap-1.5'>
                          <span className='text-xs font-medium'>{u.username}</span>
                          {roleLabel ? (
                            <span className='bg-primary/10 text-primary rounded px-1.5 py-0.5 text-[10px]'>
                              {roleLabel}
                            </span>
                          ) : null}
                        </div>
                        <div className='text-muted-foreground mt-0.5 text-[11px]'>
                          #{u.id} · {u.email || u.display_name || '未填邮箱'}
                        </div>
                      </td>
                      <td className='text-muted-foreground px-3 py-2.5 text-xs'>
                        {u.group || '—'}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {formatQuota(Number(u.quota) || 0)}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {formatQuota(Number(u.used_quota) || 0)}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {Number(u.request_count || 0).toLocaleString()}
                      </td>
                      <td className='px-3 py-2.5'>
                        <StatusPill ok={enabled} okText='正常' badText='禁用' />
                      </td>
                      <td className='px-3 py-2.5'>
                        <div className='flex flex-wrap justify-end gap-1.5'>
                          <Button
                            variant='outline'
                            size='sm'
                            className='h-7 px-2 text-xs'
                            onClick={() => {
                              setQuotaTarget(u)
                              setQuotaMode('add')
                              setQuotaAmount('')
                            }}
                          >
                            调额
                          </Button>
                          {Number(u.role) < ROLE.ADMIN ? (
                            <Button
                              variant='outline'
                              size='sm'
                              className='h-7 px-2 text-xs'
                              disabled={busyId === u.id}
                              onClick={() => toggleUser(u)}
                            >
                              {enabled ? '禁用' : '启用'}
                            </Button>
                          ) : null}
                        </div>
                      </td>
                    </tr>
                  )
                })}
              {!loading && items.length === 0 && (
                <tr>
                  <td colSpan={7} className='text-muted-foreground py-10 text-center text-sm'>
                    没有匹配的用户
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </Card>

      <div className='flex items-center justify-between text-xs'>
        <span className='text-muted-foreground'>
          共 {total} 个用户 · 第 {page}/{totalPages} 页
        </span>
        <div className='flex gap-2'>
          <Button
            variant='outline'
            size='sm'
            className='h-8'
            disabled={page <= 1}
            onClick={() => setPage((p) => Math.max(1, p - 1))}
          >
            上一页
          </Button>
          <Button
            variant='outline'
            size='sm'
            className='h-8'
            disabled={page >= totalPages}
            onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
          >
            下一页
          </Button>
        </div>
      </div>

      {quotaTarget && (
        <div
          className='fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4'
          onClick={() => !savingQuota && setQuotaTarget(null)}
        >
          <div
            className='bg-background w-full max-w-md rounded-xl border p-5 shadow-lg'
            onClick={(e) => e.stopPropagation()}
          >
            <div className='text-base font-semibold'>
              调整额度 · {quotaTarget.username}
            </div>
            <div className='text-muted-foreground mt-1 text-xs'>
              当前余额 {formatQuota(Number(quotaTarget.quota) || 0)}；金额按站内额度换算。
            </div>
            <div className='mt-4 space-y-3'>
              <div className='grid grid-cols-3 gap-2'>
                {(
                  [
                    ['add', '增加'],
                    ['subtract', '扣除'],
                    ['override', '设为'],
                  ] as const
                ).map(([mode, label]) => (
                  <button
                    key={mode}
                    type='button'
                    onClick={() => setQuotaMode(mode)}
                    className={`rounded-md border px-3 py-2 text-sm ${
                      quotaMode === mode
                        ? 'bg-foreground text-background border-foreground'
                        : 'hover:bg-muted'
                    }`}
                  >
                    {label}
                  </button>
                ))}
              </div>
              <div>
                <label className='text-muted-foreground mb-1.5 block text-xs'>
                  {quotaMode === 'override' ? '设为余额（元）' : '调整金额（元）'}
                </label>
                <Input
                  type='number'
                  min={0}
                  step='0.01'
                  value={quotaAmount}
                  onChange={(e) => setQuotaAmount(e.target.value)}
                  placeholder='例如 20'
                  className='h-9'
                />
                <div className='text-muted-foreground mt-1 text-xs'>
                  换算后约 {formatQuota(previewQuota)} 额度
                </div>
              </div>
            </div>
            <div className='mt-5 flex justify-end gap-2'>
              <Button
                variant='outline'
                size='sm'
                disabled={savingQuota}
                onClick={() => setQuotaTarget(null)}
              >
                取消
              </Button>
              <Button size='sm' disabled={savingQuota} onClick={submitQuota}>
                {savingQuota ? '保存中…' : '确认调整'}
              </Button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Card codes
// ---------------------------------------------------------------------------
function CardsTab() {
  const [items, setItems] = useState<any[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [keyword, setKeyword] = useState('')
  const [status, setStatus] = useState('')
  const [loading, setLoading] = useState(true)
  const [name, setName] = useState('')
  const [price, setPrice] = useState('10')
  const [count, setCount] = useState('1')
  const [days, setDays] = useState('0')
  const [creating, setCreating] = useState(false)
  const [busy, setBusy] = useState<number | null>(null)
  const [lastKeys, setLastKeys] = useState<string[]>([])
  const pageSize = 20

  const load = useCallback(async (p: number, kw: string, st: string) => {
    setLoading(true)
    try {
      const res = await api.get('/api/redemption/search', {
        params: { keyword: kw.trim(), status: st, p, page_size: pageSize },
      })
      const data = unwrap(res)
      setItems(Array.isArray(data?.items) ? data.items : [])
      setTotal(Number(data?.total) || 0)
    } catch (e) {
      toast.error('加载卡密失败：' + errMsg(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load(page, keyword, status)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, status])

  const search = () => {
    setPage(1)
    load(1, keyword, status)
  }

  const copyText = async (text: string, label = '已复制') => {
    try {
      await navigator.clipboard.writeText(text)
      toast.success(label)
    } catch {
      toast.error('复制失败，请手动选择复制')
    }
  }

  const createCards = async () => {
    const n = Number(count)
    const amount = Number(price)
    if (name.trim().length < 1 || name.trim().length > 20) {
      toast.error('卡密名称需为 1–20 个字')
      return
    }
    if (!Number.isFinite(amount) || amount <= 0) {
      toast.error('请输入正确的面额')
      return
    }
    if (!Number.isInteger(n) || n < 1 || n > 100) {
      toast.error('数量需为 1–100 的整数')
      return
    }
    const d = Math.max(0, Math.floor(Number(days) || 0))
    const quota = parseQuotaFromDollars(amount)
    if (quota <= 0) {
      toast.error('面额太小')
      return
    }
    setCreating(true)
    try {
      const res = await api.post('/api/redemption/', {
        name: name.trim(),
        quota,
        count: n,
        expired_time: d > 0 ? Math.floor(Date.now() / 1000) + d * 86400 : 0,
      })
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '生成失败')
      const keys: string[] = Array.isArray(body?.data) ? body.data : []
      setLastKeys(keys)
      toast.success(`已生成 ${keys.length || n} 张卡密`)
      setName('')
      setPage(1)
      await load(1, keyword, status)
    } catch (e) {
      toast.error('生成卡密失败：' + errMsg(e))
    } finally {
      setCreating(false)
    }
  }

  const updateStatus = async (item: any, next: number) => {
    setBusy(item.id)
    try {
      const res = await api.put('/api/redemption/?status_only=true', {
        id: item.id,
        status: next,
      })
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '操作失败')
      toast.success(next === 1 ? '已启用' : '已停用')
      await load(page, keyword, status)
    } catch (e) {
      toast.error(errMsg(e))
    } finally {
      setBusy(null)
    }
  }

  const removeCard = async (item: any) => {
    if (!window.confirm(`删除卡密「${item.name}」？此操作不可恢复。`)) return
    setBusy(item.id)
    try {
      const res = await api.delete(`/api/redemption/${item.id}/`)
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '删除失败')
      toast.success('已删除')
      await load(page, keyword, status)
    } catch (e) {
      toast.error(errMsg(e))
    } finally {
      setBusy(null)
    }
  }

  const statusText = (s: number) =>
    s === 1 ? '未使用' : s === 2 ? '停用' : s === 3 ? '已兑换' : String(s)

  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  return (
    <div className='space-y-4'>
      <Card className='gap-0 overflow-hidden py-0'>
        <div className='border-b px-4 py-3'>
          <div className='text-sm font-semibold'>生成卡密</div>
          <div className='text-muted-foreground mt-0.5 text-xs'>
            卡密走第三方发卡平台售卖，买家在钱包「兑换卡密」入账；生成后建议立即复制保存。
          </div>
        </div>
        <div className='grid gap-3 p-4 sm:grid-cols-2 lg:grid-cols-5'>
          <div>
            <label className='text-muted-foreground mb-1 block text-xs'>名称（1–20 字）</label>
            <Input
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder='例如 算力包 10 元'
              className='h-9'
            />
          </div>
          <div>
            <label className='text-muted-foreground mb-1 block text-xs'>面额（元）</label>
            <Input
              type='number'
              min={0.01}
              step='0.01'
              value={price}
              onChange={(e) => setPrice(e.target.value)}
              className='h-9'
            />
          </div>
          <div>
            <label className='text-muted-foreground mb-1 block text-xs'>数量（1–100）</label>
            <Input
              type='number'
              min={1}
              max={100}
              value={count}
              onChange={(e) => setCount(e.target.value)}
              className='h-9'
            />
          </div>
          <div>
            <label className='text-muted-foreground mb-1 block text-xs'>有效期（天，0 为永久）</label>
            <Input
              type='number'
              min={0}
              value={days}
              onChange={(e) => setDays(e.target.value)}
              className='h-9'
            />
          </div>
          <div className='flex items-end'>
            <Button className='h-9 w-full' disabled={creating} onClick={createCards}>
              {creating ? '生成中…' : '生成卡密'}
            </Button>
          </div>
        </div>
        {lastKeys.length > 0 && (
          <div className='border-t bg-emerald-500/5 p-4'>
            <div className='mb-2 flex items-center justify-between gap-2'>
              <span className='text-sm font-medium'>本次生成的卡密（{lastKeys.length}）</span>
              <Button
                variant='outline'
                size='sm'
                className='h-7 text-xs'
                onClick={() => copyText(lastKeys.join('\n'), '已复制全部卡密')}
              >
                复制全部
              </Button>
            </div>
            <pre className='bg-background max-h-40 overflow-auto rounded-md border p-2 font-mono text-[11px] leading-relaxed'>
              {lastKeys.join('\n')}
            </pre>
          </div>
        )}
      </Card>

      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex w-full gap-2 sm:max-w-md'>
          <Input
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && search()}
            placeholder='搜索卡密名称 / ID…'
            className='h-9'
          />
          <select
            value={status}
            onChange={(e) => setStatus(e.target.value)}
            className='bg-background h-9 rounded-md border px-2 text-xs'
          >
            <option value=''>全部状态</option>
            <option value='1'>未使用</option>
            <option value='2'>已停用</option>
            <option value='3'>已兑换</option>
            <option value='expired'>已过期</option>
          </select>
          <Button size='sm' className='h-9' onClick={search}>
            筛选
          </Button>
        </div>

      </div>

      <Card className='gap-0 overflow-hidden py-0'>
        <div className='overflow-auto'>
          <table className='w-full text-sm'>
            <thead className='text-muted-foreground bg-muted/30 text-left text-xs'>
              <tr>
                <th className='px-3 py-2.5 font-medium'>名称 / 卡密</th>
                <th className='px-3 py-2.5 text-right font-medium'>面额</th>
                <th className='px-3 py-2.5 font-medium'>状态</th>
                <th className='px-3 py-2.5 text-right font-medium'>创建时间</th>
                <th className='px-3 py-2.5 text-right font-medium'>操作</th>
              </tr>
            </thead>
            <tbody>
              {loading && (
                <tr>
                  <td colSpan={5} className='text-muted-foreground py-10 text-center text-sm'>
                    加载中…
                  </td>
                </tr>
              )}
              {!loading &&
                items.map((r) => (
                  <tr key={r.id} className='border-t align-top'>
                    <td className='px-3 py-2.5'>
                      <div className='text-xs font-medium'>
                        {r.name}{' '}
                        <span className='text-muted-foreground font-normal'>#{r.id}</span>
                      </div>
                      <button
                        type='button'
                        onClick={() => copyText(r.key)}
                        className='text-muted-foreground hover:text-foreground mt-0.5 block max-w-[260px] truncate text-left font-mono text-[11px]'
                        title='点击复制完整卡密'
                      >
                        {r.key}
                      </button>
                      {r.redeemed_time ? (
                        <div className='text-muted-foreground mt-0.5 text-[10px]'>
                          兑换于 {fmtTime(r.redeemed_time)}
                          {r.used_user_id ? ` · 用户 #${r.used_user_id}` : ''}
                        </div>
                      ) : null}
                    </td>
                    <td className='px-3 py-2.5 text-right font-mono text-xs'>
                      {formatQuota(Number(r.quota) || 0)}
                    </td>
                    <td className='px-3 py-2.5'>
                      <span
                        className={`inline-flex rounded-full px-2 py-0.5 text-[11px] font-medium ${
                          r.status === 1
                            ? 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'
                            : r.status === 3
                              ? 'bg-blue-500/10 text-blue-600 dark:text-blue-400'
                              : 'bg-muted text-muted-foreground'
                        }`}
                      >
                        {statusText(r.status)}
                      </span>
                    </td>
                    <td className='text-muted-foreground px-3 py-2.5 text-right text-xs whitespace-nowrap'>
                      {fmtTime(r.created_time)}
                    </td>
                    <td className='px-3 py-2.5'>
                      <div className='flex flex-wrap justify-end gap-1.5'>
                        <Button
                          variant='outline'
                          size='sm'
                          className='h-7 px-2 text-xs'
                          onClick={() => copyText(r.key)}
                        >
                          复制
                        </Button>
                        {r.status === 1 && (
                          <Button
                            variant='outline'
                            size='sm'
                            className='h-7 px-2 text-xs'
                            disabled={busy === r.id}
                            onClick={() => updateStatus(r, 2)}
                          >
                            停用
                          </Button>
                        )}
                        {r.status === 2 && (
                          <Button
                            variant='outline'
                            size='sm'
                            className='h-7 px-2 text-xs'
                            disabled={busy === r.id}
                            onClick={() => updateStatus(r, 1)}
                          >
                            启用
                          </Button>
                        )}
                        <Button
                          variant='outline'
                          size='sm'
                          className='h-7 px-2 text-xs text-red-600'
                          disabled={busy === r.id}
                          onClick={() => removeCard(r)}
                        >
                          删除
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
              {!loading && items.length === 0 && (
                <tr>
                  <td colSpan={5} className='text-muted-foreground py-10 text-center text-sm'>
                    没有匹配的卡密
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </Card>

      <div className='flex items-center justify-between text-xs'>
        <span className='text-muted-foreground'>
          共 {total} 张卡密 · 第 {page}/{totalPages} 页
        </span>
        <div className='flex gap-2'>
          <Button
            variant='outline'
            size='sm'
            className='h-8'
            disabled={page <= 1}
            onClick={() => setPage((p) => Math.max(1, p - 1))}
          >
            上一页
          </Button>
          <Button
            variant='outline'
            size='sm'
            className='h-8'
            disabled={page >= totalPages}
            onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
          >
            下一页
          </Button>
        </div>
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Models (read-only overview + links to legacy metadata editor)
// ---------------------------------------------------------------------------
function ModelsTab() {
  const [items, setItems] = useState<any[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [q, setQ] = useState('')
  const [appliedQ, setAppliedQ] = useState('')
  const [loading, setLoading] = useState(true)
  const [editing, setEditing] = useState<any | null>(null)
  const [saving, setSaving] = useState(false)
  const [busyId, setBusyId] = useState<number | null>(null)
  const pageSize = 40

  const load = useCallback(async (p: number, kw: string) => {
    setLoading(true)
    try {
      const res = await api.get('/api/models/search', {
        params: { p, page_size: pageSize, keyword: kw.trim() },
      })
      const data = unwrap(res)
      setItems(Array.isArray(data?.items) ? data.items : [])
      setTotal(Number(data?.total) || 0)
    } catch (e) {
      toast.error('加载模型列表失败：' + errMsg(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load(page, appliedQ)
  }, [page, appliedQ, load])

  const search = () => {
    setPage(1)
    setAppliedQ(q)
  }

  const openEdit = (m: any) => {
    setEditing({
      ...m,
      description: m.description || '',
      icon: m.icon || '',
      tags: m.tags || '',
    })
  }

  const saveModel = async () => {
    if (!editing) return
    if (!String(editing.model_name || '').trim()) {
      toast.error('模型名不能为空')
      return
    }
    setSaving(true)
    try {
      const payload = {
        ...editing,
        description: String(editing.description || ''),
        icon: String(editing.icon || ''),
        tags: String(editing.tags || ''),
      }
      const res = await api.put('/api/models/', payload)
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '保存失败')
      toast.success('模型已更新')
      setEditing(null)
      await load(page, appliedQ)
    } catch (e) {
      toast.error('保存模型失败：' + errMsg(e))
    } finally {
      setSaving(false)
    }
  }

  const toggleStatus = async (m: any) => {
    const next = Number(m.status) === 1 ? 0 : 1
    if (
      !window.confirm(
        `${next === 1 ? '上架' : '下架'}模型「${m.model_name}」？${next === 0 ? '下架后模型广场不再展示。' : ''}`
      )
    )
      return
    setBusyId(m.id)
    try {
      const res = await api.put('/api/models/?status_only=true', {
        id: m.id,
        status: next,
      })
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '操作失败')
      toast.success(next === 1 ? '已上架' : '已下架')
      await load(page, appliedQ)
    } catch (e) {
      toast.error(errMsg(e))
    } finally {
      setBusyId(null)
    }
  }

  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex w-full gap-2 sm:max-w-md'>
          <Input
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && search()}
            placeholder='搜索在售模型 / 厂商 / 标签…'
            className='h-9'
          />
          <Button size='sm' className='h-9' onClick={search}>
            搜索
          </Button>
        </div>
        <div className='flex flex-wrap items-center gap-2'>
          <Button
            variant='outline'
            size='sm'
            onClick={() => load(page, appliedQ)}
            disabled={loading}
          >
            刷新
          </Button>
          <a
            href='/models'
            className='hover:bg-muted inline-flex h-9 items-center rounded-md border px-3 text-xs font-medium'
          >
            打开模型广场 →
          </a>
        </div>
      </div>

      <Card className='gap-0 overflow-hidden py-0'>
        <div className='overflow-auto'>
          <table className='w-full text-sm'>
            <thead className='text-muted-foreground bg-muted/30 text-left text-xs'>
              <tr>
                <th className='px-3 py-2.5 font-medium'>模型</th>
                <th className='px-3 py-2.5 font-medium'>状态</th>
                <th className='px-3 py-2.5 font-medium'>定价与说明</th>
                <th className='px-3 py-2.5 font-medium'>标签</th>
                <th className='px-3 py-2.5 text-right font-medium'>可用分组</th>
                <th className='px-3 py-2.5 text-right font-medium'>操作</th>
              </tr>
            </thead>
            <tbody>
              {loading && (
                <tr>
                  <td colSpan={6} className='text-muted-foreground py-10 text-center text-sm'>
                    加载中…
                  </td>
                </tr>
              )}
              {!loading &&
                items.map((m) => {
                  const enabled = Number(m.status) === 1
                  const busy = busyId === m.id
                  return (
                    <tr key={m.id} className='border-t align-top'>
                      <td className='max-w-[220px] px-3 py-2.5'>
                        <a
                          href={`/models/${encodeURIComponent(m.model_name)}`}
                          className='block truncate font-mono text-xs font-medium hover:underline'
                          title={m.model_name}
                        >
                          {m.model_name}
                        </a>
                        <div className='text-muted-foreground mt-0.5 text-[10px]'>
                          #{m.id} · {m.icon || '—'}
                        </div>
                      </td>
                      <td className='px-3 py-2.5'>
                        <StatusPill
                          ok={enabled}
                          okText='上架'
                          badText={m.square_state === 'hidden' ? '隐藏' : '下架'}
                        />
                      </td>
                      <td className='text-muted-foreground max-w-[420px] px-3 py-2.5 text-xs leading-relaxed'>
                        {m.description || '—'}
                      </td>
                      <td className='text-muted-foreground px-3 py-2.5 text-xs'>
                        {m.tags || '—'}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {Array.isArray(m.enable_groups) ? m.enable_groups.length : '—'}
                      </td>
                      <td className='px-3 py-2.5'>
                        <div className='flex flex-wrap justify-end gap-1.5'>
                          <Button
                            variant='outline'
                            size='sm'
                            className='h-7 px-2 text-xs'
                            onClick={() => openEdit(m)}
                          >
                            编辑
                          </Button>
                          <Button
                            variant='outline'
                            size='sm'
                            className='h-7 px-2 text-xs'
                            disabled={busy}
                            onClick={() => toggleStatus(m)}
                          >
                            {enabled ? '下架' : '上架'}
                          </Button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              {!loading && items.length === 0 && (
                <tr>
                  <td colSpan={6} className='text-muted-foreground py-10 text-center text-sm'>
                    没有匹配的模型
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </Card>

      <div className='flex items-center justify-between text-xs'>
        <span className='text-muted-foreground'>
          共 {total} 个模型 · 第 {page}/{totalPages} 页
        </span>
        <div className='flex gap-2'>
          <Button
            variant='outline'
            size='sm'
            className='h-8'
            disabled={page <= 1}
            onClick={() => setPage((p) => Math.max(1, p - 1))}
          >
            上一页
          </Button>
          <Button
            variant='outline'
            size='sm'
            className='h-8'
            disabled={page >= totalPages}
            onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
          >
            下一页
          </Button>
        </div>
      </div>

      {editing && (
        <div
          className='fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4'
          onClick={() => !saving && setEditing(null)}
        >
          <div
            className='bg-background max-h-[90vh] w-full max-w-lg overflow-auto rounded-xl border p-5 shadow-lg'
            onClick={(e) => e.stopPropagation()}
          >
            <div className='text-base font-semibold'>编辑模型元数据</div>
            <div className='text-muted-foreground mt-1 font-mono text-xs'>
              {editing.model_name} · #{editing.id}
            </div>
            <div className='mt-4 space-y-3'>
              <div>
                <label className='text-muted-foreground mb-1 block text-xs'>
                  展示说明（模型广场上的定价与说明）
                </label>
                <textarea
                  value={editing.description || ''}
                  onChange={(e) =>
                    setEditing({ ...editing, description: e.target.value })
                  }
                  rows={3}
                  className='bg-background w-full rounded-md border px-2.5 py-2 text-xs leading-relaxed'
                />
              </div>
              <div className='grid grid-cols-2 gap-3'>
                <div>
                  <label className='text-muted-foreground mb-1 block text-xs'>厂商 / 图标标识</label>
                  <Input
                    value={editing.icon || ''}
                    onChange={(e) => setEditing({ ...editing, icon: e.target.value })}
                    className='h-9 text-xs'
                  />
                </div>
                <div>
                  <label className='text-muted-foreground mb-1 block text-xs'>标签（逗号分隔）</label>
                  <Input
                    value={editing.tags || ''}
                    onChange={(e) => setEditing({ ...editing, tags: e.target.value })}
                    className='h-9 text-xs'
                  />
                </div>
              </div>
              <div className='text-muted-foreground text-xs leading-relaxed'>
                模型停用/下架请用列表里的「下架」按钮；模型名、绑定渠道和价格由模型配置与价格配置维护，这里只改展示说明。
              </div>
            </div>
            <div className='mt-5 flex justify-end gap-2'>
              <Button
                variant='outline'
                size='sm'
                disabled={saving}
                onClick={() => setEditing(null)}
              >
                取消
              </Button>
              <Button size='sm' disabled={saving} onClick={saveModel}>
                {saving ? '保存中…' : '保存模型'}
              </Button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Logs (usage + audit)
// ---------------------------------------------------------------------------
function LogsTab() {
  const [view, setView] = useState<'usage' | 'audit'>('usage')
  const [page, setPage] = useState(1)
  const [items, setItems] = useState<any[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const pageSize = 25

  const load = useCallback(async (p: number, v: 'usage' | 'audit') => {
    setLoading(true)
    try {
      const url = v === 'usage' ? '/api/log/' : '/api/audit/'
      const res = await api.get(url, { params: { p, page_size: pageSize } })
      const data = unwrap(res)
      setItems(Array.isArray(data?.items) ? data.items : [])
      setTotal(Number(data?.total) || 0)
    } catch (e) {
      toast.error('加载日志失败：' + errMsg(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load(page, view)
  }, [page, view, load])

  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex gap-1 rounded-lg border p-1'>
          {(
            [
              ['usage', '调用日志'],
              ['audit', '操作审计'],
            ] as const
          ).map(([v, label]) => (
            <button
              key={v}
              type='button'
              onClick={() => {
                setView(v)
                setPage(1)
              }}
              className={`rounded-md px-3 py-1.5 text-xs font-medium ${
                view === v
                  ? 'bg-foreground text-background'
                  : 'text-muted-foreground hover:bg-muted'
              }`}
            >
              {label}
            </button>
          ))}
        </div>
        <Button
          variant='outline'
          size='sm'
          onClick={() => load(page, view)}
          disabled={loading}
        >
          刷新
        </Button>
      </div>

      <Card className='gap-0 overflow-hidden py-0'>
        <div className='overflow-auto'>
          {view === 'usage' ? (
            <table className='w-full text-sm'>
              <thead className='text-muted-foreground bg-muted/30 text-left text-xs'>
                <tr>
                  <th className='px-3 py-2.5 font-medium'>时间</th>
                  <th className='px-3 py-2.5 font-medium'>用户</th>
                  <th className='px-3 py-2.5 font-medium'>模型</th>
                  <th className='px-3 py-2.5 text-right font-medium'>输入</th>
                  <th className='px-3 py-2.5 text-right font-medium'>输出</th>
                  <th className='px-3 py-2.5 text-right font-medium'>花费</th>
                  <th className='px-3 py-2.5 text-right font-medium'>耗时</th>
                </tr>
              </thead>
              <tbody>
                {loading && (
                  <tr>
                    <td colSpan={7} className='text-muted-foreground py-10 text-center text-sm'>
                      加载中…
                    </td>
                  </tr>
                )}
                {!loading &&
                  items.map((r, i) => (
                    <tr key={r.id || i} className='border-t align-top'>
                      <td className='text-muted-foreground px-3 py-2.5 text-xs whitespace-nowrap'>
                        {fmtTime(r.created_at)}
                      </td>
                      <td className='px-3 py-2.5 text-xs font-medium'>
                        {r.username || `#${r.user_id}`}
                      </td>
                      <td className='max-w-[220px] truncate px-3 py-2.5 font-mono text-xs' title={r.model_name}>
                        {r.model_name || '—'}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {r.prompt_tokens ?? 0}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {r.completion_tokens ?? 0}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {formatQuota(Number(r.quota) || 0)}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {r.use_time ? `${r.use_time}s` : '—'}
                      </td>
                    </tr>
                  ))}
                {!loading && items.length === 0 && (
                  <tr>
                    <td colSpan={7} className='text-muted-foreground py-10 text-center text-sm'>
                      暂无调用日志
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          ) : (
            <table className='w-full text-sm'>
              <thead className='text-muted-foreground bg-muted/30 text-left text-xs'>
                <tr>
                  <th className='px-3 py-2.5 font-medium'>时间</th>
                  <th className='px-3 py-2.5 font-medium'>操作者</th>
                  <th className='px-3 py-2.5 font-medium'>动作</th>
                  <th className='px-3 py-2.5 font-medium'>内容</th>
                  <th className='px-3 py-2.5 font-medium'>结果</th>
                  <th className='px-3 py-2.5 font-medium'>IP</th>
                </tr>
              </thead>
              <tbody>
                {loading && (
                  <tr>
                    <td colSpan={6} className='text-muted-foreground py-10 text-center text-sm'>
                      加载中…
                    </td>
                  </tr>
                )}
                {!loading &&
                  items.map((r, i) => (
                    <tr key={r.id || i} className='border-t align-top'>
                      <td className='text-muted-foreground px-3 py-2.5 text-xs whitespace-nowrap'>
                        {fmtTime(r.created_at)}
                      </td>
                      <td className='px-3 py-2.5 text-xs font-medium'>
                        {r.username || `#${r.user_id}`}
                      </td>
                      <td className='px-3 py-2.5 font-mono text-[11px]'>
                        {r.action || r.category || '—'}
                      </td>
                      <td className='max-w-[420px] px-3 py-2.5 text-xs leading-relaxed'>
                        {r.content || r.route || '—'}
                      </td>
                      <td className='px-3 py-2.5'>
                        <StatusPill ok={r.success !== false} okText='成功' badText='失败' />
                      </td>
                      <td className='text-muted-foreground px-3 py-2.5 font-mono text-[11px]'>
                        {r.ip || '—'}
                      </td>
                    </tr>
                  ))}
                {!loading && items.length === 0 && (
                  <tr>
                    <td colSpan={6} className='text-muted-foreground py-10 text-center text-sm'>
                      暂无审计日志
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          )}
        </div>
      </Card>

      <div className='flex items-center justify-between text-xs'>
        <span className='text-muted-foreground'>
          共 {total} 条 · 第 {page}/{totalPages} 页
        </span>
        <div className='flex gap-2'>
          <Button
            variant='outline'
            size='sm'
            className='h-8'
            disabled={page <= 1}
            onClick={() => setPage((p) => Math.max(1, p - 1))}
          >
            上一页
          </Button>
          <Button
            variant='outline'
            size='sm'
            className='h-8'
            disabled={page >= totalPages}
            onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
          >
            下一页
          </Button>
        </div>
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Pricing (model / group ratios, preview, backup & rollback; root only)
// ---------------------------------------------------------------------------
type XjPricingChange = {
  field: string
  key: string
  old: number
  new: number
}

type XjPricingBackupMeta = {
  id: string
  createdAt: number
  actor: string
  note: string
  kind: string
  changes?: XjPricingChange[]
}

type XjPricingData = {
  modelRatio: Record<string, number>
  groupRatio: Record<string, number>
  completionRatio: Record<string, number>
  modelPrice: Record<string, number>
  stats: {
    modelCount: number
    groupCount: number
    completionCount: number
    priceCount: number
  }
  backups: XjPricingBackupMeta[]
}

const FIELD_LABELS: Record<string, string> = {
  modelRatio: '模型倍率',
  groupRatio: '分组倍率',
  completionRatio: '补全倍率',
  modelPrice: '按次价格',
}

function parseRatioInput(raw: string): number | null {
  const s = raw.trim()
  if (!s) return null
  const n = Number(s)
  if (!Number.isFinite(n) || n < 0) return null
  return n
}

function fmtRatio(n: number): string {
  if (!Number.isFinite(n)) return '—'
  return Number.isInteger(n) ? String(n) : String(Number(n.toFixed(6)))
}

function PricingTab() {
  const [data, setData] = useState<XjPricingData | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [rolling, setRolling] = useState('')
  const [modelDraft, setModelDraft] = useState<Record<string, string>>({})
  const [groupDraft, setGroupDraft] = useState<Record<string, string>>({})
  const [modelQuery, setModelQuery] = useState('')
  const [modelLimit, setModelLimit] = useState(120)
  const [onlyDirty, setOnlyDirty] = useState(false)
  const [note, setNote] = useState('')

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get('/api/xj/admin/pricing')
      const d = unwrap(res) as XjPricingData
      if (!d || !d.modelRatio || !d.groupRatio) throw new Error('价格数据格式异常')
      setData(d)
    } catch (e) {
      toast.error('读取价格失败：' + errMsg(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    load()
  }, [load])

  const modelChanges = useMemo<XjPricingChange[]>(() => {
    if (!data) return []
    const out: XjPricingChange[] = []
    for (const [key, raw] of Object.entries(modelDraft)) {
      const oldV = data.modelRatio[key]
      if (oldV == null) continue
      const n = parseRatioInput(raw)
      if (n == null) continue
      if (Math.abs(n - oldV) > 1e-12) out.push({ field: 'modelRatio', key, old: oldV, new: n })
    }
    return out.sort((a, b) => a.key.localeCompare(b.key))
  }, [data, modelDraft])

  const groupChanges = useMemo<XjPricingChange[]>(() => {
    if (!data) return []
    const out: XjPricingChange[] = []
    for (const [key, raw] of Object.entries(groupDraft)) {
      const oldV = data.groupRatio[key]
      if (oldV == null) continue
      const n = parseRatioInput(raw)
      if (n == null) continue
      if (Math.abs(n - oldV) > 1e-12) out.push({ field: 'groupRatio', key, old: oldV, new: n })
    }
    return out.sort((a, b) => a.key.localeCompare(b.key))
  }, [data, groupDraft])

  const invalidEntries = useMemo(() => {
    const out: string[] = []
    for (const [key, raw] of Object.entries(modelDraft)) {
      if (raw.trim() !== '' && parseRatioInput(raw) == null) out.push(`模型「${key}」`)
    }
    for (const [key, raw] of Object.entries(groupDraft)) {
      if (raw.trim() !== '' && parseRatioInput(raw) == null) out.push(`分组「${key}」`)
    }
    return out
  }, [modelDraft, groupDraft])

  const allChanges = useMemo(() => [...modelChanges, ...groupChanges], [modelChanges, groupChanges])

  const dirtyModelKeys = useMemo(() => new Set(modelChanges.map((c) => c.key)), [modelChanges])
  const dirtyGroupKeys = useMemo(() => new Set(groupChanges.map((c) => c.key)), [groupChanges])

  const filteredModels = useMemo(() => {
    if (!data) return []
    const q = modelQuery.trim().toLowerCase()
    let list = Object.keys(data.modelRatio).sort((a, b) => a.localeCompare(b))
    if (q) list = list.filter((m) => m.toLowerCase().includes(q))
    if (onlyDirty) list = list.filter((m) => dirtyModelKeys.has(m))
    return list
  }, [data, modelQuery, onlyDirty, dirtyModelKeys])

  const visibleModels = useMemo(() => filteredModels.slice(0, modelLimit), [filteredModels, modelLimit])

  const applyChanges = async () => {
    if (!data || allChanges.length === 0) return
    if (invalidEntries.length > 0) {
      toast.error('有无效数值，请先修正：' + invalidEntries.slice(0, 3).join('、'))
      return
    }
    const lines = allChanges.slice(0, 8).map((c) => `${FIELD_LABELS[c.field] || c.field} ${c.key}: ${fmtRatio(c.old)} → ${fmtRatio(c.new)}`)
    const extra = allChanges.length > 8 ? `\n…等共 ${allChanges.length} 项` : ''
    if (!window.confirm(`确认应用以下价格修改？\n\n${lines.join('\n')}${extra}\n\n保存前会自动备份，可在下方回滚。`)) return
    setSaving(true)
    try {
      const modelRatio: Record<string, number> = {}
      const groupRatio: Record<string, number> = {}
      for (const c of modelChanges) modelRatio[c.key] = c.new
      for (const c of groupChanges) groupRatio[c.key] = c.new
      const res = await api.post('/api/xj/admin/pricing/apply', {
        note: note.trim(),
        modelRatio,
        groupRatio,
      })
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '保存失败')
      const snapshot = body?.data?.snapshot as XjPricingData | undefined
      if (snapshot) setData(snapshot)
      else await load()
      setModelDraft({})
      setGroupDraft({})
      setNote('')
      toast.success(`已保存 ${allChanges.length} 项价格修改`)
    } catch (e) {
      toast.error('保存价格失败：' + errMsg(e))
    } finally {
      setSaving(false)
    }
  }

  const rollback = async (b: XjPricingBackupMeta) => {
    const when = fmtTime(b.createdAt)
    if (!window.confirm(`确认把价格回滚到 ${when} 的快照？\n说明：${b.note || '—'}\n\n回滚前会自动再备份当前价格。`)) return
    setRolling(b.id)
    try {
      const res = await api.post('/api/xj/admin/pricing/rollback', { id: b.id })
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '回滚失败')
      const snapshot = body?.data?.snapshot as XjPricingData | undefined
      if (snapshot) setData(snapshot)
      else await load()
      setModelDraft({})
      setGroupDraft({})
      toast.success('已回滚到所选备份')
    } catch (e) {
      toast.error('回滚失败：' + errMsg(e))
    } finally {
      setRolling('')
    }
  }

  if (loading && !data) {
    return <div className='text-muted-foreground py-16 text-center text-sm'>价格数据加载中…</div>
  }
  if (!data) {
    return (
      <div className='space-y-3 py-16 text-center text-sm text-red-500'>
        价格数据读取失败。
        <div>
          <Button size='sm' variant='outline' onClick={load}>
            重试
          </Button>
        </div>
      </div>
    )
  }

  const groups = Object.keys(data.groupRatio).sort((a, b) => {
    if (a === 'free') return -1
    if (b === 'free') return 1
    return data.groupRatio[a] - data.groupRatio[b]
  })

  return (
    <div className='space-y-4'>
      <Card className='p-4 sm:p-5'>
        <div className='flex flex-wrap items-start justify-between gap-3'>
          <div>
            <div className='text-sm font-semibold'>价格与倍率</div>
            <div className='text-muted-foreground mt-1 text-xs leading-relaxed'>
              修改模型倍率或分组倍率后会先在下方预览，再确认应用到线上；每次保存和回滚前都会自动生成备份。公开显示时，模型倍率还会经过对外展示处理，但实际扣费以这里的倍率为准。
            </div>
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            <Button size='sm' variant='outline' onClick={load} disabled={loading || saving}>
              刷新
            </Button>
          </div>
        </div>
        <div className='mt-3 grid grid-cols-2 gap-2 text-xs sm:grid-cols-4'>
          <div className='bg-muted/40 rounded-lg px-3 py-2'>
            <div className='text-muted-foreground'>模型倍率</div>
            <div className='mt-0.5 text-base font-semibold'>{data.stats.modelCount}</div>
          </div>
          <div className='bg-muted/40 rounded-lg px-3 py-2'>
            <div className='text-muted-foreground'>分组倍率</div>
            <div className='mt-0.5 text-base font-semibold'>{data.stats.groupCount}</div>
          </div>
          <div className='bg-muted/40 rounded-lg px-3 py-2'>
            <div className='text-muted-foreground'>补全倍率</div>
            <div className='mt-0.5 text-base font-semibold'>{data.stats.completionCount}</div>
          </div>
          <div className='bg-muted/40 rounded-lg px-3 py-2'>
            <div className='text-muted-foreground'>按次价格</div>
            <div className='mt-0.5 text-base font-semibold'>{data.stats.priceCount}</div>
          </div>
        </div>
      </Card>

      {(allChanges.length > 0 || invalidEntries.length > 0) && (
        <Card className='border-amber-300 bg-amber-50/40 p-4 sm:p-5'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div className='text-sm font-semibold'>待保存预览</div>
            <div className='text-xs text-amber-700'>
              {invalidEntries.length > 0
                ? `有 ${invalidEntries.length} 处无效数值`
                : `共 ${allChanges.length} 项修改`}
            </div>
          </div>
          {invalidEntries.length > 0 && (
            <div className='mt-2 text-xs text-red-600'>
              无效：{invalidEntries.slice(0, 6).join('、')}
              {invalidEntries.length > 6 ? '…' : ''}（只能填写不小于 0 的数字）
            </div>
          )}
          {allChanges.length > 0 && (
            <div className='mt-3 max-h-64 overflow-auto rounded-lg border bg-white'>
              <table className='w-full text-xs'>
                <thead className='bg-muted/40 text-left'>
                  <tr>
                    <th className='px-3 py-2'>类型</th>
                    <th className='px-3 py-2'>名称</th>
                    <th className='px-3 py-2 text-right'>原值</th>
                    <th className='px-3 py-2 text-right'>新值</th>
                    <th className='px-3 py-2 text-right'>变化</th>
                  </tr>
                </thead>
                <tbody>
                  {allChanges.slice(0, 120).map((c) => {
                    const pct = c.old > 0 ? ((c.new - c.old) / c.old) * 100 : null
                    return (
                      <tr key={c.field + ':' + c.key} className='border-t'>
                        <td className='px-3 py-1.5'>{FIELD_LABELS[c.field] || c.field}</td>
                        <td className='px-3 py-1.5 font-mono'>{c.key}</td>
                        <td className='px-3 py-1.5 text-right font-mono'>{fmtRatio(c.old)}</td>
                        <td className='px-3 py-1.5 text-right font-mono font-semibold'>{fmtRatio(c.new)}</td>
                        <td className={`px-3 py-1.5 text-right font-mono ${c.new >= c.old ? 'text-red-600' : 'text-emerald-600'}`}>
                          {pct == null ? '—' : `${pct >= 0 ? '+' : ''}${pct.toFixed(1)}%`}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
              {allChanges.length > 120 && (
                <div className='text-muted-foreground border-t px-3 py-2 text-[11px]'>
                  仅预览前 120 项，实际将应用全部 {allChanges.length} 项
                </div>
              )}
            </div>
          )}
          <div className='mt-3 flex flex-col gap-2 sm:flex-row sm:items-center'>
            <Input
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder='修改说明（可选，如：下调 gpt-6.3-astra 利润）'
              className='h-9 flex-1'
              maxLength={120}
            />
            <div className='flex gap-2'>
              <Button
                size='sm'
                variant='outline'
                onClick={() => {
                  setModelDraft({})
                  setGroupDraft({})
                  setNote('')
                }}
                disabled={saving}
              >
                放弃修改
              </Button>
              <Button
                size='sm'
                onClick={applyChanges}
                disabled={saving || invalidEntries.length > 0 || allChanges.length === 0}
              >
                {saving ? '保存中…' : `确认应用（${allChanges.length} 项）`}
              </Button>
            </div>
          </div>
        </Card>
      )}

      <Card className='p-4 sm:p-5'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <div>
            <div className='text-sm font-semibold'>模型倍率</div>
            <div className='text-muted-foreground mt-0.5 text-xs'>
              输入新倍率即可加入预览；0 表示免费。实际扣费 = 模型倍率 × 分组倍率（补全 token 再乘补全倍率）。
            </div>
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            <label className='text-muted-foreground flex items-center gap-1.5 text-xs'>
              <input
                type='checkbox'
                checked={onlyDirty}
                onChange={(e) => setOnlyDirty(e.target.checked)}
              />
              只看已修改
            </label>
            <Input
              value={modelQuery}
              onChange={(e) => {
                setModelQuery(e.target.value)
                setModelLimit(120)
              }}
              placeholder='搜索模型名…'
              className='h-8 w-48 text-xs'
            />
          </div>
        </div>
        <div className='mt-3 max-h-[520px] overflow-auto rounded-lg border'>
          <table className='w-full text-xs'>
            <thead className='bg-muted/40 sticky top-0 z-10 text-left'>
              <tr>
                <th className='px-3 py-2'>模型</th>
                <th className='w-28 px-3 py-2 text-right'>当前倍率</th>
                <th className='w-40 px-3 py-2'>新倍率</th>
                <th className='w-16 px-3 py-2'></th>
              </tr>
            </thead>
            <tbody>
              {visibleModels.map((m) => {
                const original = data.modelRatio[m]
                const draft = modelDraft[m]
                const val = draft != null ? draft : fmtRatio(original)
                const dirty = dirtyModelKeys.has(m)
                const invalid = draft != null && draft.trim() !== '' && parseRatioInput(draft) == null
                return (
                  <tr key={m} className={`border-t ${dirty ? 'bg-amber-50/60' : ''}`}>
                    <td className='px-3 py-1.5 font-mono break-all'>
                      {m}
                      {original === 0 && (
                        <span className='ml-1.5 rounded bg-emerald-50 px-1.5 py-0.5 text-[10px] text-emerald-600'>免费</span>
                      )}
                    </td>
                    <td className='px-3 py-1.5 text-right font-mono'>{fmtRatio(original)}</td>
                    <td className='px-3 py-1.5'>
                      <Input
                        value={val}
                        onChange={(e) => {
                          const next = e.target.value
                          setModelDraft((d) => {
                            if (Math.abs((parseRatioInput(next) ?? NaN) - original) <= 1e-12) {
                              const cp = { ...d }
                              delete cp[m]
                              return cp
                            }
                            return { ...d, [m]: next }
                          })
                        }}
                        className={`h-7 w-full text-right font-mono text-xs ${invalid ? 'border-red-400' : ''}`}
                        inputMode='decimal'
                      />
                    </td>
                    <td className='px-3 py-1.5 text-right'>
                      {dirty && (
                        <button
                          type='button'
                          className='text-[11px] text-zinc-500 underline hover:text-zinc-800'
                          onClick={() =>
                            setModelDraft((d) => {
                              const cp = { ...d }
                              delete cp[m]
                              return cp
                            })
                          }
                        >
                          还原
                        </button>
                      )}
                    </td>
                  </tr>
                )
              })}
              {visibleModels.length === 0 && (
                <tr>
                  <td colSpan={4} className='text-muted-foreground px-3 py-10 text-center'>
                    没有匹配的模型
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
        <div className='text-muted-foreground mt-2 flex flex-wrap items-center justify-between gap-2 text-[11px]'>
          <span>
            显示 {visibleModels.length} / {filteredModels.length} 个（全部 {data.stats.modelCount} 个）
          </span>
          {visibleModels.length < filteredModels.length && (
            <Button size='sm' variant='outline' onClick={() => setModelLimit((n) => n + 200)}>
              再显示 200 个
            </Button>
          )}
        </div>
      </Card>

      <Card className='p-4 sm:p-5'>
        <div className='text-sm font-semibold'>分组倍率</div>
        <div className='text-muted-foreground mt-0.5 text-xs'>
          分组倍率影响该分组下所有模型的售价；0 表示免费分组。修改后同样会进入上方预览。
        </div>
        <div className='mt-3 overflow-auto rounded-lg border'>
          <table className='w-full text-xs'>
            <thead className='bg-muted/40 text-left'>
              <tr>
                <th className='px-3 py-2'>分组</th>
                <th className='w-28 px-3 py-2 text-right'>当前倍率</th>
                <th className='w-40 px-3 py-2'>新倍率</th>
                <th className='w-16 px-3 py-2'></th>
              </tr>
            </thead>
            <tbody>
              {groups.map((g) => {
                const original = data.groupRatio[g]
                const draft = groupDraft[g]
                const val = draft != null ? draft : fmtRatio(original)
                const dirty = dirtyGroupKeys.has(g)
                const invalid = draft != null && draft.trim() !== '' && parseRatioInput(draft) == null
                return (
                  <tr key={g} className={`border-t ${dirty ? 'bg-amber-50/60' : ''}`}>
                    <td className='px-3 py-1.5 font-mono'>{g}</td>
                    <td className='px-3 py-1.5 text-right font-mono'>{fmtRatio(original)}</td>
                    <td className='px-3 py-1.5'>
                      <Input
                        value={val}
                        onChange={(e) => {
                          const next = e.target.value
                          setGroupDraft((d) => {
                            if (Math.abs((parseRatioInput(next) ?? NaN) - original) <= 1e-12) {
                              const cp = { ...d }
                              delete cp[g]
                              return cp
                            }
                            return { ...d, [g]: next }
                          })
                        }}
                        className={`h-7 w-full text-right font-mono text-xs ${invalid ? 'border-red-400' : ''}`}
                        inputMode='decimal'
                      />
                    </td>
                    <td className='px-3 py-1.5 text-right'>
                      {dirty && (
                        <button
                          type='button'
                          className='text-[11px] text-zinc-500 underline hover:text-zinc-800'
                          onClick={() =>
                            setGroupDraft((d) => {
                              const cp = { ...d }
                              delete cp[g]
                              return cp
                            })
                          }
                        >
                          还原
                        </button>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      </Card>

      <Card className='p-4 sm:p-5'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <div>
            <div className='text-sm font-semibold'>价格备份与回滚</div>
            <div className='text-muted-foreground mt-0.5 text-xs'>
              每次应用修改、以及每次回滚之前都会自动留档；保留最近 50 份。
            </div>
          </div>
        </div>
        <div className='mt-3 space-y-2'>
          {data.backups.length === 0 && (
            <div className='text-muted-foreground rounded-lg border px-3 py-6 text-center text-xs'>
              还没有价格备份。应用一次修改后这里会出现记录。
            </div>
          )}
          {data.backups.map((b) => (
            <div
              key={b.id}
              className='flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs'
            >
              <div className='min-w-0 flex-1'>
                <div className='flex flex-wrap items-center gap-2'>
                  <span className='font-mono'>{fmtTime(b.createdAt)}</span>
                  <span className='text-muted-foreground'>{b.actor || 'admin'}</span>
                  <span
                    className={`rounded px-1.5 py-0.5 text-[10px] ${
                      b.kind === 'rollback-before'
                        ? 'bg-sky-50 text-sky-700'
                        : 'bg-amber-50 text-amber-700'
                    }`}
                  >
                    {b.kind === 'rollback-before' ? '回滚前留档' : '应用前备份'}
                  </span>
                  <span className='text-muted-foreground'>
                    {b.changes?.length ? `${b.changes.length} 项变更` : '无差异'}
                  </span>
                </div>
                <div className='mt-0.5 truncate text-zinc-600'>{b.note || '—'}</div>
              </div>
              <Button
                size='sm'
                variant='outline'
                disabled={rolling === b.id || saving}
                onClick={() => rollback(b)}
              >
                {rolling === b.id ? '回滚中…' : '回滚到此版本'}
              </Button>
            </div>
          ))}
        </div>
      </Card>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Settings (core site options, root only)
// ---------------------------------------------------------------------------
const SETTING_FIELDS: Array<{
  key: string
  label: string
  hint?: string
  multiline?: boolean
  rows?: number
}> = [
  { key: 'SystemName', label: '站点名称' },
  { key: 'ServerAddress', label: '站点地址', hint: '例如 https://xingji.badhope.top' },
  { key: 'TopUpLink', label: '购买卡密链接', hint: '第三方发卡平台商品页地址' },
  { key: 'Logo', label: 'Logo 地址' },
  { key: 'Footer', label: '页脚文案（支持 HTML）', multiline: true, rows: 3 },
]

const CONTENT_FIELDS: Array<{
  key: string
  label: string
  hint?: string
  multiline?: boolean
  rows?: number
}> = [
  { key: 'XjWelcomeTitle', label: '首页欢迎标题', hint: '留空使用默认「有什么可以帮你的？」' },
  { key: 'XjWelcomeDesc', label: '首页欢迎说明', multiline: true, rows: 2, hint: '留空使用默认说明' },
  { key: 'XjAnnouncement', label: '对话页顶部短公告', hint: '显示在对话页顶部、可关闭；留空不显示', multiline: true, rows: 2 },
  { key: 'Notice', label: '全站通知（Notice，支持 Markdown）', multiline: true, rows: 6 },
  { key: 'XjSeoTitle', label: '聊天页 SEO 标题', hint: '留空沿用站点默认标题' },
  { key: 'XjSeoDesc', label: '聊天页 SEO 描述', multiline: true, rows: 2 },
  { key: 'XjUpdateLog', label: '更新日志', hint: '侧栏「更新日志」弹窗展示，一行一条，可写版本号和更新说明', multiline: true, rows: 8 },
  { key: 'XjHelpHtml', label: '帮助中心 / FAQ 自定义 HTML', hint: '留空使用内置帮助中心；填写后整页替换', multiline: true, rows: 10 },
]

const PAYMENT_FIELDS: Array<{
  key: string
  label: string
  hint?: string
  multiline?: boolean
  rows?: number
}> = [
  { key: 'PayAddress', label: '易支付网关地址', hint: '例如 https://pay.example.com，填写后需同时填写商户 PID、密钥和支付方式' },
  { key: 'EpayId', label: '商户 PID（EpayId）', hint: '易支付商户后台获取' },
  { key: 'EpayKey', label: '商户密钥（EpayKey）', hint: 'MD5 签名必填；RSA 签名留空并填写下方密钥' },
  { key: 'payment_setting.epay_sign_type', label: '签名方式', hint: 'MD5 或 RSA；默认 MD5' },
  { key: 'payment_setting.epay_merchant_private_key', label: 'RSA 商户私钥', multiline: true, rows: 3, hint: '仅 RSA 签名需要' },
  { key: 'payment_setting.epay_platform_public_key', label: 'RSA 平台公钥', multiline: true, rows: 3, hint: '仅 RSA 签名需要' },
  { key: 'PayMethods', label: '支付方式 JSON', multiline: true, rows: 4, hint: '示例：[{"name":"支付宝","type":"alipay","color":"#1677FF"},{"name":"微信支付","type":"wxpay","color":"#07C160"}]；留空或 [] 不开启在线充值' },
  { key: 'payment_setting.amount_options', label: '金额预设 JSON', multiline: true, rows: 2, hint: '例如 [10,20,50,100,200,500]，留空使用默认档位' },
  { key: 'payment_setting.amount_discount', label: '金额折扣 JSON', multiline: true, rows: 2, hint: '可选，例如 {"100":0.95}；不配置则无折扣' },
]

const ALL_SETTING_FIELDS = [...SETTING_FIELDS, ...CONTENT_FIELDS, ...PAYMENT_FIELDS]

function SettingsTab(props: { canEdit: boolean }) {
  const [values, setValues] = useState<Record<string, string>>({})
  const [original, setOriginal] = useState<Record<string, string>>({})
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get('/api/option/')
      const list = unwrap(res)
      const map: Record<string, string> = {}
      if (Array.isArray(list)) {
        for (const item of list) {
          if (item && typeof item.key === 'string') map[item.key] = String(item.value ?? '')
        }
      }
      const next: Record<string, string> = {}
      for (const f of ALL_SETTING_FIELDS) next[f.key] = map[f.key] ?? ''
      setValues(next)
      setOriginal({ ...next })
    } catch (e) {
      toast.error('读取设置失败：' + errMsg(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (props.canEdit) load()
    else setLoading(false)
  }, [load, props.canEdit])

  const save = async () => {
    const changed = ALL_SETTING_FIELDS.filter((f) => (values[f.key] ?? '') !== (original[f.key] ?? ''))
    if (changed.length === 0) {
      toast.info('没有改动')
      return
    }
    setSaving(true)
    try {
      for (const f of changed) {
        const res = await api.put('/api/option/', {
          key: f.key,
          value: values[f.key] ?? '',
        })
        const body = bodyOf(res)
        if (body?.success === false) throw new Error(body.message || '保存失败')
      }
      toast.success(`已保存 ${changed.length} 项设置`)
      setOriginal({ ...values })
    } catch (e) {
      toast.error('保存设置失败：' + errMsg(e))
    } finally {
      setSaving(false)
    }
  }

  if (!props.canEdit) {
    return (
      <div className='text-muted-foreground py-16 text-center text-sm'>
        站点设置仅超级管理员可编辑。
      </div>
    )
  }

  return (
    <div className='space-y-4'>
      <Card className='gap-0 overflow-hidden py-0'>
        <div className='flex flex-wrap items-center justify-between gap-2 border-b px-4 py-3'>
          <div>
            <div className='text-sm font-semibold'>站点基础设置</div>
            <div className='text-muted-foreground mt-0.5 text-xs'>
              常用站点信息收在这里；下方的在线支付配置保存后会立即生效（使用易支付兼容网关）。
            </div>
          </div>
          <Button size='sm' disabled={saving || loading} onClick={save}>
            {saving ? '保存中…' : '保存修改'}
          </Button>
        </div>
        <div className='grid gap-4 p-4 sm:p-5'>
          {loading ? (
            <div className='text-muted-foreground py-8 text-center text-sm'>加载中…</div>
          ) : (
            SETTING_FIELDS.map((f) => (
              <div key={f.key}>
                <label className='mb-1.5 block text-xs font-medium'>
                  {f.label}
                  {f.hint ? (
                    <span className='text-muted-foreground ml-2 font-normal'>{f.hint}</span>
                  ) : null}
                </label>
                {f.multiline ? (
                  <textarea
                    value={values[f.key] ?? ''}
                    onChange={(e) =>
                      setValues((v) => ({ ...v, [f.key]: e.target.value }))
                    }
                    rows={f.rows ?? 3}
                    className='bg-background w-full rounded-md border px-3 py-2 text-sm leading-relaxed'
                  />
                ) : (
                  <Input
                    value={values[f.key] ?? ''}
                    onChange={(e) =>
                      setValues((v) => ({ ...v, [f.key]: e.target.value }))
                    }
                    className='h-9'
                  />
                )}
              </div>
            ))
          )}
        </div>
      </Card>
      <Card className='gap-0 overflow-hidden py-0'>
        <div className='border-b px-4 py-3'>
          <div className='text-sm font-semibold'>文案与公告</div>
          <div className='text-muted-foreground mt-0.5 text-xs'>
            首页欢迎语、对话页公告、全站通知、SEO、更新日志和帮助中心都能在这里直接改，保存后立即生效。
          </div>
        </div>
        <div className='grid gap-4 p-4 sm:p-5'>
          {loading ? (
            <div className='text-muted-foreground py-8 text-center text-sm'>加载中…</div>
          ) : (
            CONTENT_FIELDS.map((f) => (
              <div key={f.key}>
                <label className='mb-1.5 block text-xs font-medium'>
                  {f.label}
                  {f.hint ? (
                    <span className='text-muted-foreground ml-2 font-normal'>{f.hint}</span>
                  ) : null}
                </label>
                {f.multiline ? (
                  <textarea
                    value={values[f.key] ?? ''}
                    onChange={(e) =>
                      setValues((v) => ({ ...v, [f.key]: e.target.value }))
                    }
                    rows={f.rows ?? 3}
                    className='bg-background w-full rounded-md border px-3 py-2 text-sm leading-relaxed'
                  />
                ) : (
                  <Input
                    value={values[f.key] ?? ''}
                    onChange={(e) =>
                      setValues((v) => ({ ...v, [f.key]: e.target.value }))
                    }
                    className='h-9'
                  />
                )}
              </div>
            ))
          )}
        </div>
      </Card>
      <Card className='gap-0 overflow-hidden py-0'>
        <div className='border-b px-4 py-3'>
          <div className='text-sm font-semibold'>在线支付（易支付兼容网关）</div>
          <div className='text-muted-foreground mt-0.5 text-xs'>
            配置完成后钱包页会自动出现「在线充值」，支持支付宝 / 微信等通道；不配置时继续使用卡密充值。回调地址为 <span className='font-mono'>https://xingji.badhope.top/api/user/epay/notify</span>。
          </div>
        </div>
        <div className='grid gap-4 p-4 sm:p-5'>
          {loading ? (
            <div className='text-muted-foreground py-8 text-center text-sm'>加载中…</div>
          ) : (
            PAYMENT_FIELDS.map((f) => (
              <div key={f.key}>
                <label className='mb-1.5 block text-xs font-medium'>
                  {f.label}
                  {f.hint ? (
                    <span className='text-muted-foreground ml-2 font-normal'>{f.hint}</span>
                  ) : null}
                </label>
                {f.multiline ? (
                  <textarea
                    value={values[f.key] ?? ''}
                    onChange={(e) =>
                      setValues((v) => ({ ...v, [f.key]: e.target.value }))
                    }
                    rows={f.rows ?? 3}
                    className='bg-background w-full rounded-md border px-3 py-2 font-mono text-xs leading-relaxed'
                  />
                ) : (
                  <Input
                    value={values[f.key] ?? ''}
                    onChange={(e) =>
                      setValues((v) => ({ ...v, [f.key]: e.target.value }))
                    }
                    className='h-9 font-mono text-xs'
                  />
                )}
              </div>
            ))
          )}
        </div>
      </Card>
      <div className='text-muted-foreground text-xs'>
        保存后立即生效；更细的计费、模型定价、注册登录等参数由站点配置文件维护。
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Shell
// ---------------------------------------------------------------------------
export function AdminConsole() {
  const user = useAuthStore((s) => s.auth.user)
  const initialTab = (() => {
    if (typeof window === 'undefined') return 'overview' as AdminTab
    const t = new URLSearchParams(window.location.search).get('tab')
    return TABS.some((x) => x.id === t) ? (t as AdminTab) : ('overview' as AdminTab)
  })()
  const [tab, setTab] = useState<AdminTab>(initialTab)

  const changeTab = (next: AdminTab) => {
    setTab(next)
    try {
      const u = new URL(window.location.href)
      u.searchParams.set('tab', next)
      window.history.replaceState({}, '', u.toString())
    } catch {
      // ignore
    }
  }

  if (!user || Number(user.role) < ROLE.ADMIN) {
    return (
      <SectionPageLayout>
        <SectionPageLayout.Title>管理后台</SectionPageLayout.Title>
        <SectionPageLayout.Content>
          <div className='text-muted-foreground py-20 text-center text-sm'>
            当前账号没有管理后台权限。
          </div>
        </SectionPageLayout.Content>
      </SectionPageLayout>
    )
  }

  const isRoot = Number(user.role) >= ROLE.SUPER_ADMIN
  const visibleTabs = TABS.filter((t) => !t.rootOnly || isRoot)

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>管理后台</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='mx-auto flex w-full max-w-[1400px] flex-col gap-4'>
          <div className='flex flex-wrap items-center justify-between gap-3'>
            <div>
              <div className='text-lg font-semibold'>星际运营台</div>
              <div className='text-muted-foreground mt-0.5 text-xs'>
                日常运营只看这一页：经营、财务、风控、渠道、用户、卡密、模型、Agent 集成与调度、日志与设置。
              </div>
            </div>
          </div>

          <div className='flex flex-wrap gap-1.5 rounded-xl border p-1.5'>
            {visibleTabs.map((t) => (
              <button
                key={t.id}
                type='button'
                onClick={() => changeTab(t.id)}
                className={`flex min-w-[96px] flex-1 flex-col items-start rounded-lg px-3 py-2 text-left transition-colors sm:flex-none ${
                  tab === t.id
                    ? 'bg-foreground text-background'
                    : 'hover:bg-muted text-muted-foreground'
                }`}
              >
                <span className='text-sm font-medium'>{t.label}</span>
                <span
                  className={`text-[10px] ${tab === t.id ? 'opacity-70' : 'opacity-70'}`}
                >
                  {t.hint}
                </span>
              </button>
            ))}
          </div>

          {tab === 'overview' && <OverviewTab />}
          {tab === 'finance' && <FinanceTab />}
          {tab === 'gongyi' && <GongyiAccountsTab />}
          {tab === 'risk' && <RiskTab />}
          {tab === 'channels' && <ChannelsTab />}
          {tab === 'chain' && <ChannelChainTab />}
          {tab === 'users' && <UsersTab />}
          {tab === 'tickets' && <TicketsTab />}
          {tab === 'cards' && <CardsTab />}
          {tab === 'models' && <ModelsTab />}
          {tab === 'pricing' && <PricingTab />}
          {tab === 'agent' && <AgentIntegrationsTab />}
          {tab === 'agentops' && <AgentOpsTab />}
          {tab === 'logs' && <LogsTab />}
          {tab === 'settings' && <SettingsTab canEdit={isRoot} />}
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}