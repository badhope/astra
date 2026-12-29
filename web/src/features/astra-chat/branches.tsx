import { Activity, AlertTriangle, ExternalLink, GitBranch, GitMerge, GitPullRequest, Loader2, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'

import { agentJson } from './agent'
import type { AgentProject } from './projects'

type QueueStats = {
  scope?: 'self' | 'global'
  running?: number
  queued?: number
  waiting_approval?: number
  active_total?: number
  active_users?: number
  active_projects?: number
  running_workers?: number
  stale_leases?: number
  oldest_queued_seconds?: number
  my_active_tasks: number
  my_queued?: number
  my_running?: number
  my_waiting_approval?: number
  workers_total?: number
  workers_online?: number
  workers_stale?: number
  alerts?: string[]
  paid_concurrency?: number
  free_concurrency?: number
  paid_user_concurrency?: number
  free_user_concurrency?: number
  max_active_per_user: number
}

type BranchTask = {
  task_id: number
  title: string
  status: string
  branch: string
  base_branch: string
  is_default_branch: boolean
  worktree_exists: boolean
  merge_status: string
  mergeable: boolean
  branch_busy_task_id?: number
  ahead: number
  behind: number
  dirty_files: number
  conflicts: string[]
  merged_at: number
  merge_commit: string
  pr_url: string
  pr_number: number
  pr_provider: string
  pr_state: string
  pr_base_branch: string
  pr_commit: string
  pr_created_at: number
  creator_name: string
  created_at: number
  updated_at: number
  finished_at: number
}

type BranchData = {
  project_id: number
  project_name: string
  default_branch: string
  branches: string[]
  tasks: BranchTask[]
  can_write: boolean
}

type HookMeta = { default_model: string; default_group: string }

type GitHookBrief = {
  id: number
  project_id: number
  name: string
  provider: string
  repo: string
  enabled: boolean
  token_set: boolean
  github_private_key_set: boolean
}

const PR_PROVIDER_LABEL: Record<string, string> = { github: 'PR', gitlab: 'MR', gitee: 'PR' }

const STATUS_LABEL: Record<string, string> = {
  queued: '排队中', running: '运行中', waiting_approval: '等待确认', done: '已完成',
  failed: '失败', stopped: '已停止', canceled: '已取消',
}

function fmtTime(ts: number) {
  if (!ts) return '—'
  const d = new Date(ts * 1000)
  return `${d.getMonth() + 1}/${d.getDate()} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

export function AgentBranchesPanel({ projects, activeProjectId, showToast }: {
  projects: AgentProject[]
  activeProjectId: number
  showToast: (msg: string) => void
}) {
  const project = projects.find((p) => p.id === activeProjectId) || null
  const [data, setData] = useState<BranchData | null>(null)
  const [queueStats, setQueueStats] = useState<QueueStats | null>(null)
  const [meta, setMeta] = useState<HookMeta>({ default_model: '', default_group: '' })
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [branch, setBranch] = useState('')
  const [prompt, setPrompt] = useState('')
  const [model, setModel] = useState('')
  const [group, setGroup] = useState('')
  const [mode, setMode] = useState('build')
  const [creating, setCreating] = useState(false)
  const [mergeConfirm, setMergeConfirm] = useState<number | null>(null)
  const [mergingId, setMergingId] = useState(0)
  const [resolvingId, setResolvingId] = useState(0)
  const [discardConfirm, setDiscardConfirm] = useState<number | null>(null)
  const [discardingId, setDiscardingId] = useState(0)
  const [creatingPrId, setCreatingPrId] = useState(0)
  const [prHooks, setPrHooks] = useState<GitHookBrief[]>([])
  const [prHookId, setPrHookId] = useState(0)
  const [hooksLoaded, setHooksLoaded] = useState(false)
  const [keepBranch, setKeepBranch] = useState(false)

  const load = useCallback(async () => {
    if (!project) {
      setData(null)
      return
    }
    setLoading(true)
    setError('')
    const [r, q] = await Promise.all([
      agentJson<BranchData>(`/api/astra/agent/projects/${project.id}/branches`),
      agentJson<QueueStats>('/api/astra/agent/queue/stats'),
    ])
    setLoading(false)
    if (q.ok && q.data) setQueueStats(q.data)
    if (!r.ok || !r.data) {
      setError(r.message || '读取分支信息失败')
      setData(null)
      return
    }
    setData(r.data)
  }, [project])

  useEffect(() => { void load() }, [load])
  useEffect(() => {
    void agentJson<HookMeta>('/api/astra/agent/git-hooks/meta').then((r) => {
      if (r.ok && r.data) setMeta(r.data)
    })
  }, [])
  useEffect(() => {
    if (!project) {
      setPrHooks([])
      setPrHookId(0)
      setHooksLoaded(true)
      return
    }
    setHooksLoaded(false)
    void agentJson<GitHookBrief[]>(`/api/astra/agent/git-hooks?project_id=${project.id}`).then((r) => {
      const ready = (r.ok && r.data ? r.data : []).filter((h) =>
        h.enabled && ['github', 'gitlab', 'gitee'].includes(String(h.provider).toLowerCase()) &&
        (h.token_set || (String(h.provider).toLowerCase() === 'github' && h.github_private_key_set)),
      )
      setPrHooks(ready)
      setPrHookId((prev) => (ready.some((h) => h.id === prev) ? prev : (ready[0]?.id || 0)))
      setHooksLoaded(true)
    })
  }, [project])

  const create = async () => {
    if (!project || creating) return
    if (!prompt.trim()) {
      showToast('请填写这个分支任务要做什么')
      return
    }
    const useModel = model.trim() || meta.default_model
    const useGroup = group.trim() || meta.default_group
    if (!useModel || !useGroup) {
      showToast('模型或分组未填写')
      return
    }
    setCreating(true)
    const r = await agentJson<{ id: number; branch: string }>('/api/astra/agent/tasks', {
      method: 'POST',
      body: JSON.stringify({
        project_id: project.id,
        branch: branch.trim(),
        prompt: prompt.trim(),
        model: useModel,
        group: useGroup,
        permission_mode: mode,
        confirmed: true,
        max_cost: 5,
      }),
    })
    setCreating(false)
    if (!r.ok) {
      showToast(r.message || '创建分支任务失败')
      void load()
      return
    }
    const b = r.data?.branch || branch.trim() || data?.default_branch || '默认分支'
    showToast(`已创建分支任务 #${r.data?.id}（${b}）`)
    setPrompt('')
    void load()
  }

  const merge = async (task: BranchTask) => {
    if (mergingId) return
    setMergingId(task.task_id)
    const r = await agentJson<{ merge_commit: string; branch: string }>(`/api/astra/agent/tasks/${task.task_id}/merge`, {
      method: 'POST',
      body: JSON.stringify({ keep_branch: keepBranch }),
    })
    setMergingId(0)
    setMergeConfirm(null)
    if (!r.ok) {
      showToast(r.message || '合并失败')
      void load()
      return
    }
    showToast(`已合并 ${task.branch} 到 ${data?.default_branch || '默认分支'}`)
    void load()
  }

  const resolveConflict = async (task: BranchTask) => {
    if (resolvingId) return
    setResolvingId(task.task_id)
    const r = await agentJson<{ resolved?: boolean; task_id?: number }>(`/api/astra/agent/tasks/${task.task_id}/resolve-conflict`, {
      method: 'POST',
      body: JSON.stringify({}),
    })
    setResolvingId(0)
    if (!r.ok) {
      showToast(r.message || '创建冲突修复任务失败')
      void load()
      return
    }
    showToast(r.message || '已创建冲突修复任务')
    void load()
  }

  const discardBranch = async (task: BranchTask) => {
    if (discardingId) return
    setDiscardingId(task.task_id)
    const r = await agentJson<{ branch_deleted?: boolean }>(`/api/astra/agent/tasks/${task.task_id}/discard-branch`, {
      method: 'POST',
      body: JSON.stringify({ keep_branch: false }),
    })
    setDiscardingId(0)
    setDiscardConfirm(null)
    if (!r.ok) {
      showToast(r.message || '放弃分支失败')
      void load()
      return
    }
    showToast(`已放弃分支 ${task.branch}`)
    void load()
  }

  const createPr = async (task: BranchTask) => {
    if (creatingPrId) return
    setCreatingPrId(task.task_id)
    const r = await agentJson<{ pr_url: string; pr_number: number; pr_provider: string }>(`/api/astra/agent/tasks/${task.task_id}/create-pr`, {
      method: 'POST',
      body: JSON.stringify({ hook_id: prHookId || undefined }),
    })
    setCreatingPrId(0)
    if (!r.ok) {
      showToast(r.message || '创建 PR/MR 失败')
      void load()
      return
    }
    showToast(r.message || `已创建 ${PR_PROVIDER_LABEL[r.data?.pr_provider || 'github'] || 'PR'}：${r.data?.pr_url || ''}`)
    void load()
  }

  if (!project) {
    return (
      <div className='rounded-xl border border-dashed border-border/80 px-4 py-8 text-center text-[12px] text-muted-foreground'>
        请先在「项目工作区」里选择一个项目，再查看或创建分支任务。
      </div>
    )
  }

  return (
    <div className='space-y-4'>
      <div className='rounded-xl border border-border/70 bg-muted/25 px-3 py-2.5 text-[12px] leading-relaxed text-muted-foreground'>
        <div className='flex items-center gap-1.5 font-medium text-foreground'>
          <GitBranch className='h-3.5 w-3.5' /> 分支级工作区
          <span className='ml-auto text-[11px] font-normal text-muted-foreground'>默认分支：{data?.default_branch || project.branch || 'main'}</span>
        </div>
        <div className='mt-1'>
          每个非默认分支使用独立工作树：不同分支可并行执行、互不覆盖文件；同一分支串行。默认分支使用主工作区，修改直接留在主工作区；分支任务完成后可合并回默认分支，或推送到 GitHub / GitLab / Gitee 创建 PR/MR；合并冲突会自动中止并保留分支工作树。
        </div>
      </div>

      {data && data.can_write && (
        <div className='rounded-xl border border-border/70 p-3'>
          <div className='mb-2 flex items-center gap-1.5 text-[12.5px] font-semibold'>
            <Plus className='h-3.5 w-3.5' /> 创建分支任务
          </div>
          <div className='grid gap-2 sm:grid-cols-2'>
            <label className='flex flex-col gap-1 text-[11px] text-muted-foreground'>
              分支名（留空 = 默认分支 {data.default_branch}）
              <input
                value={branch}
                onChange={(e) => setBranch(e.target.value)}
                placeholder='例如 feature/login'
                className='h-8 rounded-lg border border-border/80 bg-background px-2 text-[12px] text-foreground outline-none focus:border-foreground/60'
              />
            </label>
            <label className='flex flex-col gap-1 text-[11px] text-muted-foreground'>
              权限模式
              <select
                value={mode}
                onChange={(e) => setMode(e.target.value)}
                className='h-8 rounded-lg border border-border/80 bg-background px-2 text-[12px] text-foreground outline-none focus:border-foreground/60'
              >
                <option value='build'>build（可读写代码）</option>
                <option value='plan'>plan（只读分析）</option>
                <option value='edit'>edit（编辑文件）</option>
                <option value='guarded'>guarded（敏感操作需确认）</option>
              </select>
            </label>
            <label className='flex flex-col gap-1 text-[11px] text-muted-foreground'>
              模型（留空用默认 {meta.default_model || '默认'})
              <input
                value={model}
                onChange={(e) => setModel(e.target.value)}
                placeholder={meta.default_model || '默认模型'}
                className='h-8 rounded-lg border border-border/80 bg-background px-2 text-[12px] text-foreground outline-none focus:border-foreground/60'
              />
            </label>
            <label className='flex flex-col gap-1 text-[11px] text-muted-foreground'>
              分组（留空用默认 {meta.default_group || '默认'})
              <input
                value={group}
                onChange={(e) => setGroup(e.target.value)}
                placeholder={meta.default_group || '默认分组'}
                className='h-8 rounded-lg border border-border/80 bg-background px-2 text-[12px] text-foreground outline-none focus:border-foreground/60'
              />
            </label>
          </div>
          <textarea
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            rows={3}
            placeholder='描述这个分支要完成的任务，例如：新增登录接口并补充单元测试'
            className='mt-2 w-full resize-y rounded-lg border border-border/80 bg-background px-2.5 py-2 text-[12px] text-foreground outline-none focus:border-foreground/60'
          />
          <div className='mt-2 flex items-center gap-2'>
            <button
              type='button'
              onClick={() => void create()}
              disabled={creating}
              className='inline-flex items-center gap-1.5 rounded-lg bg-foreground px-3 py-1.5 text-[12px] font-medium text-background disabled:opacity-50'
            >
              {creating ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <Plus className='h-3.5 w-3.5' />}
              {creating ? '正在创建…' : '创建并运行'}
            </button>
            <span className='text-[11px] text-muted-foreground'>创建后会立即排队执行，可在对话任务里查看实时步骤。</span>
          </div>
        </div>
      )}

      <div className='flex items-center gap-2'>
        <div className='text-[12px] font-semibold'>分支任务与合并</div>
        <button
          type='button'
          onClick={() => void load()}
          disabled={loading}
          className='ml-auto inline-flex items-center gap-1 rounded-lg border border-border/70 px-2 py-1 text-[11px] text-muted-foreground hover:bg-muted disabled:opacity-50'
        >
          {loading ? <Loader2 className='h-3 w-3 animate-spin' /> : <RefreshCw className='h-3 w-3' />} 刷新
        </button>
        {data && data.can_write && (
          <label className='flex items-center gap-1 text-[11px] text-muted-foreground'>
            <input type='checkbox' checked={keepBranch} onChange={(e) => setKeepBranch(e.target.checked)} /> 合并后保留分支
          </label>
        )}
      </div>

      {queueStats && (
        <div className='flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border border-border/60 bg-muted/30 px-3 py-2 text-[11px] text-muted-foreground'>
          <span className='inline-flex items-center gap-1 font-medium text-foreground'><Activity className='h-3.5 w-3.5' />{queueStats.scope === 'global' ? '任务队列' : '我的任务队列'}</span>
          {queueStats.scope === 'global' ? (
            <>
              <span>全局运行中 <b className='text-foreground'>{queueStats.running ?? 0}</b></span>
              <span>排队 <b className={(queueStats.queued ?? 0) > 0 ? 'text-amber-700' : 'text-foreground'}>{queueStats.queued ?? 0}</b></span>
              <span>等待确认 <b className='text-foreground'>{queueStats.waiting_approval ?? 0}</b></span>
              <span>活跃 Worker <b className={((queueStats.workers_online ?? 0) > 0 ? 'text-foreground' : 'text-red-700')}>{queueStats.workers_online ?? queueStats.running_workers ?? 0}</b>{queueStats.workers_stale ? <span className='ml-1 text-red-600'>（失联 {queueStats.workers_stale}）</span> : null}</span>
              <span>活跃用户 {queueStats.active_users ?? 0} · 活跃项目 {queueStats.active_projects ?? 0}</span>
              {(queueStats.oldest_queued_seconds ?? 0) > 0 && <span>最早排队 {queueStats.oldest_queued_seconds} 秒</span>}
              {(queueStats.stale_leases ?? 0) > 0 && <span className='rounded bg-red-500/10 px-1.5 py-0.5 text-red-700'>过期租约 {queueStats.stale_leases}</span>}
              <span className='ml-auto'>全局并发上限：付费 {queueStats.paid_concurrency} / 免费 {queueStats.free_concurrency}</span>
            </>
          ) : (
            <>
              <span>运行中 <b className='text-foreground'>{queueStats.my_running ?? 0}</b></span>
              <span>排队 <b className={(queueStats.my_queued ?? 0) > 0 ? 'text-amber-700' : 'text-foreground'}>{queueStats.my_queued ?? 0}</b></span>
              <span>等待确认 <b className='text-foreground'>{queueStats.my_waiting_approval ?? 0}</b></span>
              <span className='ml-auto'>我的并发上限：付费 {Number(queueStats.paid_user_concurrency) < 0 ? '不限' : (queueStats.paid_user_concurrency ?? '-')} / 免费 {Number(queueStats.free_user_concurrency) < 0 ? '不限' : (queueStats.free_user_concurrency ?? '-')}</span>
            </>
          )}
          <span>我进行中 {queueStats.my_active_tasks}/{Number(queueStats.max_active_per_user) < 0 ? '不限' : queueStats.max_active_per_user}</span>
          {queueStats.scope === 'global' && (queueStats.alerts || []).length > 0 && (
            <div className='flex w-full flex-wrap gap-1.5 border-t border-border/50 pt-1.5'>
              {(queueStats.alerts || []).map((a, i) => (
                <span key={i} className='rounded bg-red-500/10 px-1.5 py-0.5 text-[10.5px] text-red-700'>{a}</span>
              ))}
            </div>
          )}
        </div>
      )}

      {error && <div className='rounded-lg border border-red-300/60 bg-red-50 px-3 py-2 text-[12px] text-red-700'>{error}</div>}
      {!loading && data && data.tasks.length === 0 && (
        <div className='rounded-xl border border-dashed border-border/80 px-4 py-6 text-center text-[12px] text-muted-foreground'>
          这个项目还没有分支任务。创建一个 feature 分支任务即可体验并行工作树。
        </div>
      )}
      <div className='space-y-2'>
        {data?.tasks.map((t) => {
          const canMerge = t.mergeable && data.can_write
          const merging = mergingId === t.task_id
          return (
            <div key={t.task_id} className='rounded-xl border border-border/70 px-3 py-2.5'>
              <div className='flex flex-wrap items-center gap-1.5'>
                <span className='inline-flex items-center gap-1 rounded-md bg-muted px-1.5 py-0.5 text-[11px] font-medium'>
                  <GitBranch className='h-3 w-3' /> {t.branch}
                </span>
                {t.is_default_branch && <span className='rounded bg-muted px-1.5 py-0.5 text-[10.5px] text-muted-foreground'>默认分支</span>}
                <span className='rounded-md border border-border/70 px-1.5 py-0.5 text-[10.5px] text-muted-foreground'>{STATUS_LABEL[t.status] || t.status}</span>
                <span className='text-[12px] font-medium'>#{t.task_id} {t.title}</span>
                <span className='ml-auto text-[11px] text-muted-foreground'>{t.creator_name ? `${t.creator_name} · ` : ''}{fmtTime(t.created_at)}</span>
              </div>
              {!t.is_default_branch && (
                <div className='mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-muted-foreground'>
                  <span>领先 {t.ahead} / 落后 {t.behind}</span>
                  <span>{t.worktree_exists ? `工作树存在${t.dirty_files > 0 ? `（未提交 ${t.dirty_files} 个文件）` : '（干净）'}` : '工作树不存在'}</span>
                  {t.merge_status === 'merged' && <span className='text-emerald-700'>已合并{t.merge_commit ? `：${t.merge_commit.slice(0, 8)}` : ''}{t.merged_at ? ` · ${fmtTime(t.merged_at)}` : ''}</span>}
                  {t.merge_status === 'conflict' && !t.merged_at && <span className='inline-flex items-center gap-1 text-red-700'><AlertTriangle className='h-3 w-3' /> 上次合并存在冲突</span>}
                  {t.merge_status === 'discarded' && <span className='text-amber-700'>已放弃该分支工作树</span>}
                  {t.branch_busy_task_id ? <span className='text-sky-700'>分支有运行中任务 #{t.branch_busy_task_id}</span> : null}
                  {t.pr_url && (
                    <a
                      href={t.pr_url}
                      target='_blank'
                      rel='noreferrer'
                      className='inline-flex items-center gap-1 rounded-md border border-emerald-500/40 bg-emerald-50 px-2 py-0.5 font-medium text-emerald-800 hover:bg-emerald-100'
                    >
                      <GitPullRequest className='h-3 w-3' /> {PR_PROVIDER_LABEL[t.pr_provider] || 'PR'} #{t.pr_number || '—'} · {t.pr_state === 'open' ? '已创建' : t.pr_state === 'merged' ? '已合并' : t.pr_state === 'closed' ? '已关闭' : t.pr_state}
                      <ExternalLink className='h-3 w-3' />
                    </a>
                  )}
                  {t.pr_url && t.pr_base_branch && <span>目标分支 {t.pr_base_branch}</span>}
                </div>
              )}
              {t.conflicts.length > 0 && (
                <div className='mt-1.5 rounded-lg border border-red-300/60 bg-red-50 px-2.5 py-1.5 text-[11px] text-red-700'>
                  冲突文件：{t.conflicts.join('、')}（合并已中止，主工作区未改动；解决冲突后可重试）
                </div>
              )}
              {canMerge && (
                <div className='mt-2 flex items-center gap-2'>
                  {mergeConfirm === t.task_id ? (
                    <>
                      <span className='text-[11px] text-muted-foreground'>确认将 {t.branch} 合并到 {data?.default_branch}？{keepBranch ? '（保留分支）' : '（合并后删除分支）'}</span>
                      <button
                        type='button'
                        disabled={merging}
                        onClick={() => void merge(t)}
                        className='inline-flex items-center gap-1 rounded-lg bg-foreground px-2.5 py-1 text-[11.5px] font-medium text-background disabled:opacity-50'
                      >
                        {merging ? <Loader2 className='h-3 w-3 animate-spin' /> : <GitMerge className='h-3 w-3' />} {merging ? '合并中…' : '确认合并'}
                      </button>
                      <button type='button' onClick={() => setMergeConfirm(null)} disabled={merging} className='rounded-lg border border-border/70 px-2 py-1 text-[11.5px] text-muted-foreground hover:bg-muted'>取消</button>
                    </>
                  ) : (
                    <button
                      type='button'
                      onClick={() => { setMergeConfirm(t.task_id); setDiscardConfirm(null) }}
                      className='inline-flex items-center gap-1 rounded-lg border border-border/80 px-2.5 py-1 text-[11.5px] font-medium hover:bg-muted'
                    >
                      <GitMerge className='h-3 w-3' /> 合并到 {data?.default_branch}
                    </button>
                  )}
                </div>
              )}
              {t.merge_status === 'conflict' && t.worktree_exists && data.can_write && !t.branch_busy_task_id && (
                <div className='mt-2 flex flex-wrap items-center gap-2'>
                  <button
                    type='button'
                    disabled={resolvingId === t.task_id}
                    onClick={() => void resolveConflict(t)}
                    className='inline-flex items-center gap-1 rounded-lg border border-amber-500/50 bg-amber-50 px-2.5 py-1 text-[11.5px] font-medium text-amber-800 hover:bg-amber-100 disabled:opacity-50'
                  >
                    {resolvingId === t.task_id ? <Loader2 className='h-3 w-3 animate-spin' /> : <AlertTriangle className='h-3 w-3' />}
                    {resolvingId === t.task_id ? '正在准备冲突修复…' : '用 Agent 解决冲突'}
                  </button>
                  <span className='text-[10.5px] text-muted-foreground'>在分支内合入默认分支并创建修复任务，完成后重新合并</span>
                </div>
              )}
              {!t.is_default_branch && t.worktree_exists && data.can_write && t.merge_status !== 'merged' && t.merge_status !== 'discarded' && !t.branch_busy_task_id && (
                <div className='mt-2 flex flex-wrap items-center gap-2'>
                  {!t.pr_url && t.status === 'done' && hooksLoaded && prHooks.length > 0 && (
                    <>
                      {prHooks.length > 1 && (
                        <select
                          value={prHookId}
                          onChange={(e) => setPrHookId(Number(e.target.value))}
                          disabled={creatingPrId === t.task_id}
                          className='h-7 rounded-lg border border-border/80 bg-background px-2 text-[11.5px] text-foreground outline-none focus:border-foreground/60'
                        >
                          {prHooks.map((h) => (
                            <option key={h.id} value={h.id}>{h.name || h.repo}（{h.provider}）</option>
                          ))}
                        </select>
                      )}
                      <button
                        type='button'
                        disabled={creatingPrId === t.task_id}
                        onClick={() => { setDiscardConfirm(null); setMergeConfirm(null); void createPr(t) }}
                        className='inline-flex items-center gap-1 rounded-lg border border-emerald-500/50 bg-emerald-50 px-2.5 py-1 text-[11.5px] font-medium text-emerald-800 hover:bg-emerald-100 disabled:opacity-50'
                      >
                        {creatingPrId === t.task_id ? <Loader2 className='h-3 w-3 animate-spin' /> : <GitPullRequest className='h-3 w-3' />}
                        {creatingPrId === t.task_id ? '正在推送并创建…' : `创建 ${PR_PROVIDER_LABEL[prHooks.find((h) => h.id === prHookId)?.provider || 'github'] || 'PR'}`}
                      </button>
                    </>
                  )}
                  {!t.pr_url && t.status === 'done' && hooksLoaded && prHooks.length === 0 && (
                    <span className='text-[10.5px] text-muted-foreground'>未配置可用的 GitHub / GitLab / Gitee 仓库自动化，暂时只能本地合并</span>
                  )}
                  {discardConfirm === t.task_id ? (
                    <>
                      <span className='text-[11px] text-red-700'>确认放弃 {t.branch}？将删除工作树和本地分支，未合并提交会丢失。</span>
                      <button
                        type='button'
                        disabled={discardingId === t.task_id}
                        onClick={() => void discardBranch(t)}
                        className='inline-flex items-center gap-1 rounded-lg bg-red-600 px-2.5 py-1 text-[11.5px] font-medium text-white disabled:opacity-50'
                      >
                        {discardingId === t.task_id ? <Loader2 className='h-3 w-3 animate-spin' /> : <Trash2 className='h-3 w-3' />}
                        {discardingId === t.task_id ? '清理中…' : '确认放弃'}
                      </button>
                      <button type='button' onClick={() => setDiscardConfirm(null)} disabled={discardingId === t.task_id} className='rounded-lg border border-border/70 px-2 py-1 text-[11.5px] text-muted-foreground hover:bg-muted'>取消</button>
                    </>
                  ) : (
                    <button
                      type='button'
                      onClick={() => { setDiscardConfirm(t.task_id); setMergeConfirm(null) }}
                      className='inline-flex items-center gap-1 rounded-lg border border-border/80 px-2.5 py-1 text-[11.5px] text-muted-foreground hover:bg-muted hover:text-foreground'
                    >
                      <Trash2 className='h-3 w-3' /> 放弃分支工作树
                    </button>
                  )}
                </div>
              )}
              {!t.is_default_branch && t.status === 'done' && !t.worktree_exists && t.merge_status !== 'merged' && t.merge_status !== 'discarded' && (
                <div className='mt-1.5 text-[11px] text-amber-700'>分支工作树已不存在（可能已被清理），无法合并。</div>
              )}
            </div>
          )
        })}
      </div>
    </div>
  )
}