import { CheckCircle2, ClipboardCopy, FileText, Loader2, Plus, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'

import { agentJson } from './agent'
import type { AgentProject } from './projects'

interface AgentSpec {
  id: number
  project_id: number
  user_id: number
  title: string
  problem: string
  requirements: string
  acceptance: string
  status: 'draft' | 'approved' | 'archived'
  task_count: number
  approved_at: number
  created_at: number
  updated_at: number
}

function timeAgo(ts: number) {
  if (!ts) return ''
  const d = Math.max(0, Math.floor(Date.now() / 1000) - ts)
  if (d < 60) return '刚刚'
  if (d < 3600) return `${Math.floor(d / 60)} 分钟前`
  if (d < 86400) return `${Math.floor(d / 3600)} 小时前`
  return `${Math.floor(d / 86400)} 天前`
}

export function AgentSpecsPanel({ projects, activeProjectId, showToast }: {
  projects: AgentProject[]
  activeProjectId: number
  showToast: (msg: string) => void
}) {
  const [projectId, setProjectId] = useState(activeProjectId)
  const [items, setItems] = useState<AgentSpec[]>([])
  const [loading, setLoading] = useState(false)
  const [creating, setCreating] = useState(false)
  const [busy, setBusy] = useState(false)
  const [title, setTitle] = useState('')
  const [problem, setProblem] = useState('')
  const [requirements, setRequirements] = useState('')
  const [acceptance, setAcceptance] = useState('')

  useEffect(() => {
    if (activeProjectId) setProjectId(activeProjectId)
  }, [activeProjectId])

  const project = projects.find((p) => p.id === projectId)
  const canWrite = !project || (project.access_role ? !['viewer'].includes(project.access_role) : true)
  const canApprove = !project || !project.access_role || ['owner', 'admin'].includes(project.access_role)

  const load = useCallback(async () => {
    if (!projectId) { setItems([]); return }
    setLoading(true)
    const r = await agentJson<AgentSpec[]>(`/api/xj/agent/projects/${projectId}/specs`)
    if (r.ok && Array.isArray(r.data)) setItems(r.data)
    else if (!r.ok) showToast(r.message || '读取 Spec 失败')
    setLoading(false)
  }, [projectId, showToast])

  useEffect(() => { void load() }, [load])

  const submit = async () => {
    if (!projectId || !title.trim() || busy) return
    setBusy(true)
    const r = await agentJson<AgentSpec>(`/api/xj/agent/projects/${projectId}/specs`, {
      method: 'POST',
      body: JSON.stringify({ title, problem, requirements, acceptance }),
    })
    setBusy(false)
    if (!r.ok) { showToast(r.message || '创建 Spec 失败'); return }
    setTitle(''); setProblem(''); setRequirements(''); setAcceptance(''); setCreating(false)
    showToast('Spec 已创建，可审批后关联任务执行')
    void load()
  }

  const approve = async (id: number) => {
    const r = await agentJson(`/api/xj/agent/specs/${id}/approve`, { method: 'POST' })
    if (!r.ok) { showToast(r.message || '审批失败'); return }
    showToast('Spec 已审批通过')
    void load()
  }

  const remove = async (id: number) => {
    const r = await agentJson(`/api/xj/agent/specs/${id}`, { method: 'DELETE' })
    if (!r.ok) { showToast(r.message || '删除失败'); return }
    showToast('Spec 已删除')
    void load()
  }

  const copySpec = async (s: AgentSpec) => {
    const text = `目标：实现需求《${s.title}》\n\n需求：\n${s.requirements || '（见任务描述）'}\n\n验收标准：\n${s.acceptance || '（无）'}`
    try {
      await navigator.clipboard.writeText(text)
      showToast('已复制 Spec，可粘贴到对话并开启 Goal 模式执行')
    } catch {
      showToast('复制失败，请手动选择文案复制')
    }
  }

  return (
    <div className='space-y-3'>
      <div className='flex items-center gap-2'>
        <select value={projectId} onChange={(e) => setProjectId(Number(e.target.value))} className='min-w-0 flex-1 rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none'>
          <option value={0}>选择项目查看需求 Spec</option>
          {projects.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
        {projectId > 0 && canWrite && (
          <button type='button' onClick={() => setCreating((v) => !v)} className='inline-flex shrink-0 items-center gap-1 rounded-lg border border-border px-2.5 py-1.5 text-[12px] hover:bg-muted/50'>
            <Plus className='h-3.5 w-3.5' /> 新建 Spec
          </button>
        )}
      </div>

      {creating && (
        <div className='space-y-2 rounded-xl border border-border/80 bg-muted/20 p-3'>
          <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={120} placeholder='需求标题，如：登录支持 OAuth' className='w-full rounded-lg border border-border bg-background px-2.5 py-2 text-[12.5px] outline-none focus:border-foreground' />
          <textarea value={problem} onChange={(e) => setProblem(e.target.value)} rows={2} placeholder='背景 / 当前问题（可选）' className='w-full resize-y rounded-lg border border-border bg-background px-2.5 py-2 text-[12px] outline-none focus:border-foreground' />
          <textarea value={requirements} onChange={(e) => setRequirements(e.target.value)} rows={4} placeholder='需求说明：要做什么、约束是什么（必填其一）' className='w-full resize-y rounded-lg border border-border bg-background px-2.5 py-2 text-[12px] outline-none focus:border-foreground' />
          <textarea value={acceptance} onChange={(e) => setAcceptance(e.target.value)} rows={3} placeholder='验收标准：逐条可验证，Agent 会按此调用 verify_goal' className='w-full resize-y rounded-lg border border-border bg-background px-2.5 py-2 text-[12px] outline-none focus:border-foreground' />
          <div className='flex justify-end gap-2'>
            <button type='button' onClick={() => setCreating(false)} className='rounded-lg border border-border px-3 py-1.5 text-[12px]'>取消</button>
            <button type='button' disabled={!title.trim() || (!requirements.trim() && !acceptance.trim()) || busy} onClick={() => void submit()} className='inline-flex items-center gap-1.5 rounded-lg bg-foreground px-3.5 py-1.5 text-[12px] font-medium text-background disabled:opacity-40'>
              {busy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <Plus className='h-3.5 w-3.5' />} 保存草稿
            </button>
          </div>
        </div>
      )}

      {loading && <div className='flex items-center gap-2 py-4 text-[12px] text-muted-foreground'><Loader2 className='h-3.5 w-3.5 animate-spin' /> 加载中…</div>}
      {!loading && projectId > 0 && items.length === 0 && (
        <div className='rounded-xl border border-dashed border-border px-4 py-6 text-center text-[12px] text-muted-foreground'>
          <FileText className='mx-auto mb-2 h-5 w-5' />
          还没有需求 Spec。先把需求写成可审批的文档，再关联任务执行，验收更稳。
        </div>
      )}
      {items.map((s) => (
        <div key={s.id} className='rounded-xl border border-border/80 p-3'>
          <div className='flex items-start justify-between gap-2'>
            <div className='min-w-0'>
              <div className='truncate text-[13px] font-semibold'>{s.title}</div>
              <div className='mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10.5px] text-muted-foreground'>
                <span className={s.status === 'approved' ? 'text-emerald-600' : s.status === 'archived' ? '' : 'text-amber-600'}>
                  {s.status === 'approved' ? '已审批' : s.status === 'archived' ? '已归档' : '草稿'}
                </span>
                <span>关联任务 {s.task_count}</span>
                <span>更新于 {timeAgo(s.updated_at)}</span>
              </div>
            </div>
            <div className='flex shrink-0 items-center gap-1'>
              {s.status === 'approved' && (
                <button type='button' title='复制到对话' onClick={() => void copySpec(s)} className='rounded-md border border-border p-1.5 hover:bg-muted/50'><ClipboardCopy className='h-3.5 w-3.5' /></button>
              )}
              {s.status === 'draft' && canApprove && (
                <button type='button' title='审批通过' onClick={() => void approve(s.id)} className='rounded-md border border-border p-1.5 text-emerald-600 hover:bg-muted/50'><CheckCircle2 className='h-3.5 w-3.5' /></button>
              )}
              {canApprove && (
                <button type='button' title='删除' onClick={() => void remove(s.id)} className='rounded-md border border-border p-1.5 text-red-500 hover:bg-muted/50'><Trash2 className='h-3.5 w-3.5' /></button>
              )}
            </div>
          </div>
          {s.requirements && <div className='mt-2 line-clamp-3 whitespace-pre-wrap text-[11.5px] text-muted-foreground'>{s.requirements}</div>}
          {s.acceptance && <div className='mt-1.5 rounded-lg bg-muted/30 px-2 py-1.5 text-[11px] text-muted-foreground'><span className='font-medium text-foreground/80'>验收：</span>{s.acceptance}</div>}
        </div>
      ))}
    </div>
  )
}
