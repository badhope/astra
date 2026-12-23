import {
  Activity,
  AlertTriangle,
  Bell,
  CheckCircle2,
  Clock,
  Cpu,
  Loader2,
  RefreshCw,
  Server,
  Zap,
} from 'lucide-react'
import type { ReactNode } from 'react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { api } from '@/lib/api'

import { AgentResourcesCard } from './agent-resources-card'

function unwrap(res: any) {
  const body = res?.data ?? res
  return body?.data ?? body
}

function errMsg(e: any): string {
  return e?.response?.data?.message || e?.message || '请求失败'
}

function fmtTime(sec?: number) {
  if (!sec) return '—'
  const d = new Date(sec * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

function fmtDuration(sec?: number) {
  const n = Math.max(0, Math.floor(Number(sec) || 0))
  if (n < 60) return `${n} 秒`
  const m = Math.floor(n / 60)
  const s = n % 60
  if (m < 60) return s ? `${m} 分 ${s} 秒` : `${m} 分钟`
  const h = Math.floor(m / 60)
  const rm = m % 60
  return rm ? `${h} 小时 ${rm} 分` : `${h} 小时`
}

const ALERT_LABELS: Record<string, string> = {
  workers_offline: '无在线 Worker',
  workers_stale: 'Worker 心跳超时',
  stale_leases: '任务租约过期',
  queue_wait: '排队等待超时',
  orphan_running: '运行任务无归属',
}

function alertLabel(key?: string) {
  if (!key) return '—'
  return ALERT_LABELS[key] || key
}

function StatCard(props: {
  icon: ReactNode
  label: string
  value: React.ReactNode
  hint?: string
  tone?: 'default' | 'danger' | 'good'
}) {
  const toneClass =
    props.tone === 'danger'
      ? 'text-red-600 dark:text-red-400'
      : props.tone === 'good'
        ? 'text-emerald-600 dark:text-emerald-400'
        : ''
  return (
    <Card className='p-3.5'>
      <div className='text-muted-foreground flex items-center gap-1.5 text-xs'>
        {props.icon}
        <span>{props.label}</span>
      </div>
      <div className={`mt-2 text-2xl font-semibold tabular-nums ${toneClass}`}>
        {props.value}
      </div>
      {props.hint ? <div className='text-muted-foreground mt-1 text-[11px]'>{props.hint}</div> : null}
    </Card>
  )
}

export function AgentOpsTab() {
  const [data, setData] = useState<any | null>(null)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [evaluating, setEvaluating] = useState(false)
  const [loadError, setLoadError] = useState('')

  const load = useCallback(async (manual = false) => {
    if (manual) setRefreshing(true)
    try {
      const res = await api.get('/api/xj/agent/queue/workers')
      setData(unwrap(res))
      setLoadError('')
    } catch (e) {
      const msg = errMsg(e)
      setLoadError(msg)
      if (manual) toast.error('加载 Agent 调度信息失败：' + msg)
    } finally {
      setLoading(false)
      if (manual) setRefreshing(false)
    }
  }, [])

  useEffect(() => {
    void load()
    const timer = window.setInterval(() => {
      void load()
    }, 10000)
    return () => window.clearInterval(timer)
  }, [load])

  const evaluateNow = async () => {
    setEvaluating(true)
    try {
      const res = await api.post('/api/xj/agent/queue/alerts/evaluate')
      setData(unwrap(res))
      setLoadError('')
      toast.success('已立即评估队列告警并刷新状态')
    } catch (e) {
      toast.error('触发告警评估失败：' + errMsg(e))
    } finally {
      setEvaluating(false)
    }
  }

  const stats = data?.queue_stats || {}
  const workers: any[] = Array.isArray(data?.workers) ? data.workers : []
  const alerts: string[] = Array.isArray(data?.alerts) ? data.alerts : []
  const alertStates: any[] = Array.isArray(data?.alert_states) ? data.alert_states : []
  const workersOnline = Number(data?.workers_online ?? stats.workers_online ?? 0)
  const workersTotal = Number(data?.workers_total ?? stats.workers_total ?? 0)
  const workersStale = Number(data?.workers_stale ?? stats.workers_stale ?? 0)
  const queued = Number(stats.queued ?? 0)
  const running = Number(stats.running ?? 0)
  const waitingApproval = Number(stats.waiting_approval ?? 0)
  const staleLeases = Number(stats.stale_leases ?? 0)
  const oldestQueued = Number(stats.oldest_queued_seconds ?? 0)
  const queueThreshold = Number(data?.queue_alert_seconds ?? data?.oldest_queued_alert_seconds ?? 120)
  const cooldown = Number(data?.alert_cooldown_seconds ?? 1800)
  const evalInterval = Number(data?.alert_eval_seconds ?? 30)
  const channels = Number(data?.notify_channels_configured ?? 0)
  const activeStates = useMemo(() => alertStates.filter((s) => s?.active), [alertStates])

  if (loading && !data) {
    return (
      <div className='text-muted-foreground flex items-center justify-center gap-2 py-16 text-sm'>
        <Loader2 className='size-4 animate-spin' /> 正在加载 Agent 调度信息…
      </div>
    )
  }

  return (
    <div className='flex flex-col gap-4'>
      <div className='flex flex-wrap items-start justify-between gap-3'>
        <div>
          <div className='flex items-center gap-2 text-base font-semibold'>
            <Activity className='size-4' /> Agent 调度与队列治理
          </div>
          <div className='text-muted-foreground mt-1 text-xs'>
            查看 Worker 在线状态、任务队列、过期租约与告警通知闭环；每 10 秒自动刷新。
          </div>
        </div>
        <div className='flex flex-wrap items-center gap-2'>
          <span className='text-muted-foreground hidden text-[11px] sm:inline'>
            更新于 {fmtTime(data?.server_time)}
          </span>
          <Button
            variant='outline'
            size='sm'
            onClick={() => void load(true)}
            disabled={refreshing}
          >
            {refreshing ? <Loader2 className='animate-spin' /> : <RefreshCw />} 刷新
          </Button>
          <Button size='sm' onClick={() => void evaluateNow()} disabled={evaluating}>
            {evaluating ? <Loader2 className='animate-spin' /> : <Zap />} 立即评估告警
          </Button>
        </div>
      </div>

      {loadError ? (
        <div className='flex items-center gap-2 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900/50 dark:bg-red-950/30 dark:text-red-300'>
          <AlertTriangle className='size-4 shrink-0' />
          加载出错：{loadError}
        </div>
      ) : null}

      <div className='grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-4'>
        <StatCard
          icon={<Server className='size-3.5' />}
          label='在线 Worker'
          value={`${workersOnline} / ${workersTotal}`}
          hint={workersOnline === 0 ? '没有在线 Worker，新任务不会被调度' : `心跳阈值 ${data?.worker_online_seconds ?? 30} 秒`}
          tone={workersOnline === 0 ? 'danger' : 'good'}
        />
        <StatCard
          icon={<AlertTriangle className='size-3.5' />}
          label='失联 Worker'
          value={workersStale}
          hint={workersStale > 0 ? '可在下方 Worker 表核对；历史记录 7 天自动清理' : '心跳全部正常'}
          tone={workersStale > 0 ? 'danger' : 'good'}
        />
        <StatCard
          icon={<Clock className='size-3.5' />}
          label='排队 / 运行中'
          value={`${queued} / ${running}`}
          hint={`等待审批 ${waitingApproval} · 活跃任务 ${Number(stats.active_total ?? 0)}`}
          tone={queued > 0 && oldestQueued >= queueThreshold ? 'danger' : 'default'}
        />
        <StatCard
          icon={<Cpu className='size-3.5' />}
          label='最老排队时长'
          value={fmtDuration(oldestQueued)}
          hint={`告警阈值 ${fmtDuration(queueThreshold)}`}
          tone={oldestQueued >= queueThreshold && queued > 0 ? 'danger' : 'default'}
        />
        <StatCard
          icon={<AlertTriangle className='size-3.5' />}
          label='过期租约'
          value={staleLeases}
          hint={staleLeases > 0 ? '等待 Worker 自动回收/续跑（租约 90 秒）' : '没有过期租约'}
          tone={staleLeases > 0 ? 'danger' : 'good'}
        />
        <StatCard
          icon={<Bell className='size-3.5' />}
          label='告警通知通道'
          value={channels}
          hint={channels > 0 ? `冷却 ${fmtDuration(cooldown)} · 每 ${fmtDuration(evalInterval)} 评估` : '尚未配置通道（超管在“Agent 集成”中设置）'}
          tone={channels > 0 ? 'good' : 'default'}
        />
        <StatCard
          icon={<Activity className='size-3.5' />}
          label='当前活跃告警'
          value={activeStates.length}
          hint={activeStates.length > 0 ? '告警触发/恢复会自动推送到通知通道' : '队列治理状态健康'}
          tone={activeStates.length > 0 ? 'danger' : 'good'}
        />
        <StatCard
          icon={<CheckCircle2 className='size-3.5' />}
          label='告警冷却 / 评估间隔'
          value={`${fmtDuration(cooldown)}`}
          hint={`后台每 ${fmtDuration(evalInterval)} 评估一次，同告警冷却期内不重复推送`}
        />
      </div>

      <AgentResourcesCard />

      <Card className='p-4'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <div className='flex items-center gap-2 text-sm font-medium'>
            {alerts.length > 0 ? (
              <AlertTriangle className='size-4 text-red-500' />
            ) : (
              <CheckCircle2 className='size-4 text-emerald-500' />
            )}
            当前队列治理告警
          </div>
          <span className='text-muted-foreground text-[11px]'>
            共 {alerts.length} 条
          </span>
        </div>
        {alerts.length === 0 ? (
          <div className='text-muted-foreground mt-3 text-xs'>当前没有队列治理告警，Worker 与队列状态正常。</div>
        ) : (
          <ul className='mt-3 space-y-2'>
            {alerts.map((msg, idx) => (
              <li
                key={idx}
                className='flex items-start gap-2 rounded-lg border border-amber-200 bg-amber-50/60 px-3 py-2 text-xs text-amber-900 dark:border-amber-900/40 dark:bg-amber-950/20 dark:text-amber-200'
              >
                <AlertTriangle className='mt-0.5 size-3.5 shrink-0' />
                <span className='break-all'>{msg}</span>
              </li>
            ))}
          </ul>
        )}
      </Card>

      <Card className='p-4'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <div className='flex items-center gap-2 text-sm font-medium'>
            <Bell className='size-4' /> 告警状态与推送记录
          </div>
          <span className='text-muted-foreground text-[11px]'>
            活跃 {activeStates.length} · 最近 {alertStates.length} 条
          </span>
        </div>
        <div className='mt-3 overflow-x-auto'>
          <table className='w-full min-w-[760px] text-left text-xs'>
            <thead className='text-muted-foreground border-b'>
              <tr>
                <th className='py-2 pr-3 font-medium'>告警项</th>
                <th className='py-2 pr-3 font-medium'>状态</th>
                <th className='py-2 pr-3 font-medium'>最新文案</th>
                <th className='py-2 pr-3 font-medium'>开始时间</th>
                <th className='py-2 pr-3 font-medium'>最近通知</th>
                <th className='py-2 pr-3 font-medium'>恢复时间</th>
              </tr>
            </thead>
            <tbody>
              {alertStates.length === 0 ? (
                <tr>
                  <td colSpan={6} className='text-muted-foreground py-6 text-center'>
                    暂无告警状态记录；后台评估后会自动写入。
                  </td>
                </tr>
              ) : (
                alertStates.map((st) => (
                  <tr key={st.alert_key} className='border-b last:border-0'>
                    <td className='py-2 pr-3'>
                      <div className='font-medium'>{alertLabel(st.alert_key)}</div>
                      <div className='text-muted-foreground font-mono text-[10px]'>{st.alert_key}</div>
                    </td>
                    <td className='py-2 pr-3'>
                      {st.active ? (
                        <span className='inline-flex items-center gap-1 rounded-full bg-red-100 px-2 py-0.5 text-[11px] font-medium text-red-700 dark:bg-red-950/50 dark:text-red-300'>
                          <span className='size-1.5 rounded-full bg-red-500' /> 活跃
                        </span>
                      ) : (
                        <span className='inline-flex items-center gap-1 rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-950/50 dark:text-emerald-300'>
                          <span className='size-1.5 rounded-full bg-emerald-500' /> 已恢复
                        </span>
                      )}
                    </td>
                    <td className='max-w-[280px] py-2 pr-3 break-words'>{st.message || '—'}</td>
                    <td className='text-muted-foreground py-2 pr-3 whitespace-nowrap'>{fmtTime(st.since)}</td>
                    <td className='text-muted-foreground py-2 pr-3 whitespace-nowrap'>{fmtTime(st.last_notified_at)}</td>
                    <td className='text-muted-foreground py-2 pr-3 whitespace-nowrap'>{fmtTime(st.resolved_at)}</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </Card>

      <Card className='p-4'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <div className='flex items-center gap-2 text-sm font-medium'>
            <Server className='size-4' /> Worker 实例
          </div>
          <span className='text-muted-foreground text-[11px]'>
            在线 {workersOnline} / 总数 {workersTotal} / 失联 {workersStale}
          </span>
        </div>
        <div className='mt-3 overflow-x-auto'>
          <table className='w-full min-w-[820px] text-left text-xs'>
            <thead className='text-muted-foreground border-b'>
              <tr>
                <th className='py-2 pr-3 font-medium'>Worker ID</th>
                <th className='py-2 pr-3 font-medium'>主机 / PID</th>
                <th className='py-2 pr-3 font-medium'>状态</th>
                <th className='py-2 pr-3 font-medium'>运行中任务</th>
                <th className='py-2 pr-3 font-medium'>最近心跳</th>
                <th className='py-2 pr-3 font-medium'>启动时间</th>
              </tr>
            </thead>
            <tbody>
              {workers.length === 0 ? (
                <tr>
                  <td colSpan={6} className='text-muted-foreground py-6 text-center'>
                    暂无 Worker 记录。
                  </td>
                </tr>
              ) : (
                workers.map((w) => (
                  <tr key={w.worker_id} className='border-b last:border-0'>
                    <td className='py-2 pr-3 font-mono text-[11px] break-all'>{w.worker_id}</td>
                    <td className='text-muted-foreground py-2 pr-3'>
                      {w.hostname || '—'} / {w.pid ?? '—'}
                    </td>
                    <td className='py-2 pr-3'>
                      {w.online ? (
                        <span className='inline-flex items-center gap-1 rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-950/50 dark:text-emerald-300'>
                          <span className='size-1.5 rounded-full bg-emerald-500' /> 在线
                        </span>
                      ) : (
                        <span className='inline-flex items-center gap-1 rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300'>
                          <span className='size-1.5 rounded-full bg-slate-400' /> 失联
                        </span>
                      )}
                    </td>
                    <td className='py-2 pr-3 tabular-nums'>{Number(w.running_tasks || 0)}</td>
                    <td className='text-muted-foreground py-2 pr-3 whitespace-nowrap'>
                      {fmtTime(w.last_heartbeat_at)}
                      <span className='ml-1 text-[10px]'>
                        ({fmtDuration(Number(data?.server_time || 0) - Number(w.last_heartbeat_at || 0))} 前)
                      </span>
                    </td>
                    <td className='text-muted-foreground py-2 pr-3 whitespace-nowrap'>{fmtTime(w.started_at)}</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </Card>

      <div className='text-muted-foreground text-[11px] leading-relaxed'>
        通知通道复用“Agent 集成 → 通知通道”（飞书 / 企业微信 / 钉钉 / Webhook）。队列告警由后台每{' '}
        {fmtDuration(evalInterval)} 评估一次；同一条告警在 {fmtDuration(cooldown)} 冷却期内不重复推送，恢复时发送一次恢复通知。
        可用环境变量：<span className='font-mono'>XJ_AGENT_ALERT_COOLDOWN_SECONDS</span>、
        <span className='font-mono'>XJ_AGENT_ALERT_EVAL_SECONDS</span>、
        <span className='font-mono'>XJ_AGENT_DRAIN_TIMEOUT_SECONDS</span>。
      </div>
    </div>
  )
}
