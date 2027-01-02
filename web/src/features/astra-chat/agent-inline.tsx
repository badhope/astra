import { confirmAction } from '@/components/ui/confirm-host'
import {
  AlertCircle,
  ArrowLeft,
  Bot,
  Check,
  CheckCircle2,
  ChevronDown,
  Circle,
  Clock,
  Code2,
  Copy,
  Download,
  Eye,
  FileText,
  Gauge,
  GitCompare,
  History,
  Loader2,
  Maximize2,
  MessageSquare,
  Monitor,
  PanelRight,
  Paperclip,
  RefreshCw,
  RotateCcw,
  Send,
  Smartphone,
  Square,
  Terminal,
  Wrench,
  X,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'

import { Markdown } from '@/components/ui/markdown'
import { cn } from '@/lib/utils'
import { copyToClipboard } from '@/lib/copy-to-clipboard'

import { ATTACHMENT_ACCEPT, readAttachment } from './attachments'
import { artifactCanvasKind, buildArtifactCanvasDoc } from './artifact-preview'
import { TaskCommentsPanel } from './task-comments'
import type { Attachment } from './types'

import {
  AGENT_MODE_LABEL,
  AGENT_MODE_OPTIONS,
  AgentApprovalBox,
  AgentHooksTrustBox,
  AgentSubtasksList,
  agentActionLabel,
  agentJson,
  fetchAgentArtifactPreview,
  followupAgentTask,
  getAgentArtifactDiff,
  getAgentCheckpointDiff,
  getAgentTaskTrace,
  listAgentArtifactVersions,
  listAgentCheckpoints,
  notifyAgentApproval,
  restoreAgentArtifact,
  restoreAgentCheckpoint,
  resumeAgentTask,
  steerAgentTask,
  streamAgentTask,
  type AgentArtifactDiff,
  type AgentArtifactPreview,
  type AgentArtifactVersion,
  type AgentCheckpointDiff,
  type AgentCheckpointSummary,
  type AgentLiveEvent,
  type AgentLiveState,
  type AgentPlanItem,
  type AgentStep,
  type AgentTask,
  type AgentTraceData,
  type AgentTraceEvent,
  type AgentTraceSummary,
} from './agent'

function fmtCost(q?: number): string {
  const cny = ((q || 0) / 500000) * 7.3
  if (!cny) return '¥0'
  if (cny < 0.01) return `¥${  cny.toFixed(4)}`
  return `¥${  cny.toFixed(2)}`
}

function fmtSize(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

function fmtDuration(ms?: number): string {
  const v = Math.max(0, Math.round(ms || 0))
  if (v < 1000) return `${v}ms`
  if (v < 60000) return `${(v / 1000).toFixed(1)}s`
  const m = Math.floor(v / 60000)
  const s = Math.round((v % 60000) / 1000)
  return `${m}m ${s}s`
}

function reduceAgentLive(prev: AgentLiveState | null, ev: AgentLiveEvent): AgentLiveState {
  if (ev.type === 'model_start') {
    return {
      task_id: ev.task_id,
      seq: ev.seq,
      step: ev.step || 0,
      model: ev.model || '',
      content: '',
      reasoning: '',
      tools: [],
      done: false,
    }
  }
  const sameStep = Boolean(prev && (!ev.step || prev.step === ev.step))
  const base: AgentLiveState = sameStep && prev
    ? prev
    : {
        task_id: ev.task_id,
        seq: ev.seq,
        step: ev.step || prev?.step || 0,
        model: ev.model || prev?.model || '',
        content: '',
        reasoning: '',
        tools: [],
        done: false,
      }
  if (ev.type === 'model_done') return { ...base, seq: ev.seq, done: true }
  if (ev.type === 'delta') {
    if (ev.channel === 'reasoning') {
      return { ...base, seq: ev.seq, reasoning: (base.reasoning + (ev.text || '')).slice(-20000) }
    }
    if (ev.channel === 'content') {
      return { ...base, seq: ev.seq, content: (base.content + (ev.text || '')).slice(-20000) }
    }
    if (ev.channel === 'tool') {
      const idx = ev.tool_index || 0
      const existing = base.tools.find((t) => t.index === idx)
      const updated = {
        index: idx,
        id: ev.tool_id || existing?.id || '',
        name: ev.tool_name || existing?.name || '',
        arguments: ((existing?.arguments || '') + (ev.text || '')).slice(-12000),
      }
      const tools = existing
        ? base.tools.map((t) => (t.index === idx ? updated : t))
        : [...base.tools, updated].sort((a, b) => a.index - b.index)
      return { ...base, seq: ev.seq, tools }
    }
  }
  return base
}

function fmtTokens(n?: number): string {
  const v = Math.max(0, n || 0)
  if (v >= 1000000) return `${(v / 1000000).toFixed(1)}M`
  if (v >= 1000) return `${(v / 1000).toFixed(1)}k`
  return `${v}`
}

function fmtArtifactTime(ms: number): string {
  if (!ms) return '—'
  // 后端历史版本 created_at 用毫秒时间戳；兼容秒级时间戳。
  const date = new Date(ms > 1e12 ? ms : ms * 1000)
  if (Number.isNaN(date.getTime())) return '—'
  const pad = (v: number) => String(v).padStart(2, '0')
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function fmtEventTime(sec: number): string {
  if (!sec) return ''
  const date = new Date(sec * 1000)
  if (Number.isNaN(date.getTime())) return ''
  const pad = (v: number) => String(v).padStart(2, '0')
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

const TRACE_KIND_LABEL: Record<string, string> = {
  task_started: '任务开始',
  model_call: '模型调用',
  model_error: '模型调用失败',
  step: '工具步骤',
  plan_updated: '更新计划',
  approval_required: '等待审批',
  approval_resumed: '审批后继续',
  task_done: '生成答复',
  task_finished: '任务结束',
  task_stopped: '手动停止',
  task_resumed: '断点续跑',
  artifact_restored: '恢复产物',
  checkpoint_created: '保存检查点',
  checkpoint_restored: '回退检查点',
  subagent_started: '启动子 Agent',
  subagent_step: '子 Agent 执行',
  subagent_finished: '子 Agent 完成',
}

function traceEventSummary(ev: AgentTraceEvent): string {
  const p = ev.payload || {}
  const parts: string[] = []
  if (typeof p.action === 'string' && p.action) parts.push(agentActionLabel(p.action))
  if (typeof p.status === 'string' && p.status) parts.push(String(p.status))
  if (typeof p.decision === 'string' && p.decision) parts.push(p.decision === 'approved' ? '已批准' : '已拒绝')
  if (typeof p.prompt_tokens === 'number' && p.prompt_tokens > 0) {
    parts.push(`${fmtTokens(p.prompt_tokens)} tokens`)
    if (typeof p.cached_tokens === 'number' && p.cached_tokens > 0) {
      parts.push(`缓存 ${Math.round((p.cached_tokens / Math.max(1, p.prompt_tokens)) * 100)}%`)
    }
  }
  if (typeof p.error === 'string' && p.error) parts.push(p.error)
  if (typeof p.explanation === 'string' && p.explanation) parts.push(p.explanation)
  if (ev.duration_ms > 0) parts.push(fmtDuration(ev.duration_ms))
  return parts.join(' · ')
}

function PlanChecklist({ plan }: { plan: AgentPlanItem[] }) {
  const done = plan.filter((p) => p.status === 'completed').length
  const activeIdx = plan.findIndex((p) => p.status === 'in_progress')
  const allDone = plan.length > 0 && done >= plan.length
  const progress = plan.length ? Math.min(100, Math.round(((done + (activeIdx >= 0 ? 0.35 : 0)) / plan.length) * 100)) : 0
  const label = allDone
    ? `${done}/${plan.length} 已完成`
    : activeIdx >= 0
      ? `第 ${activeIdx + 1}/${plan.length} 步`
      : `${done}/${plan.length} 已完成`
  return (
    <div className='astra-v-agent-plan'>
      <div className='astra-v-agent-plan-head'>
        <span>执行计划</span>
        <small>{label}</small>
        <div className='astra-v-agent-plan-bar' aria-hidden='true'>
          <i style={{ width: `${progress}%` }} />
        </div>
      </div>
      <ol className='astra-v-agent-plan-list'>
        {plan.map((item, idx) => (
          <li key={`${idx}-${item.step}`} className={cn('astra-v-agent-plan-item', item.status)}>
            <span className='astra-v-agent-plan-icon'>
              {item.status === 'completed' ? (
                <Check className='h-3 w-3' />
              ) : item.status === 'in_progress' ? (
                <Loader2 className='h-3 w-3 animate-spin' />
              ) : (
                <Circle className='h-2.5 w-2.5' />
              )}
            </span>
            <span className='min-w-0 flex-1'>{item.step}</span>
          </li>
        ))}
      </ol>
    </div>
  )
}

function TracePanel({
  taskId,
  trace,
  onToast,
  embedded = false,
  autoOpen = false,
}: {
  taskId: number
  trace?: AgentTraceSummary
  onToast: (msg: string) => void
  embedded?: boolean
  autoOpen?: boolean
}) {
  const [open, setOpen] = useState(Boolean(autoOpen))
  const [loading, setLoading] = useState(false)
  const [data, setData] = useState<AgentTraceData | null>(null)
  const [err, setErr] = useState('')

  const load = async () => {
    if (loading) return
    setLoading(true)
    setErr('')
    const r = await getAgentTaskTrace(taskId)
    setLoading(false)
    if (r.ok && r.data) setData(r.data)
    else {
      setErr(r.message || '运行详情加载失败')
      onToast(r.message || '运行详情加载失败')
    }
  }

  useEffect(() => {
    if (autoOpen) void load()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [autoOpen, taskId])

  const onToggle = (e: React.SyntheticEvent<HTMLDetailsElement>) => {
    const isOpen = e.currentTarget.open
    setOpen(isOpen)
    if (isOpen && !data && !loading) void load()
  }

  const summary = data?.summary || trace
  const body = (
    <div className='astra-v-agent-trace-body'>
      <div className='astra-v-agent-trace-tools'>
        <span>模型调用、工具耗时、缓存命中与事件时间线</span>
        <button type='button' onClick={() => void load()} disabled={loading} className='astra-v-agent-mini-btn'>
          {loading ? <Loader2 className='h-3 w-3 animate-spin' /> : <RefreshCw className='h-3 w-3' />}
          刷新
        </button>
      </div>
      {err && <div className='astra-v-agent-err'>{err}</div>}
      {loading && !data && (
        <div className='astra-v-agent-hint'>
          <Loader2 className='h-3 w-3 animate-spin' />
          正在汇总运行轨迹…
        </div>
      )}
      {summary && (
        <div className='astra-v-agent-trace-grid'>
          <div>
            <small>总耗时</small>
            <b>{fmtDuration(summary.duration_ms)}</b>
          </div>
          <div>
            <small>模型 / 工具</small>
            <b>
              {summary.model_calls} / {summary.tool_calls}
            </b>
          </div>
          <div>
            <small>Tokens</small>
            <b>{fmtTokens(summary.total_tokens)}</b>
          </div>
          <div>
            <small>缓存命中</small>
            <b>{Math.round((summary.cache_hit_rate || 0) * 100)}%</b>
          </div>
          <div>
            <small>费用</small>
            <b>{fmtCost(summary.cost_quota)}</b>
          </div>
        </div>
      )}
      {summary?.actions && Object.keys(summary.actions).length > 0 && (
        <div className='astra-v-agent-trace-actions'>
          {Object.entries(summary.actions).map(([action, st]) => (
            <span key={action} className={cn('astra-v-agent-chip', st.failed > 0 && 'is-failed')}>
              {agentActionLabel(action)} × {st.calls}
              {st.failed > 0 ? ` · 失败 ${st.failed}` : ''}
              {st.duration_ms > 0 ? ` · ${fmtDuration(st.duration_ms)}` : ''}
            </span>
          ))}
        </div>
      )}
      {data?.events && data.events.length > 0 ? (
        <div className='astra-v-agent-trace-list'>
          {data.events.map((ev) => (
            <div key={ev.id} className={cn('astra-v-agent-trace-row', ev.kind)}>
              <span className='astra-v-agent-trace-time'>{fmtEventTime(ev.created_at)}</span>
              <span className='astra-v-agent-trace-kind'>{TRACE_KIND_LABEL[ev.kind] || ev.kind}</span>
              <span className='astra-v-agent-trace-text'>{traceEventSummary(ev)}</span>
            </div>
          ))}
        </div>
      ) : (
        data && <div className='astra-v-agent-hint muted'>还没有运行事件</div>
      )}
    </div>
  )
  if (embedded) return <div className='astra-v-agent-drawer-section'>{body}</div>
  return (
    <details className='astra-v-agent-tracebox' onToggle={onToggle}>
      <summary>
        <Gauge className='h-3 w-3' />
        运行详情与 Trace
        <ChevronDown className='astra-v-reply-chevron h-3 w-3' />
      </summary>
      {open && body}
    </details>
  )
}

function CheckpointPanel({
  taskId,
  status,
  onRestored,
  onToast,
  embedded = false,
  autoOpen = false,
}: {
  taskId: number
  status: string
  onRestored: () => void
  onToast: (msg: string) => void
  embedded?: boolean
  autoOpen?: boolean
}) {
  const [open, setOpen] = useState(Boolean(autoOpen))
  const [loading, setLoading] = useState(false)
  const [items, setItems] = useState<AgentCheckpointSummary[]>([])
  const [error, setError] = useState('')
  const [diffId, setDiffId] = useState('')
  const [diffLoading, setDiffLoading] = useState(false)
  const [diff, setDiff] = useState<AgentCheckpointDiff | null>(null)
  const [restoreId, setRestoreId] = useState('')
  const active = status === 'running' || status === 'queued' || status === 'waiting_approval'

  const load = async () => {
    setLoading(true)
    setError('')
    const r = await listAgentCheckpoints(taskId)
    setLoading(false)
    if (!r.ok) {
      setError(r.message || '工作区检查点加载失败')
      return
    }
    setItems(r.checkpoints || [])
  }

  useEffect(() => {
    if (autoOpen) void load()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [autoOpen, taskId])

  const toggle = () => {
    const next = !open
    setOpen(next)
    if (next) void load()
  }

  const showDiff = async (id: string) => {
    if (diffId === id && diff) {
      setDiffId('')
      setDiff(null)
      return
    }
    setDiffId(id)
    setDiff(null)
    setDiffLoading(true)
    setError('')
    const r = await getAgentCheckpointDiff(taskId, id)
    setDiffLoading(false)
    if (!r.ok || !r.data) {
      setError(r.message || '工作区差异加载失败')
      return
    }
    setDiff(r.data)
  }

  const restore = async (cp: AgentCheckpointSummary) => {
    if (active || restoreId) return
    const ok = await confirmAction({
      title: '回退工作区',
      description: `确认把工作区回退到检查点「${cp.label || cp.action}」（第 ${cp.step} 步）吗？当前状态会自动保存为恢复前快照。`,
      confirmLabel: '回退',
    })
    if (!ok) return
    setRestoreId(cp.id)
    setError('')
    const r = await restoreAgentCheckpoint(taskId, cp.id)
    setRestoreId('')
    if (!r.ok) {
      setError(r.message || '回退失败')
      return
    }
    onToast(r.message || '已回退工作区')
    setDiffId('')
    setDiff(null)
    await load()
    onRestored()
  }

  const body = (
    <>
      {active && <div className='astra-v-agent-hint muted'>任务正在执行，结束后才能回退工作区。</div>}
      {error && <div className='astra-v-agent-err'>{error}</div>}
      {loading && (
        <div className='astra-v-agent-hint'>
          <Loader2 className='h-3 w-3 animate-spin' />
          正在加载工作区检查点…
        </div>
      )}
      {!loading && items.length === 0 && <div className='astra-v-agent-hint muted'>还没有工作区检查点，任务执行后会自动保存。</div>}
      {!loading && items.length > 0 && (
        <div className='astra-v-agent-version-list'>
          {items.map((cp) => (
            <div key={cp.id} className='astra-v-agent-version-row'>
              <div className='min-w-0 flex-1'>
                <div className='astra-v-agent-version-title'>
                  {cp.label && !/^[a-z_]+$/.test(cp.label) ? cp.label : agentActionLabel(cp.action || '') || cp.label || '检查点'}
                  <small>第 {cp.step} 步 · {fmtArtifactTime(cp.created_at)}</small>
                </div>
                <div className='astra-v-agent-version-meta'>
                  {cp.file_count} 个文件 · {fmtSize(cp.total_bytes)}
                  {!cp.complete ? ' · 部分大文件未纳入' : ''}
                </div>
              </div>
              <div className='astra-v-agent-version-actions'>
                <button type='button' className='astra-v-agent-mini-btn' onClick={() => void showDiff(cp.id)}>
                  <GitCompare className='h-3 w-3' />
                  {diffId === cp.id ? '收起变更' : '查看变更'}
                </button>
                <button
                  type='button'
                  className='astra-v-agent-mini-btn primary'
                  disabled={active || Boolean(restoreId)}
                  onClick={() => void restore(cp)}
                >
                  {restoreId === cp.id ? <Loader2 className='h-3 w-3 animate-spin' /> : <RotateCcw className='h-3 w-3' />}
                  回退到此
                </button>
              </div>
            </div>
          ))}
        </div>
      )}
      {diffLoading && (
        <div className='astra-v-agent-hint'>
          <Loader2 className='h-3 w-3 animate-spin' />
          正在计算工作区差异…
        </div>
      )}
      {!diffLoading && diff && (
        <div className='astra-v-agent-diff-wrap'>
          <div className='astra-v-agent-diff-meta'>
            <span>检查点 → 当前工作区 · {diff.changed_files} 个文件</span>
            <span className='add'>+{diff.added}</span>
            <span className='del'>-{diff.deleted}</span>
          </div>
          {diff.truncated && <div className='astra-v-agent-hint muted'>差异较多，仅展示部分内容。</div>}
          {diff.files.length === 0 && <div className='astra-v-agent-hint muted'>检查点与当前工作区一致。</div>}
          {diff.files.map((f) => (
            <div key={f.path} className='astra-v-agent-checkpoint-diff-file'>
              <div className='astra-v-agent-version-title'>
                <span className='truncate'>{f.path}</span>
                <small>
                  {f.status === 'added' ? '新增' : f.status === 'deleted' ? '删除' : '修改'}
                  {' · '}
                  <span className='add'>+{f.added}</span>{' '}
                  <span className='del'>-{f.deleted}</span>
                </small>
              </div>
              {f.binary ? (
                <div className='astra-v-agent-hint muted'>二进制文件（{fmtSize(f.old_size)} → {fmtSize(f.new_size)}）</div>
              ) : (
                <DiffLines diff={f.diff || ''} />
              )}
            </div>
          ))}
        </div>
      )}
    </>
  )

  if (embedded) return <div className='astra-v-agent-drawer-section'><div className='astra-v-agent-checkpoint-panel'>{body}</div></div>

  return (
    <div className='astra-v-agent-artifact-block astra-v-agent-checkpoint-block'>
      <div className='astra-v-agent-artifact-head'>
        <span className='inline-flex items-center gap-1.5'>
          <History className='h-3.5 w-3.5' />
          工作区检查点
        </span>
        <button type='button' className='astra-v-agent-mini-btn' onClick={toggle}>
          {open ? '收起' : '查看检查点'}
        </button>
      </div>
      {open && <div className='astra-v-agent-checkpoint-panel'>{body}</div>}
    </div>
  )
}

function StatusPill({ status, question }: { status: string; question?: boolean }) {
  if (status === 'waiting_approval') {
    return (
      <span className='astra-v-agent-pill run'>
        <Clock className='h-3 w-3' />
        {question ? '等待回答' : '等待审批'}
      </span>
    )
  }
  if (status === 'running' || status === 'queued') {
    return (
      <span className='astra-v-agent-pill run'>
        <Loader2 className='h-3 w-3 animate-spin' />
        {status === 'queued' ? '排队中' : '执行中'}
      </span>
    )
  }
  if (status === 'done') {
    return (
      <span className='astra-v-agent-pill ok'>
        <CheckCircle2 className='h-3 w-3' />
        已完成
      </span>
    )
  }
  if (status === 'stopped') {
    return (
      <span className='astra-v-agent-pill muted'>
        <Clock className='h-3 w-3' />
        已停止
      </span>
    )
  }
  return (
    <span className='astra-v-agent-pill err'>
      <AlertCircle className='h-3 w-3' />
      失败
    </span>
  )
}

function DiffLines({ diff }: { diff: string }) {
  const lines = diff.split('\n')
  if (!lines.some((l) => l.length > 0)) return <div className='astra-v-agent-hint muted'>两个版本内容一致</div>
  return (
    <pre className='astra-v-agent-diff'>
      {lines.map((line, i) => {
        let cls = ''
        if (line.startsWith('+++') || line.startsWith('---')) cls = 'meta'
        else if (line.startsWith('@@')) cls = 'hunk'
        else if (line.startsWith('+')) cls = 'add'
        else if (line.startsWith('-')) cls = 'del'
        return (
          <span key={i} className={cls}>
            {line || ' '}
            {'\n'}
          </span>
        )
      })}
    </pre>
  )
}

/** 对话流内的 Agent 任务：与普通助手消息融为一体的过程视图，详细内容收进右侧工作区。 */
function agentCommandText(step: AgentStep): string {
  try {
    const parsed = JSON.parse(step.input || '{}')
    if (step.action === 'run_command' && typeof parsed?.command === 'string') return parsed.command
    if (step.action === 'run_python' && typeof parsed?.code === 'string') return parsed.code
  } catch { /* keep raw */ }
  return step.input || ''
}

function AgentTerminalPanel({ steps, onToast }: { steps: AgentStep[]; onToast: (msg: string) => void }) {
  const [filter, setFilter] = useState<'all' | 'command' | 'python'>('all')
  const execs = steps.filter((s) => s.action === 'run_command' || s.action === 'run_python')
  if (execs.length === 0) {
    return <div className='astra-v-agent-hint muted'>这个任务还没有运行过命令或 Python 代码。</div>
  }
  const list = execs.filter((s) => filter === 'all' || (filter === 'command' ? s.action === 'run_command' : s.action === 'run_python'))
  return (
    <div className='astra-v-agent-terminal'>
      <div className='astra-v-agent-terminal-head'>
        <span>执行记录 · {execs.length} 条</span>
        <div className='astra-v-agent-terminal-filter'>
          {(['all', 'command', 'python'] as const).map((f) => (
            <button key={f} type='button' className={cn(filter === f && 'active')} onClick={() => setFilter(f)}>
              {f === 'all' ? '全部' : f === 'command' ? 'Shell' : 'Python'}
            </button>
          ))}
        </div>
      </div>
      {list.map((s) => {
        const cmd = agentCommandText(s)
        return (
          <div key={s.index} className='astra-v-agent-term-card'>
            <div className='astra-v-agent-term-bar'>
              <span className='astra-v-agent-term-lang'>
                {s.action === 'run_command' ? <Terminal className='h-3 w-3' /> : <Code2 className='h-3 w-3' />}
                {s.action === 'run_command' ? 'Shell' : 'Python 3'}
              </span>
              <span>#{s.index}</span>
              {s.duration_ms ? <span>{fmtDuration(s.duration_ms)}</span> : null}
              <button
                type='button'
                className='astra-v-agent-term-copy'
                onClick={() => {
                  void copyToClipboard(cmd).then((ok) => onToast(ok ? '已复制命令' : '复制失败，请手动选择'))
                }}
              >
                <Copy className='h-3 w-3' />
                复制
              </button>
            </div>
            <pre className='astra-v-agent-term-cmd'>{cmd}</pre>
            <div className='astra-v-agent-term-out-label'>输出</div>
            <pre className='astra-v-agent-term-out'>{s.output || '（无输出）'}</pre>
          </div>
        )
      })}
    </div>
  )
}

export function AgentTurnCard({
  taskId,
  fallbackModel,
  onDownload,
  onResult,
  onToast,
}: {
  taskId: number
  fallbackModel?: string
  onDownload: (taskId: number, name: string) => void
  onResult?: (taskId: number, result: string, error: string) => void
  onToast: (msg: string) => void
}) {
  const [task, setTask] = useState<AgentTask | null>(null)
  const [error, setError] = useState('')
  const [stopBusy, setStopBusy] = useState(false)
  const [resumeBusy, setResumeBusy] = useState(false)
  const [followupOpen, setFollowupOpen] = useState(false)
  const [followupText, setFollowupText] = useState('')
  const [followupMode, setFollowupMode] = useState('guarded')
  const [followupBusy, setFollowupBusy] = useState(false)
  const [steerText, setSteerText] = useState('')
  const [steerBusy, setSteerBusy] = useState(false)
  const [followupAtts, setFollowupAtts] = useState<Attachment[]>([])
  const [followupAttBusy, setFollowupAttBusy] = useState(false)
  const followupFileRef = useRef<HTMLInputElement | null>(null)
  const [streamEpoch, setStreamEpoch] = useState(0)
  const [liveStream, setLiveStream] = useState<AgentLiveState | null>(null)
  const [conn, setConn] = useState<'connecting' | 'live' | 'reconnecting' | 'fallback' | 'idle'>('connecting')
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [drawerTab, setDrawerTab] = useState<'files' | 'history' | 'trace' | 'terminal' | 'comments'>('files')
  const [commentCount, setCommentCount] = useState(0)
  const [stepsOpen, setStepsOpen] = useState<boolean | null>(null)
  const [mdRendered, setMdRendered] = useState(true)
  const [canvasCodeView, setCanvasCodeView] = useState(false)
  const [canvasFull, setCanvasFull] = useState(false)
  const [canvasViewport, setCanvasViewport] = useState<'desktop' | 'mobile'>('desktop')
  const [artifactPanel, setArtifactPanel] = useState<{
    name: string
    mode: 'versions' | 'diff' | 'preview'
    loading: boolean
    busyVersion?: string
    versions?: AgentArtifactVersion[]
    diff?: AgentArtifactDiff
    preview?: AgentArtifactPreview
    error?: string
  } | null>(null)
  const timerRef = useRef<number | null>(null)
  const lastLiveSeqRef = useRef(0)
  const liveStreamRef = useRef<HTMLDivElement | null>(null)
  const approvalKeyRef = useRef('')
  const blobUrlRef = useRef('')
  const lastResultKeyRef = useRef('')

  useEffect(() => {
    if (typeof task?.comment_count === 'number') setCommentCount(task.comment_count)
  }, [task?.comment_count])

  useEffect(() => {
    if (!task || !onResult) return
    if (task.status !== 'done' && task.status !== 'failed' && task.status !== 'stopped') return
    const result = (task.result || '').trim()
    const error = (task.error || '').trim()
    const key = `${task.id}:${task.status}:${result.length}:${result.slice(-64)}:${error.length}:${error.slice(-64)}`
    if (lastResultKeyRef.current === key) return
    lastResultKeyRef.current = key
    onResult(task.id, result, error)
  }, [task, onResult])

  useEffect(() => {
    const cur = artifactPanel?.preview?.dataUrl || ''
    if (blobUrlRef.current && blobUrlRef.current !== cur) {
      try {
        URL.revokeObjectURL(blobUrlRef.current)
      } catch { /* ignore */ }
    }
    blobUrlRef.current = cur
  }, [artifactPanel])

  useEffect(() => () => {
    if (blobUrlRef.current) {
      try {
        URL.revokeObjectURL(blobUrlRef.current)
      } catch { /* ignore */ }
    }
  }, [])

  useEffect(() => {
    const el = liveStreamRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [liveStream?.reasoning, liveStream?.content, liveStream?.tools])

  useEffect(() => {
    if (task?.id && task.permission_mode) setFollowupMode(task.permission_mode)
  }, [task?.id, task?.permission_mode])

  useEffect(() => {
    const activeStatus = task?.status === 'running' || task?.status === 'queued' || task?.status === 'waiting_approval'
    if (task && !activeStatus) setStepsOpen(false)
  }, [task?.status])

  useEffect(() => {
    if (!task || task.status !== 'waiting_approval' || !task.pending_approval) return
    const pa = task.pending_approval
    const key = `${task.id}:${pa.step || 0}:${pa.action || ''}`
    if (approvalKeyRef.current === key) return
    approvalKeyRef.current = key
    notifyAgentApproval(task)
  }, [task])

  useEffect(() => {
    if (!drawerOpen || canvasFull) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setDrawerOpen(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [drawerOpen, canvasFull])

  useEffect(() => {
    if (!canvasFull) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setCanvasFull(false)
    }
    const prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    window.addEventListener('keydown', onKey)
    return () => {
      document.body.style.overflow = prevOverflow
      window.removeEventListener('keydown', onKey)
    }
  }, [canvasFull])

  useEffect(() => {
    let alive = true
    let ended = false
    let fallbackStarted = false
    let failures = 0
    let lastQueueStatus = ''
    const notifyQueueChanged = () => {
      if (alive) window.dispatchEvent(new Event('astra-agent-queue-changed'))
    }
    const controller = new AbortController()
    lastLiveSeqRef.current = 0
    setLiveStream(null)
    const clear = () => {
      if (timerRef.current) {
        window.clearTimeout(timerRef.current)
        timerRef.current = null
      }
    }
    const tick = async () => {
      const r = await agentJson<AgentTask>(`/api/astra/agent/tasks/${taskId}`)
      if (!alive) return
      if (r.ok && r.data) {
        failures = 0
        setError('')
        setTask(r.data)
        if (r.data.status !== lastQueueStatus) {
          lastQueueStatus = r.data.status
          notifyQueueChanged()
        }
        if (r.data.status === 'running' || r.data.status === 'queued' || r.data.status === 'waiting_approval') {
          timerRef.current = window.setTimeout(tick, r.data.status === 'waiting_approval' ? 3000 : 2000)
        }
        return
      }
      failures += 1
      if (failures >= 3) {
        setError(r.message || '任务进度加载失败')
        return
      }
      timerRef.current = window.setTimeout(tick, 2500)
    }
    const startFallback = () => {
      if (!alive || fallbackStarted) return
      fallbackStarted = true
      setConn('fallback')
    }
    const connect = async () => {
      try {
        await streamAgentTask(
          taskId,
          {
            onSnapshot: (data) => {
              if (!alive) return
              setError('')
              setConn('live')
              lastLiveSeqRef.current = 0
              setLiveStream(null)
              setTask(data)
              notifyQueueChanged()
            },
            onStep: (data) => {
              if (!alive) return
              setConn('live')
              setLiveStream((prev) => (prev && data.step.index >= prev.step ? null : prev))
              setTask((prev) => {
                if (!prev) return prev
                const steps = prev.steps || []
                if (steps.some((s) => s.index === data.step.index)) return prev
                return { ...prev, steps: [...steps, data.step], step_count: Math.max(prev.step_count || 0, data.step.index) }
              })
            },
            onArtifact: (data) => {
              if (!alive) return
              setConn('live')
              setTask((prev) => {
                if (!prev) return prev
                const list = prev.artifacts || []
                const exists = list.some((a) => a.name === data.artifact.name)
                return {
                  ...prev,
                  artifacts: exists ? list.map((a) => (a.name === data.artifact.name ? data.artifact : a)) : [...list, data.artifact],
                }
              })
            },
            onPlan: (data) => {
              if (!alive) return
              setConn('live')
              setTask((prev) => (prev ? { ...prev, plan: data.plan || [] } : prev))
            },
            onLiveSnapshot: (snap) => {
              if (!alive) return
              setConn('live')
              lastLiveSeqRef.current = snap.seq || 0
              if (snap.content || snap.reasoning || (snap.tools && snap.tools.length > 0) || snap.done) {
                setLiveStream({ ...snap, tools: snap.tools || [] })
              } else {
                setLiveStream(null)
              }
            },
            onLive: (ev) => {
              if (!alive) return
              if (ev.seq && ev.seq <= lastLiveSeqRef.current) return
              lastLiveSeqRef.current = ev.seq || 0
              setConn('live')
              setLiveStream((prev) => reduceAgentLive(prev, ev))
            },
            onStatus: (s) => {
              if (!alive) return
              setConn('live')
              if (s.status !== 'running') setLiveStream(null)
              setTask((prev) =>
                prev
                  ? {
                      ...prev,
                      status: s.status,
                      step_count: s.step_count ?? prev.step_count,
                      cost_quota: s.cost_quota ?? prev.cost_quota,
                      error: s.error ?? prev.error,
                      result: s.result ?? prev.result,
                      finished_at: s.finished_at ?? prev.finished_at,
                      updated_at: s.updated_at ?? prev.updated_at,
                      plan: s.plan ?? prev.plan,
                      can_resume: s.can_resume ?? prev.can_resume,
                      can_followup: s.can_followup ?? prev.can_followup,
                      followups: s.followups ?? prev.followups,
                      trace: s.trace ?? prev.trace,
                      pending_approval: s.status === 'waiting_approval' ? s.pending_approval ?? prev.pending_approval : undefined,
                    }
                  : prev
              )
              if (s.status !== lastQueueStatus) {
                lastQueueStatus = s.status
                notifyQueueChanged()
              }
              if (s.status === 'waiting_approval' && !s.pending_approval) {
                void agentJson<AgentTask>(`/api/astra/agent/tasks/${taskId}`).then((r) => {
                  if (alive && r.ok && r.data) setTask(r.data)
                })
              }
            },
            onApproval: (data) => {
              if (!alive) return
              setConn('live')
              setLiveStream(null)
              notifyQueueChanged()
              setTask((prev) =>
                prev ? { ...prev, status: 'waiting_approval', pending_approval: data.approval } : prev
              )
            },
            onEnd: () => {
              ended = true
              setLiveStream(null)
              setConn('idle')
              void agentJson<AgentTask>(`/api/astra/agent/tasks/${taskId}`).then((r) => {
                if (alive && r.ok && r.data) {
                  setTask(r.data)
                  notifyQueueChanged()
                }
              })
            },
          },
          controller.signal
        )
        if (alive && !ended) startFallback()
      } catch {
        if (alive) {
          setConn('reconnecting')
          startFallback()
        }
      }
    }
    void connect()
    // SSE headers may be buffered by the proxy; poll immediately so the task never sits in a blank loading state.
    void tick()
    return () => {
      alive = false
      controller.abort()
      clear()
    }
  }, [taskId, streamEpoch])

  const stop = async () => {
    if (stopBusy) return
    setStopBusy(true)
    try {
      const r = await agentJson<AgentTask>(`/api/astra/agent/tasks/${taskId}/stop`, { method: 'POST' })
      if (r.ok && r.data) {
        setTask((prev) => (prev ? { ...prev, ...r.data! } : r.data!))
      } else {
        onToast(r.message || '停止失败')
      }
    } finally {
      setStopBusy(false)
    }
  }

  const resume = async () => {
    if (resumeBusy) return
    setResumeBusy(true)
    try {
      const r = await resumeAgentTask(taskId, 10)
      if (r.ok && r.task) {
        setTask(r.task)
        setConn('connecting')
        setError('')
        setStreamEpoch((n) => n + 1)
        onToast('已恢复执行，将沿用原工作区与已有进度')
      } else {
        onToast(r.message || '续跑失败')
      }
    } finally {
      setResumeBusy(false)
    }
  }

  const onPickFollowupFiles = async (files: FileList | null) => {
    if (!files || !files.length || followupAttBusy) return
    setFollowupAttBusy(true)
    try {
      const room = Math.max(0, 4 - followupAtts.length)
      if (room <= 0) {
        onToast('单次最多附带 4 个文件或图片')
        return
      }
      for (const f of [...files].slice(0, room)) {
        try {
          const a = await readAttachment(f)
          if (a) setFollowupAtts((prev) => (prev.length >= 4 ? prev : [...prev, a]))
        } catch (e) {
          onToast((e as Error)?.message || `读取 ${f.name} 失败`)
        }
      }
    } finally {
      setFollowupAttBusy(false)
    }
  }

  const submitSteer = async () => {
    const prompt = steerText.trim()
    if (!prompt || steerBusy) return
    setSteerBusy(true)
    try {
      const r = await steerAgentTask(taskId, prompt)
      if (r.ok && r.task) {
        setTask(r.task)
        setSteerText('')
        onToast('已加入任务，Agent 下一步会参考这条要求')
      } else {
        onToast(r.message || '提交中途要求失败')
      }
    } finally {
      setSteerBusy(false)
    }
  }

  const submitFollowup = async () => {
    const rawPrompt = followupText.trim()
    const prompt = rawPrompt || (followupAtts.length ? `请阅读并处理我附带的文件：${followupAtts.map((a) => a.name).join('、')}` : '')
    if (!prompt || followupBusy) return
    setFollowupBusy(true)
    try {
      const r = await followupAgentTask(taskId, prompt, 10, followupMode, followupAtts)
      if (r.ok && r.task) {
        setTask(r.task)
        setFollowupText('')
        setFollowupAtts([])
        setFollowupOpen(false)
        setStepsOpen(null)
        setConn('connecting')
        setError('')
        setStreamEpoch((n) => n + 1)
        onToast('已继续执行，沿用当前工作区与已有文件')
      } else {
        onToast(r.message || '提交追加要求失败')
      }
    } finally {
      setFollowupBusy(false)
    }
  }

  const copyText = async (text: string, label = '内容') => {
    const ok = await copyToClipboard(text)
    onToast(ok ? `已复制${label}` : '复制失败，请手动选择文本')
  }

  const openPreview = async (name: string) => {
    setDrawerTab('files')
    setDrawerOpen(true)
    setMdRendered(true)
    setCanvasCodeView(false)
    setCanvasFull(false)
    setArtifactPanel({ name, mode: 'preview', loading: true })
    const r = await fetchAgentArtifactPreview(taskId, name)
    if (r.ok && r.preview) {
      setArtifactPanel({ name, mode: 'preview', loading: false, preview: r.preview })
    } else {
      setArtifactPanel({ name, mode: 'preview', loading: false, error: r.message || '文件预览加载失败' })
    }
  }

  const openVersions = async (name: string) => {
    setArtifactPanel({ name, mode: 'versions', loading: true })
    const r = await listAgentArtifactVersions(taskId, name)
    if (r.ok) {
      setArtifactPanel({ name, mode: 'versions', loading: false, versions: r.versions || [] })
    } else {
      setArtifactPanel({ name, mode: 'versions', loading: false, error: r.message || '历史版本加载失败' })
    }
  }

  const openDiff = async (name: string, version?: string) => {
    setArtifactPanel({ name, mode: 'diff', loading: true })
    const r = await getAgentArtifactDiff(taskId, name, version)
    if (r.ok && r.data) {
      setArtifactPanel({ name, mode: 'diff', loading: false, diff: r.data })
    } else {
      setArtifactPanel({ name, mode: 'diff', loading: false, error: r.message || '差异加载失败' })
    }
  }

  const restoreVersion = async (name: string, version: string) => {
    if (artifactPanel?.busyVersion) return
    setArtifactPanel((prev) => (prev ? { ...prev, busyVersion: version } : prev))
    const r = await restoreAgentArtifact(taskId, name, version)
    if (r.ok && r.artifact) {
      setTask((prev) => {
        if (!prev) return prev
        const list = prev.artifacts || []
        return {
          ...prev,
          artifacts: list.map((a) => (a.name === name ? { ...a, size: r.artifact!.size } : a)),
        }
      })
      onToast(`已恢复到该历史版本，当前内容也已存入历史`)
      await openVersions(name)
    } else {
      setArtifactPanel((prev) => (prev ? { ...prev, busyVersion: undefined, error: r.message || '恢复失败' } : prev))
      onToast(r.message || '恢复失败')
    }
  }

  const canvasKind =
    artifactPanel?.mode === 'preview' && artifactPanel.preview?.kind === 'text'
      ? artifactCanvasKind(artifactPanel.name)
      : null
  const canvasDoc = canvasKind
    ? buildArtifactCanvasDoc(
        artifactPanel?.name || '',
        artifactPanel?.preview?.kind === 'text' ? artifactPanel.preview.text || '' : ''
      )
    : ''

  const openWorkspace = (tab?: 'files' | 'history' | 'trace' | 'terminal' | 'comments') => {
    const artifacts = task?.artifacts || []
    const execSteps = (task?.steps || []).filter((s) => s.action === 'run_command' || s.action === 'run_python').length
    setDrawerTab(tab || (artifacts.length ? 'files' : execSteps ? 'terminal' : (task?.steps?.length ? 'trace' : 'history')))
    setDrawerOpen(true)
  }

  if (!task) {
    return (
      <div className='astra-v-agent-turn'>
        <div className='astra-v-agent-top'>
          <span className='astra-v-agent-avatar'>
            <Bot className='h-3.5 w-3.5' />
          </span>
          <div className='astra-v-agent-meta'>
            <b>Agent</b>
            <small>{fallbackModel || '准备中…'}</small>
          </div>
          {error ? (
            <span className='astra-v-agent-pill err'>加载失败</span>
          ) : (
            <span className='astra-v-agent-pill run'>
              <Loader2 className='h-3 w-3 animate-spin' />
              加载中
            </span>
          )}
        </div>
        <div className='astra-v-agent-loading'>
          {error ? (
            <>
              <span>{error}</span>
              <button
                type='button'
                className='astra-v-agent-linkbtn'
                onClick={() => {
                  setError('')
                  setConn('connecting')
                  setStreamEpoch((n) => n + 1)
                }}
              >
                重新加载
              </button>
            </>
          ) : (
            <>
              <span className='astra-v-stream-dots' aria-hidden='true'>
                <i />
                <i />
                <i />
              </span>
              <span>正在连接任务状态…</span>
            </>
          )}
        </div>
      </div>
    )
  }

  const steps = task.steps || []
  const artifacts = task.artifacts || []
  const active = task.status === 'running' || task.status === 'queued'
  const waiting = task.status === 'waiting_approval'
  const waitingQuestion = waiting && task.pending_approval?.kind === 'question'
  const live = active || waiting
  const canResume = Boolean(task.can_resume) && (task.status === 'failed' || task.status === 'stopped')
  const canFollowup = Boolean(task.can_followup ?? task.can_resume) && (task.status === 'done' || task.status === 'failed' || task.status === 'stopped')
  const execCount = steps.filter((s) => s.action === 'run_command' || s.action === 'run_python').length
  const latest = steps.at(-1)
  const liveTool = liveStream?.tools.at(-1)
  const currentText = waiting
    ? waitingQuestion
      ? '已暂停，等待你回答问题后继续'
      : '已暂停，等待你确认后继续'
    : task.status === 'queued'
      ? '已进入执行队列，轮到时自动开始'
      : liveStream
        ? liveTool
          ? `正在调用 ${liveTool.name || '工具'}…`
          : liveStream.done
            ? '本轮回复完成，正在执行下一步…'
            : liveStream.content
              ? '模型正在生成回复…'
              : liveStream.reasoning
                ? '模型正在思考…'
                : `正在等待 ${liveStream.model || '模型'} 输出…`
        : latest
          ? `刚刚完成：${agentActionLabel(latest.action)}`
          : '正在规划第一步…'

  const mobileStatus = waiting
    ? '等待确认'
    : task.status === 'done'
      ? '已完成'
      : task.status === 'failed'
        ? '执行失败'
        : task.status === 'stopped'
          ? '已停止'
          : task.status === 'queued'
            ? '排队中'
            : '运行中'
  const mobileSteps = steps.length || task.step_count || 0

  return (
    <div className={cn('astra-v-agent-turn', live && 'is-live')}>
      <div className='astra-v-agent-mobile-strip'>
        <span className={cn('astra-v-agent-mobile-dot', task.status)} aria-hidden='true' />
        <span className='astra-v-agent-mobile-status'>
          {mobileStatus}
          {mobileSteps > 0 ? ` · ${mobileSteps} 步` : ''}
        </span>
        <span className='astra-v-agent-mobile-spacer' />
        {live && (
          <button
            type='button'
            className='astra-v-agent-mobile-stop'
            disabled={stopBusy}
            onClick={() => void stop()}
          >
            {stopBusy ? <Loader2 className='h-3 w-3 animate-spin' /> : <Square className='h-3 w-3' />}
            {task.status === 'queued' ? '取消' : '停止'}
          </button>
        )}
        <button type='button' className='astra-v-agent-mobile-open' onClick={() => openWorkspace()}>
          <PanelRight className='h-3.5 w-3.5' />
          执行详情
        </button>
      </div>
      <div className='astra-v-agent-top'>
        <span className='astra-v-agent-avatar'>
          <Bot className='h-3.5 w-3.5' />
        </span>
        <div className='astra-v-agent-meta'>
          <b>{task.title || 'Agent 任务'}</b>
          <small>
            {task.model || fallbackModel} · {task.step_count || steps.length || 0} 步
            {task.route && task.route.executor && task.route.executor !== task.route.planner ? (
              <span
                title={[
                  task.route.reason,
                  task.route.planner_channels ? `规划 ${task.route.planner_channels} 个可用渠道` : '',
                  task.route.executor_channels ? `执行 ${task.route.executor_channels} 个可用渠道` : '',
                ].filter(Boolean).join(' · ')}
              >
                {' '}· 规划 {task.route.planner} / 执行 {task.route.executor}
                {typeof task.route.executor_channels === 'number' && task.route.executor_channels > 1 ? `（${task.route.executor_channels} 渠道）` : ''}
              </span>
            ) : null}
            {task.group === 'provider' ? ' · 使用你的 API Key' : ` · 花费 ${fmtCost(task.cost_quota)}`}
            {task.permission_mode ? ` · ${AGENT_MODE_LABEL[task.permission_mode] || task.permission_mode}` : ''}
          </small>
        </div>
        <div className='astra-v-agent-top-actions'>
          <StatusPill status={task.status} question={waitingQuestion} />
          {(artifacts.length > 0 || steps.length > 0) && (
            <button type='button' className='astra-v-agent-linkbtn' onClick={() => openWorkspace()}>
              <PanelRight className='h-3.5 w-3.5' />
              工作区
            </button>
          )}
          {live && (
            <button type='button' onClick={() => void stop()} disabled={stopBusy} className='astra-v-agent-stop'>
              {stopBusy ? <Loader2 className='h-3 w-3 animate-spin' /> : <Square className='h-3 w-3' />}
              {task.status === 'queued' ? '取消排队' : '停止'}
            </button>
          )}
        </div>
      </div>

      {(task.followups || []).length > 0 && (() => {
        const fs = task.followups || []
        const older = fs.slice(0, -1)
        const latest = fs.at(-1)
        return (
          <div className='astra-v-agent-followups'>
            {older.length > 0 && (
              <details className='astra-v-agent-followup-more'>
                <summary>此前的 {older.length} 条追加要求</summary>
                <div className='astra-v-agent-followup-old'>
                  {older.map((f, i) => {
                    const atts = (task.attachments || []).filter((a) => Number(a.followup_index || 0) === i + 1)
                    return (
                      <div key={i} className='astra-v-agent-followup'>
                        <span>追加要求 {i + 1}</span>
                        <p>{f}</p>
                        {atts.length > 0 && (
                          <div className='astra-v-agent-followup-meta-atts'>
                            {atts.map((a, ai) => (
                              <i key={`${a.id || a.name}-${ai}`}>{a.kind === 'image' ? '图片' : '文件'} · {a.name}</i>
                            ))}
                          </div>
                        )}
                      </div>
                    )
                  })}
                </div>
              </details>
            )}
            {(() => {
              const atts = (task.attachments || []).filter((a) => Number(a.followup_index || 0) === fs.length)
              return (
                <div className='astra-v-agent-followup is-latest'>
                  <span>追加要求 {fs.length}</span>
                  <p>{latest}</p>
                  {atts.length > 0 && (
                    <div className='astra-v-agent-followup-meta-atts'>
                      {atts.map((a, ai) => (
                        <i key={`${a.id || a.name}-${ai}`}>{a.kind === 'image' ? '图片' : '文件'} · {a.name}</i>
                      ))}
                    </div>
                  )}
                </div>
              )
            })()}
          </div>
        )
      })()}

      {waiting && (
        <div className='astra-v-agent-inline-block'>
          <AgentApprovalBox task={task} onUpdated={(t) => setTask(t)} onToast={onToast} />
        </div>
      )}
      {task.project_hooks && task.project_hooks.count > 0 && (
        <div className='astra-v-agent-inline-block'>
          <AgentHooksTrustBox task={task} onUpdated={(t) => setTask(t)} onToast={onToast} />
        </div>
      )}

      {live && (
        <div className='astra-v-agent-live-status'>
          {task.status === 'queued' ? (
            <Loader2 className='h-3.5 w-3.5 animate-spin' />
          ) : waiting ? (
            <Clock className='h-3.5 w-3.5' />
          ) : (
            <span className='astra-v-stream-dots' aria-hidden='true'>
              <i />
              <i />
              <i />
            </span>
          )}
          <span>{currentText}</span>
          {live && conn === 'reconnecting' && <span className='astra-v-agent-conn-note'>· 正在重新连接</span>}
          {live && conn === 'fallback' && <span className='astra-v-agent-conn-note'>· 低频同步中</span>}
        </div>
      )}

      {live && liveStream && (
        <div className='astra-v-agent-live-stream' ref={liveStreamRef} aria-live='polite'>
          <div className='astra-v-agent-live-stream-head'>
            <span className='astra-v-agent-live-dot' aria-hidden='true' />
            <span className='astra-v-agent-live-model'>{liveStream.model || '模型'} · 第 {liveStream.step || 1} 步实时输出</span>
            {liveStream.done && <em>本轮生成完成</em>}
          </div>
          {liveStream.reasoning && (
            <details className='astra-v-agent-live-thought' open>
              <summary>思考过程</summary>
              <div className='astra-v-agent-live-reasoning'>
                {liveStream.reasoning}
                {!liveStream.done && <span className='astra-v-live-caret' aria-hidden='true' />}
              </div>
            </details>
          )}
          {liveStream.content && (
            <div className='astra-v-agent-live-content'>
              {liveStream.content}
              {!liveStream.done && liveStream.tools.length === 0 && <span className='astra-v-live-caret' aria-hidden='true' />}
            </div>
          )}
          {liveStream.tools.length > 0 && (
            <div className='astra-v-agent-live-tools'>
              {liveStream.tools.map((tool) => (
                <div key={tool.index} className='astra-v-agent-live-tool'>
                  <div className='astra-v-agent-live-tool-name'>
                    <Wrench className='h-3 w-3' />
                    <span>{tool.name ? `调用工具：${tool.name}` : '正在准备工具调用…'}</span>
                  </div>
                  {tool.arguments && <pre>{tool.arguments}</pre>}
                </div>
              ))}
            </div>
          )}
          {!liveStream.reasoning && !liveStream.content && liveStream.tools.length === 0 && (
            <div className='astra-v-agent-live-waiting'>
              <span className='astra-v-stream-dots' aria-hidden='true'><i /><i /><i /></span>
              <span>等待模型首字输出…</span>
            </div>
          )}
        </div>
      )}

      {live && (
        <div className='mt-2 flex items-center gap-1.5 rounded-xl border border-border/70 bg-muted/30 px-2.5 py-1.5'>
          <input
            value={steerText}
            onChange={(e) => setSteerText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                e.preventDefault()
                void submitSteer()
              }
            }}
            maxLength={2000}
            placeholder='中途追加要求：Agent 下一步会参考并纠偏，不打断当前任务'
            className='min-w-0 flex-1 bg-transparent text-[12px] text-foreground outline-none placeholder:text-muted-foreground'
          />
          <button
            type='button'
            disabled={!steerText.trim() || steerBusy}
            onClick={() => void submitSteer()}
            className='shrink-0 rounded-lg bg-foreground px-2.5 py-1 text-[11px] font-medium text-background disabled:opacity-40'
          >
            {steerBusy ? <Loader2 className='mx-auto h-3 w-3 animate-spin' /> : '发送纠偏'}
          </button>
        </div>
      )}

      {live && task.plan && task.plan.length > 0 && <PlanChecklist plan={task.plan} />}

      {task.subtasks && task.subtasks.length > 0 && (
        <details className='astra-v-agent-subtasks-wrap'>
          <summary>
            <Bot className='h-3 w-3' />
            子 Agent（{task.subtasks.length}）
            {task.subtasks.some((s) => s.background) && (
              <span className='rounded-full bg-violet-50 px-1.5 py-0.5 text-[10px] text-violet-700'>
                后台 {task.subtasks.filter((s) => s.background && (s.status === 'queued' || s.status === 'running')).length}
              </span>
            )}
            {task.subtasks.some((s) => s.workflow) && (
              <span className='rounded-full bg-indigo-50 px-1.5 py-0.5 text-[10px] text-indigo-700'>含工作流</span>
            )}
            <ChevronDown className='astra-v-reply-chevron h-3 w-3' />
          </summary>
          <AgentSubtasksList subtasks={task.subtasks} />
        </details>
      )}

      {steps.length > 0 && (
        <details
          className='astra-v-agent-steps'
          open={stepsOpen ?? live}
          onToggle={(e) => setStepsOpen(e.currentTarget.open)}
        >
          <summary>
            <Wrench className='h-3 w-3' />
            {live ? `执行过程 · ${steps.length} 步` : `已完成 ${steps.length} 步 · 查看过程`}
            {task.trace && (
              <span className='astra-v-agent-steps-meta'>
                {fmtDuration(task.trace.duration_ms)}{task.group === 'provider' ? '' : ` · ${fmtCost(task.cost_quota)}`}
              </span>
            )}
            <ChevronDown className='astra-v-reply-chevron h-3 w-3' />
          </summary>
          <div className='astra-v-agent-step-list'>
            {steps.map((s, idx) => (
              <div key={s.index} className={cn('astra-v-agent-step', live && idx === steps.length - 1 && 'is-latest')}>
                <span className='astra-v-agent-step-no'>{s.index}</span>
                <div className='min-w-0 flex-1'>
                  <div className='astra-v-agent-step-name'>
                    {agentActionLabel(s.action)}
                    {s.model && s.model !== (task.model || fallbackModel) ? <em title='本步实际使用的执行模型'>{s.model}</em> : null}
                    {s.duration_ms ? <em>{(s.duration_ms / 1000).toFixed(1)}s</em> : null}
                    {s.images && s.images.length > 0 ? <em title={s.images.join('、')}>已看图 ×{s.images.length}</em> : null}
                  </div>
                  {s.thought && (s.thought.length > 96 ? (
                    <details className='astra-v-agent-step-thought-more'>
                      <summary>{s.thought.slice(0, 84)}…</summary>
                      <div className='astra-v-agent-step-thought'>{s.thought}</div>
                    </details>
                  ) : (
                    <div className='astra-v-agent-step-thought'>{s.thought}</div>
                  ))}
                  {s.input && s.action !== 'finish' && (
                    <details className='astra-v-agent-step-detail'>
                      <summary>查看输入</summary>
                      <pre>{s.input}</pre>
                    </details>
                  )}
                  {s.output && (
                    <details className='astra-v-agent-step-detail'>
                      <summary>查看结果</summary>
                      <pre>{s.output}</pre>
                    </details>
                  )}
                </div>
              </div>
            ))}
          </div>
        </details>
      )}

      {artifacts.length > 0 && (
        <div className='astra-v-agent-files'>
          <div className='astra-v-agent-files-head'>
            <span>交付文件</span>
            <small>{artifacts.length}</small>
          </div>
          {artifacts.map((a) => (
            <div key={a.name} className='astra-v-agent-file-row'>
              <button
                type='button'
                onClick={() => void openPreview(a.name)}
                className='astra-v-agent-file-main'
                title={`预览 ${a.name}`}
              >
                <FileText className='h-3.5 w-3.5 shrink-0' />
                <span className='truncate'>{a.name}</span>
                <small>{fmtSize(a.size)}</small>
                <Eye className='h-3.5 w-3.5 shrink-0 opacity-60' />
              </button>
              <button
                type='button'
                aria-label={`下载 ${a.name}`}
                title='下载'
                className='astra-v-agent-file-act'
                onClick={() => onDownload(task.id, a.name)}
              >
                <Download className='h-3.5 w-3.5' />
              </button>
              <button
                type='button'
                aria-label={`${a.name} 历史版本`}
                title='版本历史 / 对比 / 恢复'
                className='astra-v-agent-file-act'
                onClick={() => {
                  setDrawerTab('files')
                  setDrawerOpen(true)
                  void openVersions(a.name)
                }}
              >
                <History className='h-3.5 w-3.5' />
              </button>
            </div>
          ))}
        </div>
      )}

      {task.status === 'done' && task.result && (
        <div className='astra-v-agent-result'>
          <div className='astra-v-agent-result-tools'>
            <button type='button' onClick={() => void copyText(task.result, '答复')}>
              <Copy className='h-3 w-3' />
              复制答复
            </button>
          </div>
          <Markdown breaks className='max-w-none'>
            {task.result}
          </Markdown>
        </div>
      )}
      {task.status === 'failed' && (
        <div className='astra-v-agent-turn-note err'>{task.error ? `任务失败：${task.error}` : '任务执行失败，请重试或换个模型。'}</div>
      )}
      {task.status === 'stopped' && (
        <div className='astra-v-agent-turn-note'>任务已停止{task.group === 'provider' ? '。' : `，已消耗 ${fmtCost(task.cost_quota)}。`}</div>
      )}

      {canResume && (
        <div className='astra-v-agent-resume-row'>
          <button type='button' className='astra-v-agent-resume' disabled={resumeBusy} onClick={() => void resume()}>
            {resumeBusy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <RotateCcw className='h-3.5 w-3.5' />}
            断点续跑
          </button>
          <span>沿用原工作区、步骤与计划继续执行（原工作区在任务结束后保留 1 小时）。</span>
        </div>
      )}

      {canFollowup && !live && (
        <div className='astra-v-agent-followup-box'>
          {!followupOpen ? (
            <button type='button' className='astra-v-agent-followup-trigger' onClick={() => setFollowupOpen(true)}>
              <Send className='h-3.5 w-3.5' />
              继续追问
              <span>沿用当前工作区、文件和历史步骤继续执行</span>
            </button>
          ) : (
            <>
              <textarea
                className='astra-v-agent-followup-input'
                rows={2}
                autoFocus
                value={followupText}
                placeholder='继续修改这个任务，例如：把结论改成三条，并更新 summary.md'
                onChange={(e) => setFollowupText(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && !e.shiftKey) {
                    e.preventDefault()
                    void submitFollowup()
                  }
                }}
              />
              <div className='astra-v-agent-followup-atts'>
                {followupAtts.map((a) => (
                  <span key={a.id} className='astra-v-agent-followup-att'>
                    {a.kind === 'image' && a.dataUrl ? <img src={a.dataUrl} alt='' /> : <FileText className='h-3 w-3' />}
                    <span>{a.name}</span>
                    <button
                      type='button'
                      aria-label={`移除 ${a.name}`}
                      onClick={() => setFollowupAtts((prev) => prev.filter((x) => x.id !== a.id))}
                    >
                      <X className='h-3 w-3' />
                    </button>
                  </span>
                ))}
                <button
                  type='button'
                  className='astra-v-agent-followup-att-add'
                  disabled={followupAttBusy || followupAtts.length >= 4}
                  onClick={() => followupFileRef.current?.click()}
                >
                  {followupAttBusy ? <Loader2 className='h-3 w-3 animate-spin' /> : <Paperclip className='h-3 w-3' />}
                  添加图片或文件
                </button>
                <input
                  ref={followupFileRef}
                  type='file'
                  multiple
                  accept={ATTACHMENT_ACCEPT}
                  className='hidden'
                  onChange={(e) => {
                    void onPickFollowupFiles(e.target.files)
                    e.target.value = ''
                  }}
                />
                <span className='astra-v-agent-followup-att-hint'>最多 4 个；图片需选择支持视觉的模型</span>
              </div>
              <div className='astra-v-agent-followup-actions'>
                <label>
                  权限
                  <select value={followupMode} onChange={(e) => setFollowupMode(e.target.value)}>
                    {AGENT_MODE_OPTIONS.map((m) => (
                      <option key={m.value} value={m.value}>
                        {AGENT_MODE_LABEL[m.value] || m.label}
                      </option>
                    ))}
                  </select>
                </label>
                <span className='astra-v-agent-followup-hint'>Enter 发送 · Shift+Enter 换行</span>
                <button
                  type='button'
                  className='astra-v-agent-followup-cancel'
                  disabled={followupBusy}
                  onClick={() => {
                    setFollowupOpen(false)
                    setFollowupText('')
                    setFollowupAtts([])
                  }}
                >
                  取消
                </button>
                <button
                  type='button'
                  className='astra-v-agent-followup-send'
                  disabled={(!followupText.trim() && followupAtts.length === 0) || followupBusy}
                  onClick={() => void submitFollowup()}
                >
                  {followupBusy ? <Loader2 className='h-3 w-3 animate-spin' /> : <Send className='h-3 w-3' />}
                  继续执行
                </button>
              </div>
            </>
          )}
        </div>
      )}

      {drawerOpen && (
        <>
          <div className='astra-v-agent-drawer-mask' onClick={() => setDrawerOpen(false)} />
          <aside className='astra-v-agent-drawer' role='dialog' aria-label='Agent 工作区'>
            <div className='astra-v-agent-drawer-head'>
              <div className='min-w-0 flex-1'>
                <b>工作区</b>
                <small className='block truncate'>{task.title || 'Agent 任务'} · {task.model || fallbackModel}{task.project_name ? ` · 项目 ${task.project_name}` : ''}</small>
              </div>
              <button type='button' className='astra-v-agent-drawer-close' aria-label='关闭工作区' onClick={() => setDrawerOpen(false)}>
                <X className='h-4 w-4' />
              </button>
            </div>
            <div className='astra-v-agent-drawer-stats'>
              <span>
                <Clock className='h-3 w-3' />
                {fmtDuration(task.trace?.duration_ms || steps.reduce((sum, s) => sum + (s.duration_ms || 0), 0))}
              </span>
              <span>{task.step_count || steps.length} 步</span>
              {task.trace && <span>{task.trace.model_calls} 模型 · {task.trace.tool_calls} 工具</span>}
              {task.trace && task.trace.prompt_tokens > 0 && (
                <span className={cn((task.trace.cache_hit_rate || 0) >= 0.5 && 'good')}>
                  缓存 {Math.round((task.trace.cache_hit_rate || 0) * 100)}%
                </span>
              )}
              {task.group !== 'provider' && <span>{fmtCost(task.cost_quota)}</span>}
            </div>
            {(task.granted_tools || []).length > 0 && (
              <div className='astra-v-agent-grants'>
                本任务已始终允许：{(task.granted_tools || []).map((x) => agentActionLabel(x)).join('、')}
              </div>
            )}
            <div className='astra-v-agent-drawer-tabs'>
              <button
                type='button'
                className={cn(drawerTab === 'files' && 'active')}
                onClick={() => setDrawerTab('files')}
              >
                文件 {artifacts.length > 0 ? <em>{artifacts.length}</em> : null}
              </button>
              <button
                type='button'
                className={cn(drawerTab === 'terminal' && 'active')}
                onClick={() => setDrawerTab('terminal')}
              >
                终端 {execCount > 0 ? <em>{execCount}</em> : null}
              </button>
              <button type='button' className={cn(drawerTab === 'history' && 'active')} onClick={() => setDrawerTab('history')}>
                历史
              </button>
              <button type='button' className={cn(drawerTab === 'trace' && 'active')} onClick={() => setDrawerTab('trace')}>
                运行日志
              </button>
              <button
                type='button'
                className={cn('inline-flex items-center gap-1', drawerTab === 'comments' && 'active')}
                onClick={() => setDrawerTab('comments')}
              >
                <MessageSquare className='h-3.5 w-3.5' />
                协作 {commentCount > 0 ? <em>{commentCount}</em> : null}
              </button>
            </div>
            <div className='astra-v-agent-drawer-body'>
              {drawerTab === 'files' && (
                  !artifactPanel ? (
                    <div className='astra-v-agent-drawer-files'>
                      {artifacts.length === 0 && (
                        <div className='astra-v-agent-hint muted'>
                          {live ? '产物生成后会出现在这里。' : '还没有产物文件。'}
                        </div>
                      )}
                      {artifacts.map((a) => (
                        <div key={a.name} className='astra-v-agent-drawer-file'>
                          <button type='button' className='astra-v-agent-drawer-file-main' onClick={() => void openPreview(a.name)}>
                            <FileText className='h-4 w-4 shrink-0' />
                            <span className='min-w-0 flex-1'>
                              <b className='block truncate'>{a.name}</b>
                              <small>
                                {typeof a.step === 'number' && a.step > 0 ? `第 ${a.step} 步 · ` : ''}
                                {fmtSize(a.size)} · 点击预览
                              </small>
                            </span>
                            <Eye className='h-3.5 w-3.5 shrink-0 opacity-60' />
                          </button>
                          <button
                            type='button'
                            className='astra-v-agent-drawer-file-btn'
                            title='下载文件'
                            onClick={() => onDownload(task.id, a.name)}
                          >
                            <Download className='h-3.5 w-3.5' />
                            下载
                          </button>
                          <button
                            type='button'
                            className='astra-v-agent-drawer-file-btn'
                            title='历史版本 / 对比 / 恢复'
                            onClick={() => void openVersions(a.name)}
                          >
                            <History className='h-3.5 w-3.5' />
                            版本
                          </button>
                        </div>
                      ))}
                      {artifacts.length > 0 && (
                        <div className='astra-v-agent-drawer-note'>点击文件可预览内容；每次写入会自动保留历史版本，可对比或恢复。</div>
                      )}
                    </div>
                  ) : (
                    <div className='astra-v-agent-drawer-version'>
                      <div className='astra-v-agent-artifact-panel-head'>
                        <span className='inline-flex min-w-0 items-center gap-1.5'>
                          {artifactPanel.mode === 'diff' ? (
                            <GitCompare className='h-3.5 w-3.5' />
                          ) : artifactPanel.mode === 'preview' ? (
                            <Eye className='h-3.5 w-3.5' />
                          ) : (
                            <History className='h-3.5 w-3.5' />
                          )}
                          <b className='truncate'>{artifactPanel.name}</b>
                          <small>
                            {artifactPanel.mode === 'diff'
                              ? '版本对比'
                              : artifactPanel.mode === 'preview'
                                ? artifactPanel.preview
                                  ? `${fmtSize(artifactPanel.preview.size)}`
                                  : '文件预览'
                                : '历史版本'}
                          </small>
                        </span>
                        <span className='inline-flex flex-wrap items-center justify-end gap-1.5'>
                          {artifactPanel.mode === 'diff' && (
                            <button type='button' className='astra-v-agent-mini-btn' onClick={() => void openVersions(artifactPanel.name)}>
                              返回版本列表
                            </button>
                          )}
                          {artifactPanel.mode === 'preview' && artifactPanel.preview?.kind === 'text' && (
                            <button
                              type='button'
                              className='astra-v-agent-mini-btn'
                              onClick={() => void copyText(artifactPanel.preview?.text || '', '内容')}
                            >
                              <Copy className='h-3 w-3' />
                              复制
                            </button>
                          )}
                          {artifactPanel.mode === 'preview' && artifactPanel.preview?.kind === 'text' && canvasKind && (
                            <button type='button' className='astra-v-agent-mini-btn' onClick={() => setCanvasCodeView((v) => !v)}>
                              {canvasCodeView ? <Eye className='h-3 w-3' /> : <Code2 className='h-3 w-3' />}
                              {canvasCodeView ? '画布预览' : '查看源码'}
                            </button>
                          )}
                          {artifactPanel.mode === 'preview' && artifactPanel.preview?.kind === 'text' && canvasKind && !canvasCodeView && (
                            <button
                              type='button'
                              className='astra-v-agent-mini-btn'
                              onClick={() => {
                                setCanvasViewport('desktop')
                                setCanvasFull(true)
                              }}
                            >
                              <Maximize2 className='h-3 w-3' />
                              全屏画布
                            </button>
                          )}
                          {artifactPanel.mode === 'preview' && artifactPanel.preview?.kind === 'text' && !canvasKind && /\.(md|markdown)$/i.test(artifactPanel.name) && (
                            <button type='button' className='astra-v-agent-mini-btn' onClick={() => setMdRendered((v) => !v)}>
                              {mdRendered ? '查看源码' : '渲染预览'}
                            </button>
                          )}
                          {artifactPanel.mode === 'preview' && (
                            <button
                              type='button'
                              className='astra-v-agent-mini-btn'
                              onClick={() => onDownload(task.id, artifactPanel.name)}
                            >
                              <Download className='h-3 w-3' />
                              下载
                            </button>
                          )}
                          <button
                            type='button'
                            className='astra-v-agent-mini-btn'
                            onClick={() => setArtifactPanel(null)}
                          >
                            <ArrowLeft className='h-3 w-3' />
                            文件列表
                          </button>
                        </span>
                      </div>
                      {artifactPanel.error && <div className='astra-v-agent-err'>{artifactPanel.error}</div>}
                      {artifactPanel.loading && (
                        <div className='astra-v-agent-hint'>
                          <Loader2 className='h-3 w-3 animate-spin' />
                          {artifactPanel.mode === 'diff'
                            ? '正在生成差异…'
                            : artifactPanel.mode === 'preview'
                              ? '正在加载文件…'
                              : '正在加载历史版本…'}
                        </div>
                      )}
                      {!artifactPanel.loading && artifactPanel.mode === 'preview' && artifactPanel.preview && (
                        <div className='astra-v-agent-preview'>
                          {artifactPanel.preview.kind === 'image' && artifactPanel.preview.dataUrl && (
                            <img className='astra-v-agent-preview-img' src={artifactPanel.preview.dataUrl} alt={artifactPanel.name} />
                          )}
                          {artifactPanel.preview.kind === 'binary' && (
                            <div className='astra-v-agent-preview-binary'>
                              <FileText className='h-5 w-5' />
                              <div>
                                <b>该文件是二进制格式，无法在页面内预览</b>
                                <small>大小 {fmtSize(artifactPanel.preview.size)}，请下载后用本地应用打开。</small>
                              </div>
                            </div>
                          )}
                          {artifactPanel.preview.kind === 'text' && (
                            <>
                              {canvasKind && !canvasCodeView ? (
                                <div className='astra-v-agent-canvas'>
                                  <iframe
                                    className='astra-v-agent-canvas-frame'
                                    srcDoc={canvasDoc}
                                    sandbox=''
                                    referrerPolicy='no-referrer'
                                    title={`${artifactPanel.name} 隔离画布预览`}
                                  />
                                  <div className='astra-v-agent-canvas-foot'>
                                    隔离画布预览 · 脚本、表单提交与外部 frame 已禁用
                                  </div>
                                </div>
                              ) : /\.(md|markdown)$/i.test(artifactPanel.name) && mdRendered ? (
                                <div className='astra-v-agent-preview-md'>
                                  <Markdown breaks className='max-w-none'>
                                    {artifactPanel.preview.text || ''}
                                  </Markdown>
                                </div>
                              ) : (
                                <pre className='astra-v-agent-preview-code'>{artifactPanel.preview.text || ''}</pre>
                              )}
                              {artifactPanel.preview.truncated && (
                                <div className='astra-v-agent-preview-note'>文件较大，仅预览前 400KB，完整内容请下载查看。</div>
                              )}
                            </>
                          )}
                        </div>
                      )}
                      {!artifactPanel.loading && artifactPanel.mode === 'versions' && (
                        <div className='astra-v-agent-version-list'>
                          {(artifactPanel.versions || []).length === 0 && <div className='astra-v-agent-hint muted'>暂时没有版本记录</div>}
                          {(artifactPanel.versions || []).map((v) => (
                            <div key={v.version} className={cn('astra-v-agent-version-row', v.current && 'is-current')}>
                              <div className='min-w-0 flex-1'>
                                <div className='astra-v-agent-version-title'>
                                  {v.current ? '当前版本' : fmtArtifactTime(v.created_at)}
                                  {v.current && <small>正在使用</small>}
                                </div>
                                <div className='astra-v-agent-version-meta'>
                                  {fmtSize(v.size)}
                                  {v.sha256 ? ` · ${v.sha256.slice(0, 10)}` : ''}
                                </div>
                              </div>
                              {!v.current && (
                                <div className='astra-v-agent-version-actions'>
                                  <button type='button' className='astra-v-agent-mini-btn' onClick={() => void openDiff(artifactPanel.name, v.version)}>
                                    <GitCompare className='h-3 w-3' />
                                    对比当前
                                  </button>
                                  <button
                                    type='button'
                                    className='astra-v-agent-mini-btn primary'
                                    disabled={Boolean(artifactPanel.busyVersion)}
                                    onClick={() => void restoreVersion(artifactPanel.name, v.version)}
                                  >
                                    {artifactPanel.busyVersion === v.version ? <Loader2 className='h-3 w-3 animate-spin' /> : <RotateCcw className='h-3 w-3' />}
                                    恢复
                                  </button>
                                </div>
                              )}
                            </div>
                          ))}
                        </div>
                      )}
                      {!artifactPanel.loading && artifactPanel.mode === 'diff' && artifactPanel.diff && (
                        <div className='astra-v-agent-diff-wrap'>
                          <div className='astra-v-agent-diff-meta'>
                            <span>
                              {artifactPanel.diff.from_version ? `版本 ${artifactPanel.diff.from_version}` : '历史版本'} → 当前
                            </span>
                            <span className='add'>+{artifactPanel.diff.added}</span>
                            <span className='del'>-{artifactPanel.diff.deleted}</span>
                          </div>
                          {artifactPanel.diff.message && <div className='astra-v-agent-hint muted'>{artifactPanel.diff.message}</div>}
                          <DiffLines diff={artifactPanel.diff.diff || ''} />
                        </div>
                      )}
                    </div>
                  )
              )}
              {drawerTab === 'terminal' && <AgentTerminalPanel steps={steps} onToast={onToast} />}
              {drawerTab === 'history' && (
                <CheckpointPanel
                  taskId={task.id}
                  status={task.status}
                  embedded
                  autoOpen
                  onRestored={() => setStreamEpoch((n) => n + 1)}
                  onToast={onToast}
                />
              )}
              {drawerTab === 'trace' && (
                <TracePanel taskId={task.id} trace={task.trace} onToast={onToast} embedded autoOpen />
              )}
              {drawerTab === 'comments' && (
                <TaskCommentsPanel taskId={task.id} onToast={onToast} onCountChange={setCommentCount} />
              )}
            </div>
          </aside>
        </>
      )}

      {canvasFull &&
        canvasKind &&
        artifactPanel?.preview?.kind === 'text' &&
        createPortal(
          <div
            className='astra-v-agent-canvas-modal'
            role='dialog'
            aria-modal='true'
            aria-label={`${artifactPanel.name} 全屏画布`}
            onMouseDown={(e) => {
              if (e.target === e.currentTarget) setCanvasFull(false)
            }}
          >
            <div className='astra-v-agent-canvas-modal-card'>
              <header className='astra-v-agent-canvas-modal-head'>
                <span className='min-w-0 flex items-center gap-2'>
                  <Maximize2 className='h-4 w-4 shrink-0' />
                  <b className='truncate'>{artifactPanel.name}</b>
                  <small>隔离画布</small>
                </span>
                <span className='flex items-center gap-1.5'>
                  <button
                    type='button'
                    className={cn('astra-v-agent-mini-btn', canvasViewport === 'desktop' && 'primary')}
                    onClick={() => setCanvasViewport('desktop')}
                  >
                    <Monitor className='h-3.5 w-3.5' />
                    桌面
                  </button>
                  <button
                    type='button'
                    className={cn('astra-v-agent-mini-btn', canvasViewport === 'mobile' && 'primary')}
                    onClick={() => setCanvasViewport('mobile')}
                  >
                    <Smartphone className='h-3.5 w-3.5' />
                    手机
                  </button>
                  <button
                    type='button'
                    className='astra-v-agent-mini-btn'
                    onClick={() => setCanvasFull(false)}
                    aria-label='关闭全屏画布'
                  >
                    <X className='h-3.5 w-3.5' />
                    关闭
                  </button>
                </span>
              </header>
              <div className={cn('astra-v-agent-canvas-modal-body', canvasViewport === 'mobile' && 'is-mobile')}>
                <iframe
                  className='astra-v-agent-canvas-frame'
                  srcDoc={canvasDoc}
                  sandbox=''
                  referrerPolicy='no-referrer'
                  title={`${artifactPanel.name} 全屏画布预览`}
                />
              </div>
            </div>
          </div>,
          document.body
        )}
    </div>
  )
}
