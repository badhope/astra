// Astra: 公开服务状态页。只消费聚合健康指标，30 秒自动刷新，样式沿用站内原生内容页。
import {
  Activity,
  AlertTriangle,
  ArrowLeft,
  CheckCircle2,
  Database,
  HardDrive,
  LifeBuoy,
  RefreshCw,
  ShieldCheck,
  TimerReset,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { Link } from '@tanstack/react-router'

import { PublicLayout } from '@/components/layout/components/public-layout'
import { PageTransition } from '@/components/page-transition'
import { api } from '@/lib/api'
import { cn } from '@/lib/utils'

type HealthData = {
  status: 'operational' | 'degraded'
  time: number
  version?: string
  uptime_hours?: number
  database?: { ok: boolean; latency_ms: number }
  disk?: { ok: boolean; total_gb: number; free_gb: number; used_pct: number }
  memory?: { total_mb: number; available_mb: number }
  backup?: { ok: boolean; age_hours: number; size_mb: number }
  restore_drill?: {
    ok: boolean
    checked_at: number
    age_hours: number
    duration_ms: number
    checks?: Record<string, boolean>
    counts?: Record<string, number>
  }
}

function fmtAge(hours?: number) {
  if (hours === undefined || hours === null || hours < 0) return '尚未检测'
  if (hours < 1) return `${Math.max(1, Math.round(hours * 60))} 分钟前`
  if (hours < 48) return `${hours.toFixed(1)} 小时前`
  return `${(hours / 24).toFixed(1)} 天前`
}

function fmtTime(sec?: number) {
  if (!sec) return '—'
  const d = new Date(sec * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

function StateCard(props: {
  title: string
  value: string
  sub: string
  ok: boolean
  icon: typeof Database
}) {
  const Icon = props.icon
  return (
    <div className='rounded-2xl border border-border/60 bg-card/70 p-4 shadow-sm backdrop-blur'>
      <div className='flex items-center justify-between gap-2'>
        <div className='flex items-center gap-2 text-xs font-medium text-muted-foreground'>
          <Icon className='size-3.5' />
          {props.title}
        </div>
        <span
          className={cn(
            'inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium',
            props.ok
              ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400'
              : 'bg-amber-500/10 text-amber-700 dark:text-amber-400'
          )}
        >
          <span className={cn('size-1.5 rounded-full', props.ok ? 'bg-emerald-500' : 'bg-amber-500')} />
          {props.ok ? '正常' : '关注'}
        </span>
      </div>
      <div className='mt-3 font-mono text-xl font-bold tracking-tight tabular-nums'>
        {props.value}
      </div>
      <div className='mt-1.5 text-xs leading-5 text-muted-foreground'>{props.sub}</div>
    </div>
  )
}

const CHECK_LABELS: Record<string, string> = {
  integrity: 'SQLite 完整性检查',
  foreign_keys: '外键一致性',
  tables_present: '关键数据表齐全',
  tokens_encrypted: 'API Key 全量加密',
  token_hashes: 'Key 哈希索引完整',
  token_decrypt: '加密 Key 解密往返',
  token_lookup: '按哈希查询 Key',
}

export function StatusPage() {
  const [data, setData] = useState<HealthData | null>(null)
  const [loading, setLoading] = useState(true)
  const [failed, setFailed] = useState(false)

  const load = useCallback(async () => {
    try {
      const res = await api.get('/api/astra/health', { skipErrorHandler: true } as Record<string, unknown>)
      const body = res?.data ?? res
      const payload = body?.data ?? body
      if (payload && typeof payload === 'object' && payload.status) {
        setData(payload as HealthData)
        setFailed(false)
      } else {
        setFailed(true)
      }
    } catch {
      setFailed(true)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
    const timer = window.setInterval(() => void load(), 30000)
    return () => window.clearInterval(timer)
  }, [load])

  const dbOk = Boolean(data?.database?.ok)
  const diskOk = Boolean(data?.disk?.ok && (data?.disk?.free_gb ?? 0) >= 1 && (data?.disk?.used_pct ?? 100) < 92)
  const backupOk = Boolean(data?.backup?.ok)
  const drillOk = Boolean(data?.restore_drill?.ok)
  const overallOk = !failed && data?.status === 'operational'
  const checks = data?.restore_drill?.checks || {}

  return (
    <PublicLayout showMainContainer={false}>
      <PageTransition className='cosmic-card cosmic-doc-sheet mx-auto mt-2 w-full max-w-[1200px] px-4 pb-10 pt-20 sm:mt-6 sm:px-7 sm:pt-11 lg:px-9'>
        <header className='mb-6 flex items-start justify-between gap-3 border-b border-border/60 pb-5'>
          <div className='min-w-0 flex-1 space-y-2'>
            <div className='flex flex-wrap items-center gap-2 text-[11px] font-semibold tracking-[0.12em] text-primary uppercase'>
              <span>ASTRA STATUS</span>
              <span className='h-1 w-1 rounded-full bg-primary/40' />
              <span className='text-muted-foreground/70'>服务状态</span>
            </div>
            <h1 className='text-2xl font-bold tracking-tight text-[var(--cos-ink)] sm:text-[32px] sm:leading-tight'>
              服务状态
            </h1>
            <p className='max-w-3xl text-sm leading-6 text-muted-foreground text-pretty'>
              实时查看 API 网关、数据库、存储与备份恢复演练状态；页面每 30 秒自动刷新。
            </p>
          </div>
          <div className='flex shrink-0 items-center gap-2'>
            <button
              type='button'
              onClick={() => void load()}
              className='inline-flex items-center gap-1.5 rounded-full border border-border/60 bg-card/70 px-3 py-1.5 text-xs text-muted-foreground shadow-sm transition-colors hover:border-primary/35 hover:text-foreground'
            >
              <RefreshCw className={cn('size-3.5', loading && 'animate-spin')} />
              刷新
            </button>
            <Link
              to='/'
              className='hidden items-center gap-1.5 whitespace-nowrap rounded-full border border-border/60 bg-card/70 px-3 py-1.5 text-xs text-muted-foreground shadow-sm transition-colors hover:border-primary/35 hover:text-foreground sm:inline-flex'
            >
              <ArrowLeft className='size-4' />
              返回首页
            </Link>
          </div>
        </header>

        {failed && !data ? (
          <div className='rounded-2xl border border-amber-500/30 bg-amber-500/5 p-6 text-center'>
            <AlertTriangle className='mx-auto size-6 text-amber-600' />
            <div className='mt-3 text-base font-semibold'>暂时无法读取健康状态</div>
            <p className='mt-1 text-sm text-muted-foreground'>
              状态页本身可访问；请稍后刷新，或直接检查 API 是否可用。
            </p>
          </div>
        ) : (
          <>
            <div
              className={cn(
                'flex flex-col gap-3 rounded-2xl border p-4 shadow-sm sm:flex-row sm:items-center sm:justify-between sm:p-5',
                overallOk
                  ? 'border-emerald-500/25 bg-emerald-500/[0.06]'
                  : 'border-amber-500/30 bg-amber-500/[0.06]'
              )}
            >
              <div className='flex items-start gap-3'>
                <div
                  className={cn(
                    'mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-xl',
                    overallOk ? 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-400' : 'bg-amber-500/15 text-amber-600'
                  )}
                >
                  {overallOk ? <CheckCircle2 className='size-5' /> : <AlertTriangle className='size-5' />}
                </div>
                <div>
                  <div className='text-base font-semibold'>
                    {overallOk ? '全部系统运行正常' : '部分指标需要关注'}
                  </div>
                  <div className='mt-1 text-xs leading-5 text-muted-foreground'>
                    {overallOk
                      ? 'API 网关在线，数据库可读写，最近备份与恢复演练均通过。'
                      : '核心服务仍可尝试访问，但备份、恢复演练或存储存在需要排查的指标。'}
                  </div>
                </div>
              </div>
              <div className='flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground sm:text-right'>
                <span>版本 {data?.version || '—'}</span>
                <span>检查时间 {fmtTime(data?.time)}</span>
              </div>
            </div>

            <div className='mt-4 grid gap-3 sm:grid-cols-2 xl:grid-cols-4'>
              <StateCard
                title='API 网关'
                ok={!failed}
                icon={Activity}
                value={failed ? '不可用' : '在线'}
                sub={failed ? '未能连接健康接口' : '公网入口与中转服务响应正常'}
              />
              <StateCard
                title='数据库'
                ok={dbOk}
                icon={Database}
                value={dbOk ? `${data?.database?.latency_ms ?? 0} ms` : '异常'}
                sub={dbOk ? 'SQLite 主库连接与查询正常' : '数据库健康检查未通过'}
              />
              <StateCard
                title='磁盘空间'
                ok={diskOk}
                icon={HardDrive}
                value={`${(data?.disk?.free_gb ?? 0).toFixed(1)} GB 可用`}
                sub={`已用 ${(data?.disk?.used_pct ?? 0).toFixed(1)}% / 共 ${(data?.disk?.total_gb ?? 0).toFixed(0)} GB`}
              />
              <StateCard
                title='自动备份'
                ok={backupOk}
                icon={ShieldCheck}
                value={backupOk ? '正常' : '需关注'}
                sub={`最近备份 ${fmtAge(data?.backup?.age_hours)} · ${(data?.backup?.size_mb ?? 0).toFixed(0)} MB`}
              />
            </div>

            <div className='mt-4 grid gap-4 lg:grid-cols-[minmax(0,1.1fr)_minmax(0,0.9fr)]'>
              <div className='rounded-2xl border border-border/60 bg-card/70 p-4 shadow-sm backdrop-blur sm:p-5'>
                <div className='flex items-center justify-between gap-2'>
                  <div className='flex items-center gap-2 text-sm font-semibold'>
                    <TimerReset className='size-4 text-primary' />
                    最近一次恢复演练
                  </div>
                  <span
                    className={cn(
                      'rounded-full px-2 py-0.5 text-[11px] font-medium',
                      drillOk ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400' : 'bg-amber-500/10 text-amber-700 dark:text-amber-400'
                    )}
                  >
                    {drillOk ? '通过' : '待处理'}
                  </span>
                </div>
                <p className='mt-2 text-xs leading-5 text-muted-foreground'>
                  每天自动从最新数据库备份独立复制一份，校验完整性、外键、API Key 加密与解密往返；本页显示最近报告。
                </p>
                <div className='mt-3 space-y-2 text-xs'>
                  <div className='flex items-center justify-between gap-3'>
                    <span className='text-muted-foreground'>检测时间</span>
                    <span className='font-mono'>{fmtTime(data?.restore_drill?.checked_at)}</span>
                  </div>
                  <div className='flex items-center justify-between gap-3'>
                    <span className='text-muted-foreground'>耗时</span>
                    <span className='font-mono'>{data?.restore_drill?.duration_ms ? `${data.restore_drill.duration_ms} ms` : '—'}</span>
                  </div>
                  <div className='flex items-center justify-between gap-3'>
                    <span className='text-muted-foreground'>备份数据</span>
                    <span className='text-right text-muted-foreground'>
                      {(data?.restore_drill?.counts?.users ?? 0)} 用户 · {(data?.restore_drill?.counts?.tokens ?? 0)} Key · {(data?.restore_drill?.counts?.channels ?? 0)} 渠道
                    </span>
                  </div>
                </div>
                <div className='mt-3 grid gap-1.5 sm:grid-cols-2'>
                  {Object.keys(CHECK_LABELS).map((key) => {
                    const passed = Boolean(checks[key])
                    return (
                      <div key={key} className='flex items-center gap-2 rounded-lg border border-border/50 bg-background/40 px-2.5 py-1.5 text-xs'>
                        <span className={cn('size-1.5 shrink-0 rounded-full', passed ? 'bg-emerald-500' : 'bg-amber-500')} />
                        <span className='flex-1 truncate'>{CHECK_LABELS[key]}</span>
                        <span className={passed ? 'text-emerald-600 dark:text-emerald-400' : 'text-amber-600'}>
                          {passed ? '通过' : '待检'}
                        </span>
                      </div>
                    )
                  })}
                </div>
              </div>

              <div className='rounded-2xl border border-border/60 bg-card/70 p-4 shadow-sm backdrop-blur sm:p-5'>
                <div className='text-sm font-semibold'>运行环境</div>
                <div className='mt-3 space-y-2.5 text-xs'>
                  <div className='flex items-center justify-between gap-3'>
                    <span className='text-muted-foreground'>主机已运行</span>
                    <span className='font-mono'>
                      {data?.uptime_hours ? `${Math.floor(data.uptime_hours / 24)} 天 ${Math.floor(data.uptime_hours % 24)} 小时` : '—'}
                    </span>
                  </div>
                  <div className='flex items-center justify-between gap-3'>
                    <span className='text-muted-foreground'>可用内存</span>
                    <span className='font-mono'>
                      {(data?.memory?.available_mb ?? 0).toLocaleString()} / {(data?.memory?.total_mb ?? 0).toLocaleString()} MB
                    </span>
                  </div>
                  <div className='flex items-center justify-between gap-3'>
                    <span className='text-muted-foreground'>备份策略</span>
                    <span>每日自动备份 · 保留 14 份</span>
                  </div>
                  <div className='flex items-center justify-between gap-3'>
                    <span className='text-muted-foreground'>恢复演练</span>
                    <span>每日自动执行</span>
                  </div>
                </div>
                <div className='mt-4 rounded-xl border border-border/50 bg-background/40 p-3 text-xs leading-5 text-muted-foreground'>
                  遇到充值、Key 或接口异常，可先到帮助中心排查；需要人工跟进的，登录后提交工单，管理员会在工单里回复。
                </div>
                <div className='mt-3 flex flex-wrap gap-2'>
                  <Link
                    to='/support'
                    className='inline-flex items-center gap-1.5 rounded-lg bg-primary px-3 py-2 text-xs font-medium text-primary-foreground shadow-sm transition-colors hover:bg-primary/90'
                  >
                    <LifeBuoy className='size-3.5' />
                    提交工单
                  </Link>
                  <Link
                    to='/help'
                    className='inline-flex items-center gap-1.5 rounded-lg border border-border bg-card px-3 py-2 text-xs transition-colors hover:bg-accent'
                  >
                    帮助中心
                  </Link>
                </div>
              </div>
            </div>
          </>
        )}
      </PageTransition>
    </PublicLayout>
  )
}
