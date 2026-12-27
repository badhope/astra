import {
  AlertTriangle,
  CheckCircle2,
  ChevronRight,
  Clock,
  Download,
  ExternalLink,
  FileText,
  Inbox,
  Loader2,
  Play,
  RefreshCw,
  Search,
  ShieldAlert,
  Square,
  XCircle,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout/components/section-page-layout'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { authHeaders, agentJson } from '@/features/xj-chat/agent-json'
import type { AgentStep, AgentTask } from '@/features/xj-chat/agent'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

type StatusFilter = 'all' | 'active' | 'waiting_approval' | 'done' | 'failed' | 'stopped'

const STATUS_META: Record<
  string,
  { label: string; tone: string; dot: string; icon: typeof Clock; spin?: boolean }
> = {
  queued: { label: '排队中', tone: 'text-slate-600 bg-slate-500/10', dot: 'bg-slate-400', icon: Clock },
  running: { label: '运行中', tone: 'text-sky-700 bg-sky-500/10', dot: 'bg-sky-500', icon: Loader2, spin: true },
  waiting_approval: { label: '待审批', tone: 'text-amber-700 bg-amber-500/10', dot: 'bg-amber-500', icon: ShieldAlert },
  done: { label: '已完成', tone: 'text-emerald-700 bg-emerald-500/10', dot: 'bg-emerald-500', icon: CheckCircle2 },
  failed: { label: '失败', tone: 'text-rose-700 bg-rose-500/10', dot: 'bg-rose-500', icon: XCircle },
  stopped: { label: '已停止', tone: 'text-muted-foreground bg-muted', dot: 'bg-muted-foreground/40', icon: Square },
}

const FILTERS: Array<{ key: StatusFilter; label: string }> = [
  { key: 'all', label: '全部' },
  { key: 'active', label: '进行中' },
  { key: 'waiting_approval', label: '待审批' },
  { key: 'done', label: '已完成' },
  { key: 'failed', label: '失败' },
  { key: 'stopped', label: '已停止' },
]

function statusMeta(status: string) {
  return STATUS_META[status] || { label: status || '未知', tone: 'text-muted-foreground bg-muted', dot: 'bg-muted-foreground/40', icon: Clock }
}

function isActive(status: string) {
  return status === 'queued' || status === 'running' || status === 'waiting_approval'
}

function fmtCost(q?: number) {
  const cny = ((q || 0) / 500000) * 7.3
  if (!cny) return '¥0'
  if (cny < 0.01) return '¥' + cny.toFixed(4)
  return '¥' + cny.toFixed(2)
}

function fmtSize(n?: number) {
  const v = Number(n || 0)
  if (v < 1024) return `${v} B`
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB`
  return `${(v / 1024 / 1024).toFixed(1)} MB`
}

function relativeTime(ts?: number) {
  if (!ts) return ''
  const diff = Math.max(0, Date.now() / 1000 - ts)
  if (diff < 60) return '刚刚'
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`
  if (diff < 86400 * 7) return `${Math.floor(diff / 86400)} 天前`
  const d = new Date(ts * 1000)
  return `${d.getMonth() + 1} 月 ${d.getDate()} 日 ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

function fullTime(ts?: number) {
  if (!ts) return '—'
  const d = new Date(ts * 1000)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

function taskTitle(task: AgentTask) {
  const title = (task.title || '').trim()
  if (title) return title
  const first = (task.prompt || '').trim().split('\n').find((line) => line.trim())
  return first ? first.slice(0, 80) : `任务 #${task.id}`
}

async function stopTask(taskId: number): Promise<{ ok: boolean; message?: string; task?: AgentTask }> {
  const r = await agentJson<{ task?: AgentTask }>(`/api/xj/agent/tasks/${taskId}/stop`, { method: 'POST' })
  return { ok: r.ok, message: r.message, task: r.data?.task }
}

async function fetchTaskDetail(taskId: number): Promise<{ ok: boolean; task?: AgentTask; message?: string }> {
  const r = await agentJson<AgentTask>(`/api/xj/agent/tasks/${taskId}`)
  return { ok: r.ok, task: r.data, message: r.message }
}

async function downloadArtifact(taskId: number, name: string): Promise<boolean> {
  try {
    const headers = await authHeaders()
    const res = await fetch(`/api/xj/agent/tasks/${taskId}/artifacts/${encodeURIComponent(name)}`, { headers })
    if (!res.ok) return false
    const blob = await res.blob()
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = name
    a.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 3000)
    return true
  } catch {
    return false
  }
}

export function AgentTasksPage() {
  const user = useAuthStore((s) => s.auth.user)
  const [tasks, setTasks] = useState<AgentTask[]>([])
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [error, setError] = useState('')
  const [filter, setFilter] = useState<StatusFilter>('all')
  const [query, setQuery] = useState('')
  const [stoppingId, setStoppingId] = useState<number | null>(null)
  const [confirmStopId, setConfirmStopId] = useState<number | null>(null)
  const [detail, setDetail] = useState<AgentTask | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [detailId, setDetailId] = useState<number | null>(null)
  const [detailError, setDetailError] = useState('')
  const [downloading, setDownloading] = useState<string | null>(null)
  const [actionBusy, setActionBusy] = useState<string | null>(null)

  const load = useCallback(
    async (silent = false) => {
      if (!user?.id) {
        setLoading(false)
        return
      }
      if (silent) setRefreshing(true)
      else setLoading(true)
      try {
        const r = await agentJson<{ tasks: AgentTask[] }>('/api/xj/agent/tasks?limit=100')
        if (!r.ok || !r.data) {
          setError(r.message || '读取任务失败')
          if (!silent) setTasks([])
          return
        }
        const list = Array.isArray(r.data.tasks) ? r.data.tasks : []
        setTasks(list)
        setError('')
      } finally {
        setLoading(false)
        setRefreshing(false)
      }
    },
    [user?.id]
  )

  useEffect(() => {
    void load()
  }, [load])

  useEffect(() => {
    const hasActive = tasks.some((t) => isActive(t.status))
    if (!hasActive) return
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') void load(true)
    }, 12000)
    return () => window.clearInterval(timer)
  }, [load, tasks])

  const counts = useMemo(() => {
    const base: Record<StatusFilter, number> = {
      all: tasks.length,
      active: 0,
      waiting_approval: 0,
      done: 0,
      failed: 0,
      stopped: 0,
    }
    for (const t of tasks) {
      if (isActive(t.status)) base.active += 1
      if (t.status === 'waiting_approval') base.waiting_approval += 1
      else if (t.status === 'done') base.done += 1
      else if (t.status === 'failed') base.failed += 1
      else if (t.status === 'stopped') base.stopped += 1
    }
    return base
  }, [tasks])

  const totalCost = useMemo(() => tasks.reduce((sum, t) => sum + Number(t.cost_quota || 0), 0), [tasks])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return tasks.filter((t) => {
      if (filter === 'active' && !isActive(t.status)) return false
      if (filter !== 'all' && filter !== 'active' && t.status !== filter) return false
      if (!q) return true
      return [taskTitle(t), t.prompt, t.model, t.group, t.project_name || '', String(t.id)]
        .join('\n')
        .toLowerCase()
        .includes(q)
    })
  }, [filter, query, tasks])

  const handleStop = async (taskId: number) => {
    if (confirmStopId !== taskId) {
      setConfirmStopId(taskId)
      window.setTimeout(() => setConfirmStopId((cur) => (cur === taskId ? null : cur)), 4000)
      return
    }
    setConfirmStopId(null)
    setStoppingId(taskId)
    const r = await stopTask(taskId)
    setStoppingId(null)
    if (!r.ok) {
      toast.error(r.message || '停止任务失败')
      return
    }
    toast.success(`任务 #${taskId} 已停止`)
    setTasks((prev) =>
      prev.map((t) =>
        t.id === taskId
          ? { ...t, status: 'stopped', error: '已手动停止', ...(r.task || {}) }
          : t
      )
    )
    if (detail?.id === taskId) {
      setDetail((cur) => (cur ? { ...cur, status: 'stopped', error: '已手动停止', ...(r.task || {}) } : cur))
    }
  }

  const openDetail = async (taskId: number) => {
    setDetailId(taskId)
    setDetailError('')
    setDetail(null)
    setDetailLoading(true)
    const r = await fetchTaskDetail(taskId)
    setDetailLoading(false)
    if (!r.ok || !r.task) {
      setDetailError(r.message || '读取任务详情失败')
      return
    }
    setDetail(r.task)
  }

  const closeDetail = () => {
    setDetailId(null)
    setDetail(null)
    setDetailError('')
    setDetailLoading(false)
    setActionBusy(null)
  }

  const replaceTask = (task: AgentTask) => {
    setTasks((prev) => prev.map((t) => (t.id === task.id ? { ...t, ...task } : t)))
    setDetail((cur) => (cur && cur.id === task.id ? { ...cur, ...task } : cur))
  }

  const handleDecision = async (taskId: number, decision: 'approve' | 'deny', remember = false) => {
    const busyKey = remember ? 'remember' : decision
    setActionBusy(busyKey)
    const r = await agentJson<AgentTask>(`/api/xj/agent/tasks/${taskId}/approval`, {
      method: 'POST',
      body: JSON.stringify({ decision, remember }),
    })
    setActionBusy(null)
    if (!r.ok || !r.data) {
      toast.error(r.message || '审批失败')
      return
    }
    replaceTask(r.data)
    toast.success(decision === 'approve' ? (remember ? '已批准，本任务后续同类工具将自动放行' : '已批准，任务继续执行') : '已拒绝，模型将调整方案')
  }

  const handleAnswer = async (taskId: number, answer: string) => {
    const text = answer.trim()
    if (!text) {
      toast.info('请先填写回答')
      return
    }
    setActionBusy('answer')
    const r = await agentJson<AgentTask>(`/api/xj/agent/tasks/${taskId}/answer`, {
      method: 'POST',
      body: JSON.stringify({ answer: text }),
    })
    setActionBusy(null)
    if (!r.ok || !r.data) {
      toast.error(r.message || '提交回答失败')
      return
    }
    replaceTask(r.data)
    toast.success('已回答，任务继续执行')
  }

  const handleRerun = async (task: AgentTask) => {
    setActionBusy('rerun')
    const maxCost = task.max_cost_quota && task.max_cost_quota > 0 ? Math.round((task.max_cost_quota / 68493) * 100) / 100 : 0
    const body: Record<string, unknown> = {
      prompt: task.prompt,
      model: task.model,
      group: task.group,
      title: task.title || undefined,
      confirmed: true,
      max_cost: maxCost,
      permission_mode: task.permission_mode || 'build',
      project_id: task.project_id || 0,
    }
    if (task.group === 'provider') body.access_mode = 'provider'
    if (task.goal_mode) {
      body.goal_mode = true
      body.goal = task.goal || ''
      body.acceptance_criteria = task.acceptance_criteria || ''
    }
    if (task.network_allowlist && task.network_allowlist.length > 0) body.network_allowlist = task.network_allowlist
    const r = await agentJson<AgentTask>('/api/xj/agent/tasks', {
      method: 'POST',
      body: JSON.stringify(body),
    })
    setActionBusy(null)
    if (!r.ok || !r.data) {
      toast.error(r.message || '再次运行失败')
      return
    }
    const fresh = r.data
    setTasks((prev) => [fresh, ...prev.filter((t) => t.id !== fresh.id)])
    setDetail(fresh)
    setDetailId(fresh.id)
    toast.success(`已创建新任务 #${fresh.id}`)
  }

  const handleDownload = async (taskId: number, name: string) => {
    setDownloading(name)
    const ok = await downloadArtifact(taskId, name)
    setDownloading(null)
    if (!ok) toast.error(`下载「${name}」失败`)
  }

  if (!user?.id) return null

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>Agent 任务</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='mx-auto w-full max-w-[1040px] px-4 pb-10 pt-4 sm:px-6 sm:pt-6'>
          <header className='flex flex-wrap items-start justify-between gap-3'>
            <div className='min-w-0'>
              <div className='flex items-center gap-2 text-[11px] font-semibold tracking-[0.14em] text-muted-foreground uppercase'>
                <span>ASTRA AGENT TASKS</span>
                {counts.active > 0 ? (
                  <span className='inline-flex items-center gap-1 rounded-full bg-sky-500/10 px-2 py-0.5 text-[10px] font-semibold tracking-normal text-sky-700'>
                    <span className='size-1.5 animate-pulse rounded-full bg-sky-500' />
                    {counts.active} 个进行中
                  </span>
                ) : null}
              </div>
              <h1 className='mt-1.5 text-xl font-semibold tracking-tight sm:text-2xl'>Agent 任务中心</h1>
              <p className='mt-1 max-w-2xl text-sm leading-6 text-muted-foreground'>
                跨项目查看你参与的 Agent 任务：排队、运行、待审批和终态一目了然；可以直接查看结果与产物，或停止仍在运行的任务。
              </p>
            </div>
            <div className='flex shrink-0 items-center gap-2'>
              <Button
                size='sm'
                variant='outline'
                className='h-8 px-2.5'
                onClick={() => void load(true)}
                disabled={loading || refreshing}
                aria-label='刷新任务列表'
              >
                <RefreshCw className={cn('size-4', refreshing && 'animate-spin')} />
              </Button>
              <Button size='sm' className='h-8' render={<a href='/?view=chat' />}>
                <Play className='size-4' />
                新建任务
              </Button>
            </div>
          </header>

          <div className='mt-5 grid grid-cols-2 gap-2.5 sm:grid-cols-5'>
            {[
              { label: '全部任务', value: counts.all, hint: `最近 ${Math.min(tasks.length, 100)} 条` },
              { label: '进行中', value: counts.active, hint: '排队 / 运行 / 待审批' },
              { label: '待审批', value: counts.waiting_approval, hint: counts.waiting_approval ? '需要你确认' : '暂无待办' },
              { label: '已完成', value: counts.done, hint: counts.failed ? `${counts.failed} 个失败` : '流程正常' },
              { label: '累计消耗', value: fmtCost(totalCost), hint: '仅统计本列表' },
            ].map((item) => (
              <div key={item.label} className='rounded-2xl border border-border/60 bg-card/70 px-3.5 py-3 shadow-sm'>
                <div className='text-[11px] font-medium text-muted-foreground'>{item.label}</div>
                <div className='mt-1 text-lg font-semibold tracking-tight'>{item.value}</div>
                <div className='mt-0.5 truncate text-[10px] text-muted-foreground/80'>{item.hint}</div>
              </div>
            ))}
          </div>

          <div className='mt-5 flex flex-col gap-2.5 border-b border-border/60 pb-2.5 sm:flex-row sm:items-center sm:justify-between'>
            <div className='flex flex-wrap items-center gap-1.5'>
              {FILTERS.map((item) => (
                <button
                  key={item.key}
                  type='button'
                  onClick={() => setFilter(item.key)}
                  className={cn(
                    'inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium transition-colors',
                    filter === item.key
                      ? 'bg-[var(--xjv-ink)] text-[var(--xjv-surface)]'
                      : 'text-muted-foreground hover:bg-muted'
                  )}
                >
                  {item.label}
                  <span className='rounded-full bg-black/5 px-1.5 text-[10px] dark:bg-white/15'>{counts[item.key]}</span>
                </button>
              ))}
            </div>
            <div className='relative w-full sm:w-64'>
              <Search className='pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground' />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder='搜索任务、模型、项目或编号'
                aria-label='搜索任务'
                className='h-8 w-full rounded-full border border-border bg-background pl-8 pr-3 text-xs outline-none transition-colors placeholder:text-muted-foreground focus:border-primary/50'
              />
            </div>
          </div>

          {loading ? (
            <div className='space-y-2.5 pt-4'>
              {[0, 1, 2, 3].map((i) => (
                <div key={i} className='h-[92px] animate-pulse rounded-2xl border border-border/50 bg-muted/40' />
              ))}
            </div>
          ) : error ? (
            <div className='mt-6 rounded-2xl border border-destructive/25 bg-destructive/5 px-5 py-10 text-center'>
              <AlertTriangle className='mx-auto size-7 text-destructive/70' />
              <div className='mt-2 text-sm font-medium'>{error}</div>
              <Button size='sm' variant='outline' className='mt-3' onClick={() => void load()}>
                重新加载
              </Button>
            </div>
          ) : filtered.length === 0 ? (
            <div className='mt-6 rounded-2xl border border-dashed border-border bg-card/40 px-5 py-14 text-center'>
              <Inbox className='mx-auto size-8 text-muted-foreground/60' />
              <div className='mt-3 text-sm font-medium'>
                {tasks.length === 0 ? '还没有 Agent 任务' : '没有符合条件的任务'}
              </div>
              <p className='mx-auto mt-1 max-w-sm text-xs leading-5 text-muted-foreground'>
                {tasks.length === 0
                  ? '在对话页切换到 Agent 模式，描述你要完成的编码或文档任务，运行记录会出现在这里。'
                  : '换个状态筛选或搜索关键词试试。'}
              </p>
              {tasks.length === 0 ? (
                <Button size='sm' className='mt-4' render={<a href='/?view=chat' />}>
                  去创建第一个任务
                </Button>
              ) : null}
            </div>
          ) : (
            <div className='mt-3 space-y-2.5'>
              {filtered.map((task) => {
                const meta = statusMeta(task.status)
                const Icon = meta.icon
                const active = isActive(task.status)
                return (
                  <article
                    key={task.id}
                    className={cn(
                      'group rounded-2xl border bg-card/75 p-3.5 shadow-sm transition-colors sm:p-4',
                      active ? 'border-primary/25 ring-1 ring-primary/5' : 'border-border/55'
                    )}
                  >
                    <div className='flex items-start gap-3'>
                      <span className={cn('mt-0.5 inline-flex size-9 shrink-0 items-center justify-center rounded-xl', meta.tone)}>
                        <Icon className={cn('size-[17px]', meta.spin && 'animate-spin')} />
                      </span>
                      <div className='min-w-0 flex-1'>
                        <div className='flex flex-wrap items-center gap-x-2 gap-y-1'>
                          <span className={cn('inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-semibold', meta.tone)}>
                            {meta.label}
                          </span>
                          <span className='text-[11px] text-muted-foreground'>#{task.id}</span>
                          {task.project_name ? (
                            <>
                              <span className='text-[11px] text-muted-foreground/60'>·</span>
                              <span className='truncate text-[11px] text-muted-foreground'>项目：{task.project_name}</span>
                            </>
                          ) : null}
                          <time className='text-[11px] text-muted-foreground' title={fullTime(task.created_at)}>
                            {relativeTime(task.created_at)}
                          </time>
                        </div>
                        <button
                          type='button'
                          onClick={() => void openDetail(task.id)}
                          className='mt-1.5 block w-full text-left'
                        >
                          <div className='truncate text-sm font-semibold text-foreground'>{taskTitle(task)}</div>
                          {task.prompt ? (
                            <p className='mt-0.5 line-clamp-2 text-xs leading-5 text-muted-foreground'>{task.prompt}</p>
                          ) : null}
                        </button>
                        {task.status === 'failed' && task.error ? (
                          <p className='mt-1.5 line-clamp-2 rounded-lg bg-rose-500/5 px-2 py-1 text-[11px] leading-5 text-rose-700'>
                            {task.error}
                          </p>
                        ) : null}
                        {task.status === 'waiting_approval' ? (
                          <p className='mt-1.5 rounded-lg bg-amber-500/10 px-2 py-1 text-[11px] leading-5 text-amber-800'>
                            任务等待你的确认或补充，打开详情查看，或前往对话处理。
                          </p>
                        ) : null}
                        <div className='mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-muted-foreground'>
                          {task.model ? <span className='truncate'>模型 {task.model}</span> : null}
                          <span>{Number(task.step_count || 0)} 步</span>
                          <span>花费 {fmtCost(task.cost_quota)}</span>
                          {task.artifacts?.length ? <span>{task.artifacts.length} 个产物</span> : null}
                          {task.result && task.status === 'done' ? (
                            <span className='truncate text-emerald-700/80'>结果已生成</span>
                          ) : null}
                        </div>
                      </div>
                      <div className='flex shrink-0 flex-col items-end gap-1.5 sm:flex-row sm:items-center'>
                        <Button size='sm' variant='outline' className='h-8 rounded-full px-3 text-xs' onClick={() => void openDetail(task.id)}>
                          详情
                          <ChevronRight className='size-3.5' />
                        </Button>
                        {active ? (
                          <Button
                            size='sm'
                            variant='outline'
                            className={cn(
                              'h-8 rounded-full px-3 text-xs',
                              confirmStopId === task.id && 'border-destructive/40 text-destructive hover:text-destructive'
                            )}
                            disabled={stoppingId === task.id}
                            onClick={() => void handleStop(task.id)}
                          >
                            {stoppingId === task.id ? <Loader2 className='size-3.5 animate-spin' /> : <Square className='size-3' />}
                            {confirmStopId === task.id ? '再点一次停止' : '停止'}
                          </Button>
                        ) : (
                          <Button size='sm' className='h-8 rounded-full px-3 text-xs' render={<a href={`/?view=chat&task=${task.id}`} />}>
                            打开对话
                            <ExternalLink className='size-3' />
                          </Button>
                        )}
                      </div>
                    </div>
                  </article>
                )
              })}
              <p className='pt-2 text-center text-[11px] text-muted-foreground'>
                只展示最近 100 条你本人或所在团队项目可访问的任务
              </p>
            </div>
          )}

        <Dialog open={detailId !== null} onOpenChange={(open) => { if (!open) closeDetail() }}>
          <DialogContent className='gap-0 overflow-hidden rounded-3xl p-0 sm:max-w-2xl'>
          <DialogHeader className='border-b border-border px-5 py-4 sm:px-6'>
            <DialogTitle className='flex items-center gap-2 text-base font-semibold'>
              {detail ? taskTitle(detail) : detailLoading ? '加载任务详情…' : '任务详情'}
            </DialogTitle>
            <DialogDescription className='text-xs leading-relaxed'>
              {detail
                ? `任务 #${detail.id} · ${statusMeta(detail.status).label} · ${fullTime(detail.created_at)}`
                : '读取任务内容、步骤与产物'}
            </DialogDescription>
          </DialogHeader>
          <div className='max-h-[72dvh] overflow-y-auto px-5 py-4 sm:px-6'>
            {detailLoading ? (
              <div className='space-y-2.5 py-2'>
                {[0, 1, 2].map((i) => (
                  <div key={i} className='h-20 animate-pulse rounded-2xl bg-muted/50' />
                ))}
              </div>
            ) : detailError ? (
              <div className='rounded-2xl border border-destructive/25 bg-destructive/5 px-4 py-8 text-center text-sm text-destructive'>
                {detailError}
              </div>
            ) : detail ? (
              <TaskDetail
                task={detail}
                onDownload={handleDownload}
                downloading={downloading}
                actionBusy={actionBusy}
                onDecision={(decision, remember) => void handleDecision(detail.id, decision, remember)}
                onAnswer={(answer) => void handleAnswer(detail.id, answer)}
                onRerun={() => void handleRerun(detail)}
              />
            ) : null}
          </div>
          </DialogContent>
        </Dialog>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}

function TaskDetail({
  task,
  onDownload,
  downloading,
  actionBusy,
  onDecision,
  onAnswer,
  onRerun,
}: {
  task: AgentTask
  onDownload: (taskId: number, name: string) => void
  downloading: string | null
  actionBusy: string | null
  onDecision: (decision: 'approve' | 'deny', remember?: boolean) => void
  onAnswer: (answer: string) => void
  onRerun: () => void
}) {
  const meta = statusMeta(task.status)
  const steps = Array.isArray(task.steps) ? task.steps : []
  const artifacts = Array.isArray(task.artifacts) ? task.artifacts : []
  const [answer, setAnswer] = useState('')
  const pending = task.pending_approval
  const isQuestion = pending?.kind === 'question' || pending?.action === 'ask_user_question'
  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center gap-2'>
        <span className={cn('inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-[11px] font-semibold', meta.tone)}>
          {meta.label}
        </span>
        {task.model ? <span className='rounded-full bg-muted px-2.5 py-1 text-[11px] text-muted-foreground'>{task.model}</span> : null}
        {task.project_name ? (
          <span className='rounded-full bg-muted px-2.5 py-1 text-[11px] text-muted-foreground'>项目：{task.project_name}</span>
        ) : null}
        <span className='text-[11px] text-muted-foreground'>花费 {fmtCost(task.cost_quota)}</span>
      </div>

      <div>
        <div className='mb-1.5 text-xs font-semibold text-muted-foreground'>任务描述</div>
        <div className='whitespace-pre-wrap break-words rounded-2xl border border-border/60 bg-muted/25 px-3.5 py-3 text-sm leading-6'>
          {task.prompt || '（无描述）'}
        </div>
      </div>

      {task.status === 'waiting_approval' && pending ? (
        isQuestion ? (
          <div className='space-y-2.5 rounded-2xl border border-sky-500/25 bg-sky-500/10 px-3.5 py-3'>
            <div className='text-xs font-semibold text-sky-900'>任务在等你补充信息</div>
            {pending.question ? <div className='text-sm leading-6'>{pending.question}</div> : null}
            {pending.options && pending.options.length > 0 ? (
              <div className='flex flex-wrap gap-1.5'>
                {pending.options.map((option) => (
                  <Button
                    key={option}
                    size='sm'
                    variant='outline'
                    className='h-7 rounded-full bg-background/70 px-3 text-xs'
                    disabled={actionBusy === 'answer'}
                    onClick={() => onAnswer(option)}
                  >
                    {option}
                  </Button>
                ))}
              </div>
            ) : null}
            <textarea
              value={answer}
              onChange={(e) => setAnswer(e.target.value)}
              rows={2}
              placeholder='填写你的回答…'
              className='bg-background w-full rounded-xl border px-3 py-2 text-sm leading-relaxed'
            />
            <Button
              size='sm'
              className='h-8 rounded-full px-3 text-xs'
              disabled={actionBusy === 'answer' || !answer.trim()}
              onClick={() => {
                onAnswer(answer)
                setAnswer('')
              }}
            >
              {actionBusy === 'answer' ? <Loader2 className='size-3.5 animate-spin' /> : null}
              提交回答
            </Button>
          </div>
        ) : (
          <div className='space-y-2.5 rounded-2xl border border-amber-500/25 bg-amber-500/10 px-3.5 py-3'>
            <div className='text-xs font-semibold text-amber-900'>任务等待你的工具审批</div>
            <div className='text-xs leading-5 text-amber-950'>
              工具：<span className='font-mono font-semibold'>{pending.name || pending.action || '未知工具'}</span>
              {pending.step ? ` · 步骤 ${pending.step}` : ''}
            </div>
            {pending.thought ? <div className='text-xs leading-5 text-amber-950/80'>说明：{pending.thought}</div> : null}
            {pending.input ? (
              <pre className='bg-background/70 max-h-40 overflow-auto whitespace-pre-wrap break-all rounded-xl border border-amber-500/20 px-3 py-2 font-mono text-[11px] leading-5'>
                {pending.input}
              </pre>
            ) : null}
            <div className='flex flex-wrap gap-1.5'>
              <Button
                size='sm'
                className='h-8 rounded-full px-3 text-xs'
                disabled={Boolean(actionBusy)}
                onClick={() => onDecision('approve', false)}
              >
                {actionBusy === 'approve' ? <Loader2 className='size-3.5 animate-spin' /> : null}
                批准并继续
              </Button>
              <Button
                size='sm'
                variant='outline'
                className='h-8 rounded-full bg-background/70 px-3 text-xs'
                disabled={Boolean(actionBusy)}
                onClick={() => onDecision('approve', true)}
              >
                {actionBusy === 'remember' ? <Loader2 className='size-3.5 animate-spin' /> : null}
                批准并记住本任务
              </Button>
              <Button
                size='sm'
                variant='destructive'
                className='h-8 rounded-full px-3 text-xs'
                disabled={Boolean(actionBusy)}
                onClick={() => onDecision('deny', false)}
              >
                {actionBusy === 'deny' ? <Loader2 className='size-3.5 animate-spin' /> : null}
                拒绝
              </Button>
            </div>
          </div>
        )
      ) : task.status === 'waiting_approval' ? (
        <div className='rounded-2xl border border-amber-500/25 bg-amber-500/10 px-3.5 py-3 text-xs leading-5 text-amber-900'>
          任务正在等待你的确认或补充。打开任务所在对话即可处理审批，或查看下方最近步骤了解上下文。
        </div>
      ) : null}

      {task.error ? (
        <div>
          <div className='mb-1.5 text-xs font-semibold text-rose-700'>错误信息</div>
          <div className='whitespace-pre-wrap break-words rounded-2xl border border-rose-500/20 bg-rose-500/5 px-3.5 py-3 text-sm leading-6 text-rose-800'>
            {task.error}
          </div>
        </div>
      ) : null}

      {task.result ? (
        <div>
          <div className='mb-1.5 text-xs font-semibold text-muted-foreground'>结果</div>
          <div className='max-h-64 overflow-y-auto whitespace-pre-wrap break-words rounded-2xl border border-border/60 bg-background px-3.5 py-3 text-sm leading-6'>
            {task.result}
          </div>
        </div>
      ) : null}

      {artifacts.length > 0 ? (
        <div>
          <div className='mb-1.5 text-xs font-semibold text-muted-foreground'>产物文件（{artifacts.length}）</div>
          <div className='grid gap-1.5 sm:grid-cols-2'>
            {artifacts.map((a) => (
              <button
                key={a.name}
                type='button'
                onClick={() => onDownload(task.id, a.name)}
                disabled={downloading === a.name}
                className='flex items-center gap-2 rounded-xl border border-border/60 bg-card px-3 py-2 text-left text-xs transition-colors hover:border-primary/40 hover:bg-muted/40'
              >
                {downloading === a.name ? <Loader2 className='size-4 shrink-0 animate-spin' /> : <FileText className='size-4 shrink-0 text-muted-foreground' />}
                <span className='min-w-0 flex-1'>
                  <span className='block truncate font-medium'>{a.name}</span>
                  <span className='text-[10px] text-muted-foreground'>{fmtSize(a.size)}</span>
                </span>
                <Download className='size-3.5 shrink-0 text-muted-foreground' />
              </button>
            ))}
          </div>
        </div>
      ) : null}

      {steps.length > 0 ? (
        <div>
          <div className='mb-1.5 text-xs font-semibold text-muted-foreground'>执行步骤（{steps.length}）</div>
          <div className='space-y-1.5'>
            {steps.slice(-20).map((step, index) => (
              <StepItem key={`${step.index}-${index}`} step={step} />
            ))}
          </div>
        </div>
      ) : null}

      <div className='flex flex-wrap items-center gap-2 border-t border-border/60 pt-3'>
        <Button size='sm' variant='outline' className='h-8 rounded-full px-3 text-xs' render={<a href={`/?view=chat&task=${task.id}`} />}>
          打开任务所在对话
          <ExternalLink className='size-3' />
        </Button>
        {['failed', 'stopped', 'done'].includes(task.status) && !isActive(task.status) ? (
          <Button
            size='sm'
            className='h-8 rounded-full px-3 text-xs'
            disabled={Boolean(actionBusy)}
            onClick={onRerun}
          >
            {actionBusy === 'rerun' ? <Loader2 className='size-3.5 animate-spin' /> : <RefreshCw className='size-3' />}
            再次运行
          </Button>
        ) : null}
        <span className='text-[11px] text-muted-foreground'>
          创建于 {fullTime(task.created_at)}
          {task.finished_at ? ` · 结束于 ${fullTime(task.finished_at)}` : ''}
        </span>
      </div>
    </div>
  )
}

function StepItem({ step }: { step: AgentStep }) {
  const [open, setOpen] = useState(false)
  return (
    <div className='rounded-xl border border-border/55 bg-card/70 px-3 py-2 text-xs'>
      <button type='button' onClick={() => setOpen((v) => !v)} className='flex w-full items-center gap-2 text-left'>
        <span className='inline-flex size-5 shrink-0 items-center justify-center rounded-full bg-muted text-[10px] font-semibold text-muted-foreground'>
          {step.index > 0 ? step.index : '·'}
        </span>
        <span className='min-w-0 flex-1 truncate font-medium'>{step.action || step.thought || '步骤'}</span>
        <span className='shrink-0 text-[10px] text-muted-foreground'>{step.duration_ms ? `${Math.round(step.duration_ms)} ms` : ''}</span>
        <ChevronRight className={cn('size-3.5 shrink-0 text-muted-foreground transition-transform', open && 'rotate-90')} />
      </button>
      {open ? (
        <div className='mt-2 space-y-1.5 border-t border-border/50 pt-2 text-[11px] leading-5 text-muted-foreground'>
          {step.thought ? <div>思考：{step.thought}</div> : null}
          {step.input ? <div className='break-all'>输入：{step.input}</div> : null}
          {step.output ? <div className='whitespace-pre-wrap break-words'>输出：{step.output}</div> : null}
        </div>
      ) : null}
    </div>
  )
}