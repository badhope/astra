import { type ReactNode, useCallback, useEffect, useMemo, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { toast } from 'sonner'

type BucketKey = 'integrated' | 'blocked' | 'excluded' | 'points' | 'zero' | string

type GongyiChannel = {
  id: number
  name: string
  models: string[]
  groups: string[]
  status: number
}

type GongyiAccount = {
  id: string
  name: string
  host: string
  login_url: string
  console_url: string
  email: string
  username: string
  auth_type: string
  login_ok: boolean | null
  live_ok: boolean | null
  live_error: string
  raw_quota: number | string | null
  balance_usd: number
  balance_cny: number
  points: number
  points_value_usd: number
  points_to_one_usd: number | null
  balance_breakdown: Record<string, number> | null
  bucket: BucketKey
  bucket_label: string
  integrated: boolean
  channels: GongyiChannel[]
  models: string[]
  action: string
  note: string
  checkin_status: string
  checkin_label: string
  checkin_detail: string
  last_checked: string
}

type ExtraCheckin = {
  id: string
  name: string
  host: string
  url: string
  checkin_status: string
  checkin_label: string
  checkin_detail: string
  login_method: string
}

type BucketSummary = { key: BucketKey; label: string; count: number }
type EmailGroup = { email: string; count: number; sites: Array<{ name: string; host: string }> }
type BalancePoint = { name: string; host: string; balance_usd: number; bucket: BucketKey; bucket_label: string }
type ModelDist = { name: string; host: string; count: number; models: string[] }

type GongyiSummary = {
  total_sites: number
  positive_sites: number
  zero_sites: number
  integrated_sites: number
  integrated_channels: number
  integrated_models: number
  total_balance_usd: number
  active_pool_balance_usd: number
  buckets: BucketSummary[]
  emails: EmailGroup[]
  balance_dist: BalancePoint[]
  model_dist: ModelDist[]
  shared_backup_email: string
  shared_backup_note: string
  checkin_generated_at: string
  extra_checkin_count: number
}

type GongyiView = {
  generated_at: string
  refreshed_live: boolean
  summary: GongyiSummary
  accounts: GongyiAccount[]
  extra_checkin: ExtraCheckin[]
}

const BUCKET_STYLE: Record<string, { pill: string; dot: string; bar: string; hex: string }> = {
  integrated: {
    pill: 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
    dot: 'bg-emerald-500',
    bar: 'bg-emerald-500',
    hex: '#10b981',
  },
  available: {
    pill: 'border-sky-500/30 bg-sky-500/10 text-sky-700 dark:text-sky-300',
    dot: 'bg-sky-500',
    bar: 'bg-sky-500',
    hex: '#0ea5e9',
  },
  blocked: {
    pill: 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300',
    dot: 'bg-amber-500',
    bar: 'bg-amber-500',
    hex: '#f59e0b',
  },
  points: {
    pill: 'border-violet-500/30 bg-violet-500/10 text-violet-700 dark:text-violet-300',
    dot: 'bg-violet-500',
    bar: 'bg-violet-500',
    hex: '#8b5cf6',
  },
  excluded: {
    pill: 'border-rose-500/25 bg-rose-500/10 text-rose-700 dark:text-rose-300',
    dot: 'bg-rose-500',
    bar: 'bg-rose-500',
    hex: '#f43f5e',
  },
  zero: {
    pill: 'border-border bg-muted text-muted-foreground',
    dot: 'bg-slate-400',
    bar: 'bg-slate-400',
    hex: '#94a3b8',
  },
}

function bucketStyle(key: string) {
  return BUCKET_STYLE[key] || BUCKET_STYLE.zero
}

function checkinTone(status: string) {
  if (['already', 'ok', 'auto'].includes(status)) {
    return 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
  }
  if (status === 'manual') {
    return 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'
  }
  if (['blocked', 'error'].includes(status)) {
    return 'border-rose-500/25 bg-rose-500/10 text-rose-700 dark:text-rose-300'
  }
  return 'border-border bg-muted text-muted-foreground'
}

function unwrap(res: any): GongyiView {
  const body = res?.data ?? res
  return body?.data ?? body
}

function errMsg(e: any): string {
  return e?.response?.data?.message || e?.message || '请求失败'
}

function fmtUsd(n: number, digits?: number) {
  const v = Number(n) || 0
  const d = digits ?? (v > 0 && v < 0.01 ? 6 : v < 1 ? 4 : 2)
  return `$${v.toFixed(d)}`
}

function fmtQuota(n: number | string | null | undefined) {
  if (n === null || n === undefined || n === '') return ''
  const v = Number(n)
  if (!Number.isFinite(v)) return ''
  return v.toLocaleString('en-US')
}

function Pill(props: { className?: string; children: ReactNode }) {
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-medium whitespace-nowrap ${props.className || ''}`}
    >
      {props.children}
    </span>
  )
}

async function copyText(text: string, label: string) {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
    }
    toast.success(`已复制${label}`)
  } catch {
    toast.error('复制失败，请手动选择文本')
  }
}

function SmallCopy(props: { text: string; label: string }) {
  return (
    <button
      type='button'
      onClick={() => copyText(props.text, props.label)}
      className='text-muted-foreground hover:text-foreground hover:bg-muted shrink-0 rounded-md border px-1.5 py-0.5 text-[10px] transition-colors'
      title={`复制${props.label}`}
    >
      复制
    </button>
  )
}

function BalanceDonut(props: { buckets: BucketSummary[] }) {
  const total = props.buckets.reduce((s, b) => s + b.count, 0) || 1
  const r = 44
  const c = 2 * Math.PI * r
  let offset = 0
  return (
    <div className='flex flex-col items-center gap-4 sm:flex-row sm:items-center'>
      <div className='relative size-[132px] shrink-0'>
        <svg viewBox='0 0 120 120' className='size-full -rotate-90'>
          <circle cx='60' cy='60' r={r} fill='none' strokeWidth='13' className='stroke-muted' />
          {props.buckets.map((b) => {
            const frac = b.count / total
            const dash = frac * c
            const seg = Math.max(dash - 2.5, 0.5)
            const el = (
              <circle
                key={b.key}
                cx='60'
                cy='60'
                r={r}
                fill='none'
                strokeWidth='13'
                strokeLinecap='round'
                stroke={bucketStyle(b.key).hex}
                strokeDasharray={`${seg} ${c - seg}`}
                strokeDashoffset={-offset}
              />
            )
            offset += dash
            return el
          })}
        </svg>
        <div className='pointer-events-none absolute inset-0 flex flex-col items-center justify-center'>
          <div className='font-mono text-2xl font-bold tracking-tight tabular-nums'>{total}</div>
          <div className='text-muted-foreground text-[10px]'>个站点</div>
        </div>
      </div>
      <div className='w-full min-w-0 flex-1 space-y-2'>
        {props.buckets.map((b) => {
          const st = bucketStyle(b.key)
          return (
            <div key={b.key} className='flex items-center justify-between gap-2 text-xs'>
              <div className='flex min-w-0 items-center gap-2'>
                <span className={`size-2 shrink-0 rounded-full ${st.dot}`} />
                <span className='truncate'>{b.label}</span>
              </div>
              <div className='text-muted-foreground flex shrink-0 items-center gap-2 font-mono text-[11px] tabular-nums'>
                <span className='text-foreground font-semibold'>{b.count}</span>
                <span className='w-9 text-right'>{Math.round((b.count / total) * 100)}%</span>
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}

function BalanceLogBars(props: { points: BalancePoint[] }) {
  const maxLog = useMemo(() => {
    const max = Math.max(...props.points.map((p) => p.balance_usd), 1)
    return Math.log10(max + 1) || 1
  }, [props.points])
  if (!props.points.length) {
    return <div className='text-muted-foreground py-8 text-center text-xs'>暂无正余额站点</div>
  }
  return (
    <div className='space-y-2.5'>
      {props.points.map((p) => {
        const st = bucketStyle(p.bucket)
        const w = Math.max((Math.log10(p.balance_usd + 1) / maxLog) * 100, 1.5)
        return (
          <div key={p.host} className='grid grid-cols-[96px_minmax(0,1fr)_76px] items-center gap-2.5 sm:grid-cols-[150px_minmax(0,1fr)_92px]'>
            <div className='min-w-0'>
              <div className='truncate text-xs font-medium' title={p.name}>
                {p.name}
              </div>
              <div className='text-muted-foreground truncate text-[10px]' title={p.host}>
                {p.host}
              </div>
            </div>
            <div className='bg-muted/50 relative h-5 overflow-hidden rounded-md'>
              <div
                className={`h-full rounded-md ${st.bar} opacity-85 transition-[width] duration-700 ease-out`}
                style={{ width: `${w}%` }}
              />
            </div>
            <div className='text-right font-mono text-xs font-semibold tabular-nums'>
              {fmtUsd(p.balance_usd)}
              <div className='text-muted-foreground text-[9px] font-normal'>{p.bucket_label}</div>
            </div>
          </div>
        )
      })}
    </div>
  )
}

function AccountCard(props: { a: GongyiAccount }) {
  const { a } = props
  const st = bucketStyle(a.bucket)
  const [showAllModels, setShowAllModels] = useState(false)
  const models = showAllModels ? a.models : a.models.slice(0, 4)
  const extraModels = a.models.length - models.length
  const ckDetail = a.checkin_detail && a.checkin_detail !== a.checkin_label ? a.checkin_detail : ''
  const balanceSub =
    a.points > 0 && a.balance_usd === 0
      ? `${a.points} 积分${a.points_to_one_usd ? ` · ${a.points_to_one_usd} 积分=$1` : ''}`
      : a.raw_quota !== null && a.raw_quota !== undefined && a.raw_quota !== ''
        ? `quota ${fmtQuota(a.raw_quota)}`
        : a.balance_breakdown?.temporary_balance
          ? `临时额度 ${fmtUsd(a.balance_breakdown.temporary_balance)}`
          : a.balance_breakdown?.gift_balance
            ? `赠送余额 ${fmtUsd(a.balance_breakdown.gift_balance)}`
            : a.bucket === 'points'
              ? '0 余额 · 仅签到积分'
              : '—'
  return (
    <Card className='overflow-hidden p-0'>
      <div className='flex flex-col gap-3 p-4'>
        <div className='flex flex-wrap items-start justify-between gap-3'>
          <div className='min-w-0'>
            <div className='flex flex-wrap items-center gap-2'>
              <a
                href={a.console_url}
                target='_blank'
                rel='noreferrer'
                className='truncate text-sm font-semibold hover:underline'
                title='打开站点控制台'
              >
                {a.name}
              </a>
              <Pill className={st.pill}>
                <span className={`size-1.5 rounded-full ${st.dot}`} />
                {a.bucket_label}
              </Pill>
              {a.live_ok === false ? (
                <Pill className='border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-300'>
                  快照
                </Pill>
              ) : null}
            </div>
            <div className='text-muted-foreground mt-1 flex flex-wrap items-center gap-1.5 text-[11px]'>
              <span className='font-mono break-all'>{a.host}</span>
              <span className='opacity-40'>·</span>
              <span>{a.auth_type}</span>
              {a.username ? (
                <>
                  <span className='opacity-40'>·</span>
                  <span>用户名 {a.username}</span>
                </>
              ) : null}
            </div>
          </div>
          <div className='shrink-0 text-right'>
            <div className='font-mono text-lg font-bold tracking-tight tabular-nums'>
              {fmtUsd(a.balance_usd)}
              {a.points > 0 && a.balance_usd === 0 ? (
                <span className='text-violet-600 dark:text-violet-300'> + {a.points} 分</span>
              ) : null}
            </div>
            <div className='text-muted-foreground font-mono text-[10px]'>
              {a.balance_usd > 0 ? `≈ ¥${a.balance_cny.toFixed(2)} · ${balanceSub}` : balanceSub}
            </div>
          </div>
        </div>

        <div className='grid gap-2.5 border-t border-dashed pt-3 sm:grid-cols-2 lg:grid-cols-12'>
          <div className='min-w-0 lg:col-span-4'>
            <div className='text-muted-foreground text-[10px] font-medium tracking-wide'>登录邮箱</div>
            <div className='mt-1 flex items-center gap-1.5'>
              <span className='truncate font-mono text-xs' title={a.email || '未记录'}>
                {a.email || '未记录'}
              </span>
              {a.email ? <SmallCopy text={a.email} label='邮箱' /> : null}
            </div>
          </div>
          <div className='min-w-0 lg:col-span-3'>
            <div className='text-muted-foreground text-[10px] font-medium tracking-wide'>签到状态</div>
            <div className='mt-1 flex flex-wrap items-center gap-1.5'>
              <Pill className={checkinTone(a.checkin_status)}>{a.checkin_label}</Pill>
              {ckDetail ? (
                <span className='text-muted-foreground line-clamp-1 text-[10px]' title={ckDetail}>
                  {ckDetail}
                </span>
              ) : null}
            </div>
          </div>
          <div className='min-w-0 lg:col-span-5'>
            <div className='text-muted-foreground text-[10px] font-medium tracking-wide'>
              已接入模型 {a.models.length > 0 ? `(${a.models.length})` : ''}
            </div>
            {a.models.length > 0 ? (
              <div className='mt-1 flex flex-wrap items-center gap-1'>
                {models.map((m) => (
                  <span
                    key={m}
                    className='bg-muted/70 rounded-md border px-1.5 py-0.5 font-mono text-[10px] break-all'
                  >
                    {m}
                  </span>
                ))}
                {extraModels > 0 ? (
                  <button
                    type='button'
                    onClick={() => setShowAllModels(true)}
                    className='text-muted-foreground hover:text-foreground rounded-md border border-dashed px-1.5 py-0.5 text-[10px]'
                  >
                    +{extraModels}
                  </button>
                ) : null}
                {showAllModels && a.models.length > 4 ? (
                  <button
                    type='button'
                    onClick={() => setShowAllModels(false)}
                    className='text-muted-foreground hover:text-foreground rounded-md border border-dashed px-1.5 py-0.5 text-[10px]'
                  >
                    收起
                  </button>
                ) : null}
              </div>
            ) : (
              <div className='text-muted-foreground mt-1 text-xs'>—</div>
            )}
          </div>
        </div>

        <div className='bg-muted/30 rounded-lg border px-3 py-2 text-[11px] leading-relaxed'>
          <div className='text-foreground/90'>
            <span className='text-muted-foreground mr-1'>下一步 / 处理：</span>
            {a.action}
          </div>
          {a.note ? <div className='text-muted-foreground mt-0.5'>{a.note}</div> : null}
          <div className='text-muted-foreground mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10px]'>
            <span>最近复核：{a.last_checked || '—'}</span>
            {a.login_ok === true ? (
              <span className='text-emerald-600 dark:text-emerald-400'>实时登录通过</span>
            ) : a.login_ok === false ? (
              <span className='text-rose-600 dark:text-rose-400'>实时登录未通过</span>
            ) : null}
            {a.channels.length > 0 ? (
              <span>
                · 渠道 {a.channels.map((c) => `#${c.id} ${c.name}`).join(' / ')}
              </span>
            ) : null}
          </div>
        </div>
      </div>
    </Card>
  )
}

export function GongyiAccountsTab() {
  const [view, setView] = useState<GongyiView | null>(null)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [error, setError] = useState('')
  const [query, setQuery] = useState('')
  const [bucket, setBucket] = useState<string>('all')
  const [email, setEmail] = useState<string>('all')
  const [expandedEmails, setExpandedEmails] = useState<Record<string, boolean>>({})

  const load = useCallback(async () => {
    setError('')
    try {
      const res = await api.get('/api/xj/admin/gongyi/accounts')
      setView(unwrap(res))
    } catch (e: any) {
      setError(errMsg(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const refresh = async () => {
    if (refreshing) return
    setRefreshing(true)
    setError('')
    try {
      const res = await api.post('/api/xj/admin/gongyi/accounts/refresh')
      const body = res?.data ?? res
      if (body?.success === false) {
        throw new Error(body?.message || '刷新失败')
      }
      const next = unwrap(res) as GongyiView | null
      setView(next)
      const sites = Number(next?.summary?.total_sites || next?.accounts?.length || 0)
      toast.success(sites > 0 ? `已实时复核 ${sites} 个站点并刷新余额` : '已实时复核站点并刷新余额')
    } catch (e: any) {
      const msg = errMsg(e)
      setError(msg)
      toast.error(msg)
    } finally {
      setRefreshing(false)
    }
  }

  const accounts = view?.accounts || []
  const summary = view?.summary

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return accounts.filter((a) => {
      if (bucket !== 'all' && a.bucket !== bucket) return false
      if (email !== 'all' && (a.email || '') !== email) return false
      if (!q) return true
      const hay = [a.name, a.host, a.email, a.username, a.action, a.note, ...(a.models || [])].join(' ').toLowerCase()
      return hay.includes(q)
    })
  }, [accounts, bucket, email, query])

  if (loading) {
    return (
      <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
        {Array.from({ length: 4 }).map((_, i) => (
          <div key={i} className='bg-card h-[92px] animate-pulse rounded-xl border' />
        ))}
      </div>
    )
  }

  if (error && !view) {
    return (
      <Card className='p-5 text-center'>
        <div className='text-sm font-medium'>公益站账号数据加载失败</div>
        <div className='text-muted-foreground mt-1 text-xs'>{error}</div>
        <Button variant='outline' size='sm' className='mt-3' onClick={() => void load()}>
          重试
        </Button>
      </Card>
    )
  }

  if (!view || !summary) return null

  return (
    <div className='flex flex-col gap-4'>
      <div className='flex flex-wrap items-end justify-between gap-3'>
        <div>
          <div className='text-base font-semibold'>公益站账号与余额</div>
          <div className='text-muted-foreground mt-0.5 text-xs'>
            一眼看清每个站用哪个邮箱登录、余额多少、是否接入付费池与签到状态。密码、Token、API Key 不会出现在此页面。
          </div>
        </div>
        <div className='flex flex-wrap items-center gap-2'>
          <span className='text-muted-foreground text-[11px]'>
            快照 {view.generated_at}
            {` · 实时登录 ${accounts.filter((a) => a.login_ok === true).length}/${accounts.length} 通过`}
            {summary.checkin_generated_at ? ` · 签到巡检 ${summary.checkin_generated_at}` : ''}
          </span>
          <Button variant='outline' size='sm' className='h-8 text-xs' onClick={() => void refresh()} disabled={refreshing}>
            {refreshing ? '正在实时复核站点…' : '实时刷新余额'}
          </Button>
        </div>
      </div>

      {error ? (
        <div className='rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-700 dark:text-rose-300'>
          {error}
        </div>
      ) : null}

      {/* KPI */}
      <div className='grid grid-cols-2 gap-3 lg:grid-cols-4'>
        <Card className='p-3.5 sm:p-4'>
          <div className='text-muted-foreground text-xs font-medium tracking-wide'>已纳管账号站点</div>
          <div className='mt-1.5 font-mono text-2xl font-bold tracking-tight tabular-nums'>
            {summary.total_sites}
          </div>
          <div className='text-muted-foreground mt-1 text-[11px]'>
            {summary.positive_sites} 站有余额 · {summary.zero_sites} 站为 0
          </div>
        </Card>
        <Card className='p-3.5 sm:p-4'>
          <div className='text-muted-foreground text-xs font-medium tracking-wide'>可用池余额（已接入）</div>
          <div className='mt-1.5 font-mono text-2xl font-bold tracking-tight tabular-nums text-emerald-600 dark:text-emerald-400'>
            {fmtUsd(summary.active_pool_balance_usd, 2)}
          </div>
          <div className='text-muted-foreground mt-1 text-[11px]'>
            {summary.integrated_sites} 个来源 · {summary.integrated_channels} 个渠道 · {summary.integrated_models} 个模型
          </div>
        </Card>
        <Card className='p-3.5 sm:p-4'>
          <div className='text-muted-foreground text-xs font-medium tracking-wide'>账面总余额</div>
          <div className='mt-1.5 font-mono text-2xl font-bold tracking-tight tabular-nums'>
            {fmtUsd(summary.total_balance_usd, 2)}
          </div>
          <div className='text-muted-foreground mt-1 text-[11px]'>
            含芙卡卡 $97.99（按次高价，暂不接入）
          </div>
        </Card>
        <Card className='p-3.5 sm:p-4'>
          <div className='text-muted-foreground text-xs font-medium tracking-wide'>主登录邮箱</div>
          <div className='mt-1.5 font-mono text-2xl font-bold tracking-tight tabular-nums'>
            {summary.emails.length}
          </div>
          <div className='text-muted-foreground mt-1 text-[11px]'>
            {summary.emails[0]?.email} 覆盖 {summary.emails[0]?.count || 0} 站
          </div>
        </Card>
      </div>

      {/* Visual row 1: balance distribution + status donut */}
      <div className='grid gap-3 xl:grid-cols-12'>
        <Card className='p-4 xl:col-span-7'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div>
              <div className='text-sm font-semibold'>余额分布</div>
              <div className='text-muted-foreground mt-0.5 text-[11px]'>
                仅列出有余额的 {summary.balance_dist.length} 个站点；条形长度为 log10(1+USD) 对数刻度，金额标注为准
              </div>
            </div>
            <div className='flex flex-wrap gap-1.5'>
              {summary.buckets.map((b) => (
                <span key={b.key} className='text-muted-foreground inline-flex items-center gap-1 text-[10px]'>
                  <span className={`size-1.5 rounded-full ${bucketStyle(b.key).dot}`} />
                  {b.label}
                </span>
              ))}
            </div>
          </div>
          <div className='mt-4'>
            <BalanceLogBars points={summary.balance_dist} />
          </div>
        </Card>
        <Card className='p-4 xl:col-span-5'>
          <div className='text-sm font-semibold'>账号状态占比</div>
          <div className='text-muted-foreground mt-0.5 text-[11px]'>
            按「已接入 / 余额受阻 / 积分累计 / 暂不接入 / 0 余额」划分
          </div>
          <div className='mt-4'>
            <BalanceDonut buckets={summary.buckets} />
          </div>
        </Card>
      </div>

      {/* Visual row 2: emails + connected models */}
      <div className='grid gap-3 xl:grid-cols-12'>
        <Card className='p-4 xl:col-span-5'>
          <div className='text-sm font-semibold'>登录邮箱分布</div>
          <div className='text-muted-foreground mt-0.5 text-[11px]'>
            每个站点实际使用的登录邮箱；点击邮箱可复制
          </div>
          <div className='mt-3 space-y-3'>
            {summary.emails.map((g) => {
              const open = !!expandedEmails[g.email]
              const shown = open ? g.sites : g.sites.slice(0, 8)
              const total = summary.total_sites || 1
              return (
                <div key={g.email} className='rounded-lg border p-3'>
                  <div className='flex items-start justify-between gap-2'>
                    <div className='min-w-0'>
                      <div className='flex items-center gap-1.5'>
                        <span className='truncate font-mono text-xs font-semibold'>{g.email}</span>
                        <SmallCopy text={g.email} label='登录邮箱' />
                      </div>
                      <div className='text-muted-foreground mt-1 text-[11px]'>
                        {g.count} 个站点 · 占全部 {Math.round((g.count / total) * 100)}%
                      </div>
                    </div>
                    <div className='font-mono text-xl font-bold tabular-nums'>{g.count}</div>
                  </div>
                  <div className='bg-muted mt-2 h-1.5 overflow-hidden rounded-full'>
                    <div
                      className='h-full rounded-full bg-sky-500/80 transition-[width] duration-700'
                      style={{ width: `${(g.count / total) * 100}%` }}
                    />
                  </div>
                  <div className='mt-2 flex flex-wrap gap-1'>
                    {shown.map((s) => (
                      <span
                        key={s.host}
                        className='bg-muted/60 text-muted-foreground rounded-md border px-1.5 py-0.5 text-[10px]'
                        title={s.host}
                      >
                        {s.name}
                      </span>
                    ))}
                    {g.sites.length > 8 ? (
                      <button
                        type='button'
                        onClick={() => setExpandedEmails((v) => ({ ...v, [g.email]: !open }))}
                        className='text-muted-foreground hover:text-foreground rounded-md border border-dashed px-1.5 py-0.5 text-[10px]'
                      >
                        {open ? '收起' : `展开其余 ${g.sites.length - 8} 站`}
                      </button>
                    ) : null}
                  </div>
                </div>
              )
            })}
          </div>
          <div className='text-muted-foreground mt-3 rounded-md border border-dashed px-2.5 py-2 text-[10px] leading-relaxed'>
            <span className='font-medium'>共享备用：</span>
            {summary.shared_backup_email} — {summary.shared_backup_note}
          </div>
        </Card>

        <Card className='p-4 xl:col-span-7'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div>
              <div className='text-sm font-semibold'>已接入付费池的来源与模型</div>
              <div className='text-muted-foreground mt-0.5 text-[11px]'>
                {summary.integrated_sites} 个可用公益来源 · {summary.integrated_channels} 个渠道 · {summary.integrated_models} 个模型
              </div>
            </div>
            <span className='text-muted-foreground text-[10px]'>其余站未接入或有阻塞</span>
          </div>
          <div className='mt-4 space-y-3.5'>
            {summary.model_dist.map((m) => (
              <div key={m.host}>
                <div className='flex items-center justify-between gap-2 text-xs'>
                  <div className='min-w-0'>
                    <span className='font-medium'>{m.name}</span>
                    <span className='text-muted-foreground ml-1.5 font-mono text-[10px]'>{m.host}</span>
                  </div>
                  <div className='text-muted-foreground shrink-0 font-mono text-[11px] tabular-nums'>
                    {m.count} 个模型
                  </div>
                </div>
                <div className='bg-muted mt-1.5 h-2 overflow-hidden rounded-full'>
                  <div
                    className='h-full rounded-full bg-emerald-500/80 transition-[width] duration-700'
                    style={{ width: `${(m.count / Math.max(...summary.model_dist.map((x) => x.count), 1)) * 100}%` }}
                  />
                </div>
                <div className='mt-1.5 flex flex-wrap gap-1'>
                  {m.models.map((name) => (
                    <span
                      key={name}
                      className='bg-emerald-500/10 text-emerald-800 dark:text-emerald-300 rounded-md border border-emerald-500/20 px-1.5 py-0.5 font-mono text-[10px] break-all'
                    >
                      {name}
                    </span>
                  ))}
                </div>
              </div>
            ))}
          </div>
          <div className='text-muted-foreground mt-4 text-[10px] leading-relaxed'>
            余额较低的小额体验池（Leo Studio、API520）用完即止；首页定价、速度榜与缓存统计已包含这些模型。
          </div>
        </Card>
      </div>

      {/* Account detail list */}
      <Card className='p-4'>
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <div>
            <div className='text-sm font-semibold'>账号明细</div>
            <div className='text-muted-foreground mt-0.5 text-[11px]'>
              共 {filtered.length} / {accounts.length} 个站点 · 按状态与余额排序
            </div>
          </div>
          <div className='flex w-full flex-wrap items-center gap-2 sm:w-auto'>
            <Input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder='搜索站点、域名、邮箱、模型…'
              className='h-8 w-full text-xs sm:w-[230px]'
            />
            <select
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              className='bg-background h-8 w-full rounded-md border px-2 text-xs sm:w-auto'
              aria-label='按登录邮箱筛选'
            >
              <option value='all'>全部邮箱</option>
              {summary.emails.map((g) => (
                <option key={g.email} value={g.email}>
                  {g.email} ({g.count})
                </option>
              ))}
            </select>
          </div>
        </div>

        <div className='mt-3 flex flex-wrap gap-1.5'>
          <button
            type='button'
            onClick={() => setBucket('all')}
            className={`rounded-full border px-3 py-1 text-[11px] transition-colors ${
              bucket === 'all' ? 'bg-foreground text-background border-foreground' : 'text-muted-foreground hover:bg-muted'
            }`}
          >
            全部 {summary.total_sites}
          </button>
          {summary.buckets.map((b) => (
            <button
              key={b.key}
              type='button'
              onClick={() => setBucket(b.key)}
              className={`rounded-full border px-3 py-1 text-[11px] transition-colors ${
                bucket === b.key ? 'bg-foreground text-background border-foreground' : 'text-muted-foreground hover:bg-muted'
              }`}
            >
              {b.label} {b.count}
            </button>
          ))}
        </div>

        <div className='mt-3 grid gap-3'>
          {filtered.length === 0 ? (
            <div className='text-muted-foreground rounded-lg border border-dashed py-8 text-center text-xs'>
              没有符合条件的站点
            </div>
          ) : (
            filtered.map((a) => <AccountCard key={a.id} a={a} />)
          )}
        </div>
      </Card>

      {/* Extra check-in-only sites */}
      {view.extra_checkin.length > 0 ? (
        <Card className='p-4'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div>
              <div className='text-sm font-semibold'>其他已纳管巡检站（{view.extra_checkin.length}）</div>
              <div className='text-muted-foreground mt-0.5 text-[11px]'>
                这些站点通过系统令牌做签到巡检，未在 vault 保存网页登录邮箱，因此不显示邮箱与余额
              </div>
            </div>
            <span className='text-muted-foreground text-[10px]'>
              每日 08:00 自动巡检 / 提醒
            </span>
          </div>
          <div className='mt-3 grid gap-2.5 sm:grid-cols-2 xl:grid-cols-3'>
            {view.extra_checkin.map((x) => (
              <div key={x.id} className='rounded-lg border p-3'>
                <div className='flex items-start justify-between gap-2'>
                  <div className='min-w-0'>
                    <div className='truncate text-xs font-semibold'>{x.name}</div>
                    <div className='text-muted-foreground mt-0.5 truncate font-mono text-[10px]'>{x.host}</div>
                  </div>
                  <Pill className={checkinTone(x.checkin_status)}>{x.checkin_label}</Pill>
                </div>
                <div className='text-muted-foreground mt-2 text-[11px] leading-relaxed'>{x.checkin_detail || x.login_method}</div>
                <div className='text-muted-foreground mt-1.5 text-[10px]'>{x.login_method}</div>
              </div>
            ))}
          </div>
        </Card>
      ) : null}

      <div className='text-muted-foreground text-[11px] leading-relaxed'>
        数据来源：vault 账号登录信息（仅输出邮箱/用户名，绝不输出密码）、实时余额查询、签到巡检与网关渠道表。「实时刷新余额」会重新登录所有纳管站点并读取余额，通常需要数秒；刷新失败时保留上次快照并在卡片上标注。
        {view.refreshed_live ? ' 当前快照来自最近一次实时复核。' : ''}
      </div>
    </div>
  )
}