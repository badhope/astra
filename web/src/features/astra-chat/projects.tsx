import { Bot, Boxes, Check, FileText, Folder, GitBranch, Loader2, Pencil, Plus, Terminal, Trash2, Users, X } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'

import { agentJson } from './agent'
import { AgentAutomationPanel } from './automation'
import { AgentBranchesPanel } from './branches'
import { AgentInboundPanel } from './inbound'
import { AgentMarketplacePanel } from './marketplace'
import { AgentSpecsPanel } from './specs'
import { AgentTeamPanel } from './teams'

export interface AgentProject {
  id: number
  user_id?: number
  team_id?: number
  team_name?: string
  access_role?: string
  name: string
  description: string
  memory: string
  repo_url: string
  branch: string
  task_count: number
  last_task_at: number
  created_at: number
  updated_at: number
  workspace_alive: boolean
}

export interface AgentTeam {
  id: number
  name: string
  description: string
  owner_id: number
  owner_name?: string
  role: string
  monthly_quota: number
  monthly_used: number
  monthly_tasks: number
  monthly_remaining: number | null
  member_count: number
  project_count: number
  created_at: number
  updated_at: number
}

function roleRank(role?: string) {
  const map: Record<string, number> = { owner: 4, admin: 3, member: 2, viewer: 1 }
  return map[role || ''] || 0
}

const STORAGE_KEY = 'astra-v-agent-project-id'

function readStoredProjectId(): number {
  try {
    const n = Number(window.localStorage.getItem(STORAGE_KEY) || '0')
    return Number.isFinite(n) && n > 0 ? n : 0
  } catch {
    return 0
  }
}

export function useAgentProjects(isLoggedIn: boolean, showToast: (msg: string) => void) {
  const [items, setItems] = useState<AgentProject[]>([])
  const [teams, setTeams] = useState<AgentTeam[]>([])
  const [open, setOpen] = useState(false)
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  const [activeId, setActiveId] = useState<number>(() => readStoredProjectId())

  const refresh = useCallback(async () => {
    if (!isLoggedIn) {
      setItems([])
      return
    }
    setLoading(true)
    try {
      const r = await agentJson<AgentProject[]>('/api/astra/agent/projects')
      if (r.ok && Array.isArray(r.data)) {
        setItems(r.data)
        setActiveId((prev) => {
          if (prev && !r.data!.some((p) => p.id === prev)) {
            try {
              window.localStorage.removeItem(STORAGE_KEY)
            } catch {
              // ignore
            }
            return 0
          }
          return prev
        })
      }
    } finally {
      setLoading(false)
    }
  }, [isLoggedIn])

  const refreshTeams = useCallback(async () => {
    if (!isLoggedIn) {
      setTeams([])
      return
    }
    try {
      const r = await agentJson<AgentTeam[]>('/api/astra/agent/teams')
      if (r.ok && Array.isArray(r.data)) setTeams(r.data)
    } catch {
      // ignore
    }
  }, [isLoggedIn])

  useEffect(() => {
    void refresh()
    void refreshTeams()
  }, [refresh, refreshTeams])

  const choose = useCallback(
    (id: number) => {
      setActiveId(id)
      try {
        if (id > 0) window.localStorage.setItem(STORAGE_KEY, String(id))
        else window.localStorage.removeItem(STORAGE_KEY)
      } catch {
        // ignore
      }
      const p = items.find((x) => x.id === id)
      if (id > 0 && p) showToast(`已选择项目工作区：${p.name}，后续任务会复用其中的文件和 Git 历史`)
      else if (id === 0) showToast('已切回临时任务工作区（每个任务独立，不保留到下一次）')
    },
    [items, showToast]
  )

  const create = useCallback(
    async (payload: { name: string; repo_url?: string; branch?: string; description?: string; team_id?: number }): Promise<boolean> => {
      if (busy) return false
      setBusy(true)
      try {
        const r = await agentJson<AgentProject>('/api/astra/agent/projects', {
          method: 'POST',
          body: JSON.stringify({
            name: payload.name,
            repo_url: payload.repo_url || '',
            branch: payload.branch || '',
            description: payload.description || '',
            team_id: payload.team_id || 0,
          }),
        })
        if (!r.ok || !r.data) {
          showToast(r.message || '创建项目失败')
          return false
        }
        const p = r.data
        setItems((prev) => [p, ...prev.filter((x) => x.id !== p.id)])
        setActiveId(p.id)
        try {
          window.localStorage.setItem(STORAGE_KEY, String(p.id))
        } catch {
          // ignore
        }
        showToast(p.team_id ? `团队项目已创建并选中：${p.name}` : `项目已创建并选中：${p.name}`)
        void refreshTeams()
        setOpen(false)
        return true
      } finally {
        setBusy(false)
      }
    },
    [busy, showToast]
  )

  const remove = useCallback(
    async (id: number): Promise<boolean> => {
      if (busy) return false
      setBusy(true)
      try {
        const r = await agentJson<{ deleted?: boolean }>(`/api/astra/agent/projects/${id}`, { method: 'DELETE' })
        if (!r.ok) {
          showToast(r.message || '删除项目失败')
          return false
        }
        setItems((prev) => prev.filter((x) => x.id !== id))
        setActiveId((prev) => {
          if (prev === id) {
            try {
              window.localStorage.removeItem(STORAGE_KEY)
            } catch {
              // ignore
            }
            return 0
          }
          return prev
        })
        showToast('项目已删除，工作区文件已清理')
        void refreshTeams()
        return true
      } finally {
        setBusy(false)
      }
    },
    [busy, showToast]
  )

  const saveMemory = useCallback(
    async (id: number, memory: string): Promise<boolean> => {
      if (busy) return false
      setBusy(true)
      try {
        const r = await agentJson<AgentProject>(`/api/astra/agent/projects/${id}/memory`, {
          method: 'PUT',
          body: JSON.stringify({ memory }),
        })
        if (!r.ok || !r.data) {
          showToast(r.message || '保存项目记忆失败')
          return false
        }
        setItems((prev) => prev.map((x) => (x.id === id ? r.data! : x)))
        showToast('项目记忆已保存，后续任务会自动带上这些约定')
        return true
      } finally {
        setBusy(false)
      }
    },
    [busy, showToast]
  )

  const active = items.find((p) => p.id === activeId) || null
  return { items, teams, open, setOpen, loading, busy, activeId, active, choose, create, remove, saveMemory, refresh, refreshTeams, showToast }
}

export type AgentProjectsState = ReturnType<typeof useAgentProjects>

export function AgentProjectModal({ state, onClose }: { state: AgentProjectsState; onClose: () => void }) {
  const { items, teams, activeId, busy, loading, choose, create, remove, saveMemory, showToast } = state
  const [tab, setTab] = useState<'projects' | 'specs' | 'automation' | 'inbound' | 'market' | 'branches' | 'teams'>('projects')
  const [creating, setCreating] = useState(false)
  const [name, setName] = useState('')
  const [repoUrl, setRepoUrl] = useState('')
  const [branch, setBranch] = useState('')
  const [description, setDescription] = useState('')
  const [teamId, setTeamId] = useState(0)
  const createTeams = teams.filter((t) => roleRank(t.role) >= 2)
  const [confirmDelete, setConfirmDelete] = useState<number | null>(null)
  const [editingMemoryId, setEditingMemoryId] = useState<number | null>(null)
  const [memoryDraft, setMemoryDraft] = useState('')

  const submit = async () => {
    if (!name.trim() || busy) return
    const ok = await create({ name: name.trim(), repo_url: repoUrl.trim(), branch: branch.trim(), description: description.trim(), team_id: teamId })
    if (ok) {
      setName('')
      setRepoUrl('')
      setBranch('')
      setDescription('')
      setTeamId(0)
      setCreating(false)
    }
  }

  return (
    <div className='fixed inset-0 z-[130] flex items-end justify-center bg-black/35 p-0 sm:items-center sm:p-4' role='dialog' aria-modal='true' aria-label='项目工作区'>
      <div className='flex max-h-[88vh] w-full max-w-2xl flex-col overflow-hidden rounded-t-2xl border border-border/80 bg-card shadow-2xl sm:rounded-2xl'>
        <div className='flex items-center gap-2 border-b border-border/70 px-4 py-3'>
          <span className='flex h-8 w-8 items-center justify-center rounded-xl bg-muted'>
            <Folder className='h-4 w-4' />
          </span>
          <div className='min-w-0 flex-1'>
            <div className='text-[14px] font-semibold'>项目工作区</div>
            <div className='truncate text-[11px] text-muted-foreground'>绑定一个持久化项目后，多次任务会复用同一份文件、Git 历史和项目记忆</div>
          </div>
          <button type='button' aria-label='关闭' onClick={onClose} className='rounded-lg p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground'>
            <X className='h-4 w-4' />
          </button>
        </div>

        <div className='flex shrink-0 items-center gap-1 overflow-x-auto border-b border-border/70 px-4 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden'>
          <button type='button' onClick={() => setTab('projects')} className={`inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2.5 text-[12px] font-medium transition-colors min-h-10 ${tab === 'projects' ? 'border-foreground text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'}`}>
            <Folder className='h-3.5 w-3.5' /> 项目工作区
          </button>
          <button type='button' onClick={() => setTab('specs')} className={`inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2.5 text-[12px] font-medium transition-colors min-h-10 ${tab === 'specs' ? 'border-foreground text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'}`}>
            <FileText className='h-3.5 w-3.5' /> Spec
          </button>
          <button type='button' onClick={() => setTab('automation')} className={`inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2.5 text-[12px] font-medium transition-colors min-h-10 ${tab === 'automation' ? 'border-foreground text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'}`}>
            <Terminal className='h-3.5 w-3.5' /> 自动化与 CLI
          </button>
          <button type='button' onClick={() => setTab('inbound')} className={`inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2.5 text-[12px] font-medium transition-colors min-h-10 ${tab === 'inbound' ? 'border-foreground text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'}`}>
            <Bot className='h-3.5 w-3.5' /> 入站
          </button>
          <button type='button' onClick={() => setTab('market')} className={`inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2.5 text-[12px] font-medium transition-colors min-h-10 ${tab === 'market' ? 'border-foreground text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'}`}>
            <Boxes className='h-3.5 w-3.5' /> 市场
          </button>
          <button type='button' onClick={() => setTab('branches')} className={`inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2.5 text-[12px] font-medium transition-colors min-h-10 ${tab === 'branches' ? 'border-foreground text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'}`}>
            <GitBranch className='h-3.5 w-3.5' /> 分支与合并
          </button>
          <button type='button' onClick={() => setTab('teams')} className={`inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2.5 text-[12px] font-medium transition-colors min-h-10 ${tab === 'teams' ? 'border-foreground text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'}`}>
            <Users className='h-3.5 w-3.5' /> 团队协作{teams.length > 0 ? ` (${teams.length})` : ''}
          </button>
        </div>

        <div className={`min-h-0 flex-1 overflow-y-auto px-4 py-3 ${tab === 'projects' ? '' : 'hidden'}`}>
          <button
            type='button'
            onClick={() => choose(0)}
            className={`mb-2 flex w-full items-center gap-2 rounded-xl border px-3 py-2.5 text-left transition-colors ${activeId === 0 ? 'border-foreground bg-muted/60' : 'border-border/70 hover:bg-muted/40'}`}
          >
            <span className='flex h-7 w-7 items-center justify-center rounded-lg bg-muted text-[11px] font-semibold'>临时</span>
            <span className='min-w-0 flex-1'>
              <b className='block text-[12.5px]'>不绑定项目（临时工作区）</b>
              <small className='block truncate text-[11px] text-muted-foreground'>每次任务独立创建，任务结束后按临时目录回收；适合一次性问答或文件处理</small>
            </span>
            {activeId === 0 && <Check className='h-4 w-4 shrink-0' />}
          </button>

          {loading && items.length === 0 && (
            <div className='flex items-center justify-center gap-2 py-6 text-[12px] text-muted-foreground'>
              <Loader2 className='h-4 w-4 animate-spin' /> 正在读取项目…
            </div>
          )}

          {items.map((p) => (
            <div
              key={p.id}
              className={`mb-2 rounded-xl border px-3 py-2.5 transition-colors ${activeId === p.id ? 'border-foreground bg-muted/60' : 'border-border/70 hover:bg-muted/40'}`}
            >
              <div className='flex items-start gap-2'>
                <button type='button' className='min-w-0 flex-1 text-left' onClick={() => { choose(p.id); onClose() }}>
                  <div className='flex items-center gap-1.5'>
                    <b className='truncate text-[12.5px]'>{p.name}</b>
                    {p.team_id ? <span className='shrink-0 rounded bg-sky-500/10 px-1.5 py-0.5 text-[10px] text-sky-700'>团队 · {p.team_name || `#${p.team_id}`}</span> : null}
                    {p.team_id && p.access_role && p.access_role !== 'owner' ? <span className='shrink-0 rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>{p.access_role === 'admin' ? '管理员' : p.access_role === 'member' ? '成员' : p.access_role === 'viewer' ? '只读' : p.access_role}</span> : null}
                    {p.repo_url && <span className='shrink-0 rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>Git</span>}
                    {!p.workspace_alive && <span className='shrink-0 rounded bg-red-500/10 px-1.5 py-0.5 text-[10px] text-red-600'>工作区丢失</span>}
                  </div>
                  <div className='mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10.5px] text-muted-foreground'>
                    <span>{p.task_count} 个任务</span>
                    {p.branch && <span className='inline-flex items-center gap-0.5'><GitBranch className='h-3 w-3' />{p.branch}</span>}
                    {p.repo_url && <span className='max-w-[240px] truncate'>{p.repo_url.replace(/^https:\/\//, '').replace(/\.git$/, '')}</span>}
                  </div>
                  {p.description && <div className='mt-1 line-clamp-2 text-[11px] text-muted-foreground'>{p.description}</div>}
                </button>
                {activeId === p.id && <Check className='mt-1 h-4 w-4 shrink-0' />}
                {(!p.team_id || p.access_role === 'owner' || p.access_role === 'admin') && (confirmDelete === p.id ? (
                  <div className='flex shrink-0 flex-col gap-1'>
                    <button type='button' disabled={busy} onClick={() => void remove(p.id).then((ok) => ok && setConfirmDelete(null))} className='rounded-lg bg-red-600 px-2 py-1 text-[10.5px] text-white disabled:opacity-50'>确认删除</button>
                    <button type='button' onClick={() => setConfirmDelete(null)} className='rounded-lg border border-border px-2 py-1 text-[10.5px]'>取消</button>
                  </div>
                ) : (
                  <button type='button' aria-label='删除项目' onClick={() => setConfirmDelete(p.id)} className='shrink-0 rounded-lg p-1.5 text-muted-foreground hover:bg-muted hover:text-red-600'>
                    <Trash2 className='h-3.5 w-3.5' />
                  </button>
                ))}
              </div>

              {editingMemoryId === p.id ? (
                <div className='mt-2 rounded-lg border border-border/70 bg-background p-2.5'>
                  <textarea
                    value={memoryDraft}
                    onChange={(e) => setMemoryDraft(e.target.value)}
                    rows={4}
                    maxLength={8000}
                    placeholder='写下这个项目的长期约定：技术栈、目录说明、命名规范、不要改的文件、常用命令等。保存后，每次使用这个项目时 Agent 都会自动读到。'
                    className='w-full resize-y rounded-lg border border-border bg-background px-2.5 py-2 text-[12px] leading-relaxed outline-none focus:border-foreground'
                  />
                  <div className='mt-1.5 flex items-center justify-between gap-2'>
                    <span className='text-[10.5px] text-muted-foreground'>{memoryDraft.length}/8000 · 最近 5 个已完成任务的摘要也会自动带上</span>
                    <div className='flex shrink-0 gap-1.5'>
                      <button type='button' onClick={() => setEditingMemoryId(null)} className='rounded-lg border border-border px-2.5 py-1 text-[11px]'>取消</button>
                      <button
                        type='button'
                        disabled={busy}
                        onClick={() => void saveMemory(p.id, memoryDraft).then((ok) => { if (ok) setEditingMemoryId(null) })}
                        className='rounded-lg bg-foreground px-2.5 py-1 text-[11px] font-medium text-background disabled:opacity-50'
                      >
                        {busy ? '保存中…' : '保存记忆'}
                      </button>
                    </div>
                  </div>
                </div>
              ) : p.memory?.trim() ? (
                <div className='mt-2 flex items-start gap-2 rounded-lg bg-background/70 px-2.5 py-1.5 text-[11px] text-muted-foreground'>
                  <span className='min-w-0 flex-1 whitespace-pre-wrap break-words line-clamp-2'>{p.memory.trim()}</span>
                  {p.access_role !== 'viewer' && (
                    <button
                      type='button'
                      onClick={() => { setEditingMemoryId(p.id); setMemoryDraft(p.memory) }}
                      className='inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-[10.5px] hover:bg-muted hover:text-foreground'
                    >
                      <Pencil className='h-3 w-3' /> 编辑
                    </button>
                  )}
                </div>
              ) : p.access_role !== 'viewer' ? (
                <button
                  type='button'
                  onClick={() => { setEditingMemoryId(p.id); setMemoryDraft('') }}
                  className='mt-1.5 inline-flex items-center gap-1 rounded-md px-1 py-0.5 text-[10.5px] text-muted-foreground hover:text-foreground'
                >
                  <Pencil className='h-3 w-3' /> 添加项目记忆
                </button>
              ) : null}
            </div>
          ))}

          {!creating ? (
            <button type='button' onClick={() => setCreating(true)} className='flex w-full items-center justify-center gap-1.5 rounded-xl border border-dashed border-border px-3 py-2.5 text-[12.5px] font-medium hover:bg-muted/50'>
              <Plus className='h-4 w-4' /> 新建项目
            </button>
          ) : (
            <div className='rounded-xl border border-border/80 bg-muted/25 p-3'>
              <div className='mb-2 text-[12.5px] font-semibold'>新建持久化项目</div>
              <label className='mb-1 block text-[11px] text-muted-foreground'>项目名称</label>
              <input value={name} onChange={(e) => setName(e.target.value)} placeholder='例如：我的博客 / 后端服务' maxLength={60} className='mb-2 w-full rounded-lg border border-border bg-background px-2.5 py-2 text-[12.5px] outline-none focus:border-foreground' />
              <label className='mb-1 block text-[11px] text-muted-foreground'>公开 Git 仓库地址（可选，留空会新建空 Git 仓库）</label>
              <input value={repoUrl} onChange={(e) => setRepoUrl(e.target.value)} placeholder='https://github.com/owner/repo' className='mb-2 w-full rounded-lg border border-border bg-background px-2.5 py-2 text-[12.5px] outline-none focus:border-foreground' />
              <div className='mb-2 grid grid-cols-2 gap-2'>
                <div>
                  <label className='mb-1 block text-[11px] text-muted-foreground'>分支（可选）</label>
                  <input value={branch} onChange={(e) => setBranch(e.target.value)} placeholder='默认分支' className='w-full rounded-lg border border-border bg-background px-2.5 py-2 text-[12.5px] outline-none focus:border-foreground' />
                </div>
                <div>
                  <label className='mb-1 block text-[11px] text-muted-foreground'>说明（可选）</label>
                  <input value={description} onChange={(e) => setDescription(e.target.value)} placeholder='这个项目是做什么的' className='w-full rounded-lg border border-border bg-background px-2.5 py-2 text-[12.5px] outline-none focus:border-foreground' />
                </div>
              </div>
              {createTeams.length > 0 && (
                <div className='mb-2'>
                  <label className='mb-1 block text-[11px] text-muted-foreground'>归属</label>
                  <select value={teamId} onChange={(e) => setTeamId(Number(e.target.value))} className='w-full rounded-lg border border-border bg-background px-2.5 py-2 text-[12.5px] outline-none focus:border-foreground'>
                    <option value={0}>个人项目（仅自己可见）</option>
                    {createTeams.map((t) => (
                      <option key={t.id} value={t.id}>团队：{t.name}（{t.role === 'owner' ? '所有者' : t.role === 'admin' ? '管理员' : '成员'}）</option>
                    ))}
                  </select>
                  {teamId > 0 && <div className='mt-1 text-[10.5px] text-muted-foreground'>团队项目对全部团队成员可见，成员可发起任务；仅所有者/管理员可删除项目，团队成员共同消耗团队月额度。</div>}
                </div>
              )}
              <div className='text-[10.5px] leading-relaxed text-muted-foreground'>支持 GitHub / Gitee / GitCode / GitLab / Codeberg / Bitbucket 的公开仓库，服务器会浅克隆到项目工作区；私有仓库暂不支持。</div>
              <div className='mt-3 flex justify-end gap-2'>
                <button type='button' disabled={busy} onClick={() => setCreating(false)} className='rounded-lg border border-border px-3 py-1.5 text-[12px] disabled:opacity-50'>取消</button>
                <button type='button' disabled={!name.trim() || busy} onClick={() => void submit()} className='inline-flex items-center gap-1.5 rounded-lg bg-foreground px-3.5 py-1.5 text-[12px] font-medium text-background disabled:opacity-40'>
                  {busy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <Plus className='h-3.5 w-3.5' />} {repoUrl.trim() ? '创建并克隆' : '创建项目'}
                </button>
              </div>
            </div>
          )}
        </div>
        {tab === 'specs' && (
          <div className='min-h-0 flex-1 overflow-y-auto px-4 py-3'>
            <AgentSpecsPanel projects={items} activeProjectId={activeId} showToast={showToast} />
          </div>
        )}
        {tab === 'automation' && (
          <div className='min-h-0 flex-1 overflow-y-auto px-4 py-3'>
            <AgentAutomationPanel projects={items} activeProjectId={activeId} showToast={showToast} />
          </div>
        )}
        {tab === 'inbound' && (
          <div className='min-h-0 flex-1 overflow-y-auto px-4 py-3'>
            <AgentInboundPanel projects={items} activeProjectId={activeId} showToast={showToast} />
          </div>
        )}
        {tab === 'market' && (
          <div className='min-h-0 flex-1 overflow-y-auto px-4 py-3'>
            <AgentMarketplacePanel showToast={showToast} projects={items} activeProjectId={activeId} />
          </div>
        )}
        {tab === 'branches' && (
          <div className='min-h-0 flex-1 overflow-y-auto px-4 py-3'>
            <AgentBranchesPanel projects={items} activeProjectId={activeId} showToast={showToast} />
          </div>
        )}
        {tab === 'teams' && (
          <div className='min-h-0 flex-1 overflow-y-auto px-4 py-3'>
            <AgentTeamPanel state={state} />
          </div>
        )}
      </div>
    </div>
  )
}
