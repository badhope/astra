import { Crown, Download, Loader2, Plus, RefreshCw, Shield, Trash2, UserPlus, Users } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'

import { agentJson } from './agent'
import type { AgentProjectsState, AgentTeam } from './projects'

type TeamMember = {
  id: number
  team_id: number
  user_id: number
  role: string
  username?: string
  display_name?: string
  email?: string
  status?: number
  created_at: number
}

type TeamUsage = {
  team_id: number
  team_name: string
  role: string
  monthly_quota: number
  monthly_used: number
  monthly_tasks: number
  monthly_remaining: number | null
  total_used: number
  total_tasks: number
  by_member: { user_id: number; username: string; display_name: string; task_count: number; cost: number }[]
  by_project: { project_id: number; project_name: string; task_count: number; cost: number }[]
}

type TeamAudit = {
  id: number
  user_id: number
  username: string
  action: string
  resource_type: string
  resource_id: number
  detail: string
  ip: string
  created_at: number
}

const ROLE_LABEL: Record<string, string> = {
  owner: '所有者', admin: '管理员', member: '成员', viewer: '只读',
}

const ROLE_CLASS: Record<string, string> = {
  owner: 'bg-amber-500/10 text-amber-700',
  admin: 'bg-sky-500/10 text-sky-700',
  member: 'bg-emerald-500/10 text-emerald-700',
  viewer: 'bg-muted text-muted-foreground',
}

const ACTION_LABEL: Record<string, string> = {
  'team.create': '创建团队',
  'team.update': '更新团队设置',
  'team.delete': '解散团队',
  'member.add': '添加成员',
  'member.remove': '移除成员',
  'member.role_update': '调整成员角色',
  'member.transfer_owner': '转让所有权',
  'project.create': '创建项目',
  'project.update': '更新项目',
  'project.delete': '删除项目',
  'project.memory_update': '更新项目记忆',
  'task.create': '创建任务',
  'task.stop': '停止任务',
  'task.approval': '审批任务',
  'task.answer': '回答问题',
  'task.steer': '追加要求',
  'task.followup': '继续追问',
  'task.resume': '续跑任务',
  'task.checkpoint_restore': '回退检查点',
  'git_hook.create': '创建仓库自动化',
  'git_hook.update': '更新仓库自动化',
  'git_hook.rotate': '刷新仓库密钥',
  'git_hook.delete': '删除仓库自动化',
  'review.create': '启动 PR 审查',
  'review.complete': '完成 PR 审查',
  'review.failed': 'PR 审查失败',
  'ci_token.create': '创建 CI 令牌',
  'ci_token.update': '更新 CI 令牌',
  'ci_token.rotate': '轮换 CI 令牌',
  'ci_token.delete': '删除 CI 令牌',
  'schedule.create': '创建定时任务',
  'schedule.update': '更新定时任务',
  'schedule.run': '运行定时任务',
  'schedule.delete': '删除定时任务',
}

function fmtTime(sec: number) {
  if (!sec) return '-'
  try {
    return new Date(sec * 1000).toLocaleString('zh-CN', { hour12: false, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
  } catch {
    return '-'
  }
}

function rank(role: string) {
  return { owner: 4, admin: 3, member: 2, viewer: 1 }[role] || 0
}

export function AgentTeamPanel({ state }: { state: AgentProjectsState }) {
  const { teams, refreshTeams, refresh, items, showToast } = state
  const [selectedId, setSelectedId] = useState(0)
  const [members, setMembers] = useState<TeamMember[]>([])
  const [usage, setUsage] = useState<TeamUsage | null>(null)
  const [audits, setAudits] = useState<TeamAudit[]>([])
  const [detailLoading, setDetailLoading] = useState(false)
  const [busy, setBusy] = useState(false)

  const [creating, setCreating] = useState(false)
  const [newName, setNewName] = useState('')
  const [newDesc, setNewDesc] = useState('')

  const [addOpen, setAddOpen] = useState(false)
  const [addAccount, setAddAccount] = useState('')
  const [addRole, setAddRole] = useState('member')

  const [nameDraft, setNameDraft] = useState('')
  const [descDraft, setDescDraft] = useState('')
  const [quotaDraft, setQuotaDraft] = useState('0')
  const [quotaSaving, setQuotaSaving] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [transferId, setTransferId] = useState(0)

  const auditRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    if (selectedId && teams.some((t) => t.id === selectedId)) return
    setSelectedId(teams.length ? teams[0].id : 0)
  }, [teams, selectedId])

  const selected = teams.find((t) => t.id === selectedId) || null
  const myRole = selected?.role || ''

  const applyTeam = useCallback((t: AgentTeam) => {
    setNameDraft(t.name)
    setDescDraft(t.description || '')
    setQuotaDraft(String(t.monthly_quota ?? 0))
  }, [])

  useEffect(() => {
    if (selected) applyTeam(selected)
  }, [selected?.id, selected?.name, selected?.description, selected?.monthly_quota, applyTeam]) // eslint-disable-line react-hooks/exhaustive-deps

  const loadDetail = useCallback(async () => {
    if (!selectedId) {
      setMembers([])
      setUsage(null)
      setAudits([])
      return
    }
    setDetailLoading(true)
    try {
      const [m, u, a] = await Promise.all([
        agentJson<TeamMember[]>(`/api/astra/agent/teams/${selectedId}/members`),
        agentJson<TeamUsage>(`/api/astra/agent/teams/${selectedId}/usage`),
        agentJson<TeamAudit[]>(`/api/astra/agent/teams/${selectedId}/audit?limit=40`),
      ])
      if (m.ok && Array.isArray(m.data)) setMembers(m.data)
      if (u.ok && u.data) setUsage(u.data)
      if (a.ok && Array.isArray(a.data)) setAudits(a.data)
    } finally {
      setDetailLoading(false)
    }
  }, [selectedId])

  useEffect(() => {
    void loadDetail()
  }, [loadDetail, teams])

  const reloadAll = async () => {
    await refreshTeams()
    await refresh()
    await loadDetail()
  }

  const createTeam = async () => {
    if (!newName.trim() || busy) return
    setBusy(true)
    try {
      const r = await agentJson<AgentTeam>('/api/astra/agent/teams', {
        method: 'POST',
        body: JSON.stringify({ name: newName.trim(), description: newDesc.trim() }),
      })
      if (!r.ok || !r.data) {
        showToast(r.message || '创建团队失败')
        return
      }
      showToast(`团队「${r.data.name}」已创建，你是所有者`)
      setNewName('')
      setNewDesc('')
      setCreating(false)
      await refreshTeams()
      setSelectedId(r.data.id)
    } finally {
      setBusy(false)
    }
  }

  const saveSettings = async () => {
    if (!selected || quotaSaving) return
    const quota = Number(quotaDraft)
    if (!Number.isFinite(quota) || quota < 0) {
      showToast('月额度格式不正确，0 表示不限')
      return
    }
    setQuotaSaving(true)
    try {
      const r = await agentJson<AgentTeam>(`/api/astra/agent/teams/${selected.id}`, {
        method: 'PUT',
        body: JSON.stringify({ name: nameDraft.trim(), description: descDraft.trim(), monthly_quota: quota }),
      })
      if (!r.ok || !r.data) {
        showToast(r.message || '保存团队设置失败')
        return
      }
      showToast('团队设置已保存')
      await reloadAll()
    } finally {
      setQuotaSaving(false)
    }
  }

  const addMember = async () => {
    if (!selected || !addAccount.trim() || busy) return
    setBusy(true)
    try {
      const r = await agentJson<TeamMember>(`/api/astra/agent/teams/${selected.id}/members`, {
        method: 'POST',
        body: JSON.stringify({ account: addAccount.trim(), role: addRole }),
      })
      if (!r.ok) {
        showToast(r.message || '添加成员失败')
        return
      }
      showToast(`已添加成员 ${r.data?.username || addAccount.trim()}`)
      setAddAccount('')
      setAddOpen(false)
      await reloadAll()
    } finally {
      setBusy(false)
    }
  }

  const changeRole = async (m: TeamMember, role: string) => {
    if (!selected || busy || m.role === role) return
    setBusy(true)
    try {
      const r = await agentJson<TeamMember>(`/api/astra/agent/teams/${selected.id}/members/${m.id}`, {
        method: 'PUT',
        body: JSON.stringify({ role }),
      })
      if (!r.ok) {
        showToast(r.message || '调整角色失败')
        return
      }
      showToast(`已将 ${m.username || m.user_id} 调整为${ROLE_LABEL[role] || role}`)
      await reloadAll()
    } finally {
      setBusy(false)
    }
  }

  const removeMember = async (m: TeamMember) => {
    if (!selected || busy) return
    setBusy(true)
    try {
      const r = await agentJson<{ removed?: boolean }>(`/api/astra/agent/teams/${selected.id}/members/${m.id}`, { method: 'DELETE' })
      if (!r.ok) {
        showToast(r.message || '移除成员失败')
        return
      }
      showToast(`已移除成员 ${m.username || m.user_id}`)
      await reloadAll()
    } finally {
      setBusy(false)
    }
  }

  const transferOwner = async () => {
    if (!selected || !transferId || busy) return
    setBusy(true)
    try {
      const r = await agentJson<AgentTeam>(`/api/astra/agent/teams/${selected.id}/transfer-owner`, {
        method: 'POST',
        body: JSON.stringify({ user_id: transferId }),
      })
      if (!r.ok) {
        showToast(r.message || '转让所有权失败')
        return
      }
      showToast('团队所有权已转让，你已变为管理员')
      setTransferId(0)
      await reloadAll()
    } finally {
      setBusy(false)
    }
  }

  const deleteTeam = async () => {
    if (!selected || busy) return
    setBusy(true)
    try {
      const r = await agentJson<{ deleted?: boolean }>(`/api/astra/agent/teams/${selected.id}`, { method: 'DELETE' })
      if (!r.ok) {
        showToast(r.message || '解散团队失败')
        return
      }
      showToast('团队已解散，团队项目、令牌与定时任务已清理')
      setConfirmDelete(false)
      setSelectedId(0)
      await reloadAll()
    } finally {
      setBusy(false)
    }
  }

  const teamProjects = items.filter((p) => p.team_id === selectedId)

  if (!teams.length) {
    return (
      <div>
        <div className='mb-3 rounded-xl border border-border/70 bg-muted/25 px-3 py-2.5 text-[11.5px] leading-relaxed text-muted-foreground'>
          团队空间可以把项目、CI 令牌和定时任务共享给成员，支持角色权限（所有者 / 管理员 / 成员 / 只读）、团队月额度和操作审计。个人项目仍然完全独立。
        </div>
        {!creating ? (
          <button type='button' onClick={() => setCreating(true)} className='flex w-full items-center justify-center gap-1.5 rounded-xl border border-dashed border-border px-3 py-2.5 text-[12.5px] font-medium hover:bg-muted/50'>
            <Plus className='h-4 w-4' /> 创建第一个团队
          </button>
        ) : (
          <div className='rounded-xl border border-border/80 bg-muted/25 p-3'>
            <div className='mb-2 text-[12.5px] font-semibold'>创建团队空间</div>
            <input value={newName} onChange={(e) => setNewName(e.target.value)} placeholder='团队名称，例如：产品研发组' maxLength={60} className='mb-2 w-full rounded-lg border border-border bg-background px-2.5 py-2 text-[12.5px] outline-none focus:border-foreground' />
            <input value={newDesc} onChange={(e) => setNewDesc(e.target.value)} placeholder='团队说明（可选）' maxLength={1000} className='mb-2 w-full rounded-lg border border-border bg-background px-2.5 py-2 text-[12.5px] outline-none focus:border-foreground' />
            <div className='flex justify-end gap-2'>
              <button type='button' disabled={busy} onClick={() => setCreating(false)} className='rounded-lg border border-border px-3 py-1.5 text-[12px]'>取消</button>
              <button type='button' disabled={!newName.trim() || busy} onClick={() => void createTeam()} className='inline-flex items-center gap-1.5 rounded-lg bg-foreground px-3.5 py-1.5 text-[12px] font-medium text-background disabled:opacity-40'>
                {busy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <Plus className='h-3.5 w-3.5' />} 创建团队
              </button>
            </div>
          </div>
        )}
      </div>
    )
  }

  return (
    <div className='grid gap-3 sm:grid-cols-[180px_1fr]'>
      <div className='flex flex-col gap-2'>
        <div className='flex items-center justify-between px-1'>
          <span className='text-[11px] font-medium text-muted-foreground'>我的团队（{teams.length}）</span>
          <button type='button' aria-label='刷新团队' onClick={() => void reloadAll()} className='rounded-md p-1 text-muted-foreground hover:bg-muted hover:text-foreground'>
            <RefreshCw className={`h-3.5 w-3.5 ${detailLoading ? 'animate-spin' : ''}`} />
          </button>
        </div>
        <div className='flex flex-col gap-1.5'>
          {teams.map((t) => (
            <button
              key={t.id}
              type='button'
              onClick={() => { setSelectedId(t.id); setConfirmDelete(false); setTransferId(0); setAddOpen(false) }}
              className={`rounded-xl border px-2.5 py-2 text-left transition-colors ${selectedId === t.id ? 'border-foreground bg-muted/60' : 'border-border/70 hover:bg-muted/40'}`}
            >
              <div className='flex items-center gap-1.5'>
                <Users className='h-3.5 w-3.5 shrink-0' />
                <b className='min-w-0 flex-1 truncate text-[12px]'>{t.name}</b>
              </div>
              <div className='mt-1 flex items-center justify-between gap-1 text-[10.5px] text-muted-foreground'>
                <span className={`rounded px-1.5 py-0.5 ${ROLE_CLASS[t.role] || 'bg-muted'}`}>{ROLE_LABEL[t.role] || t.role}</span>
                <span>{t.member_count} 人 · {t.project_count} 项目</span>
              </div>
            </button>
          ))}
        </div>
        {!creating ? (
          <button type='button' onClick={() => setCreating(true)} className='flex items-center justify-center gap-1 rounded-xl border border-dashed border-border px-2 py-2 text-[11.5px] font-medium hover:bg-muted/50'>
            <Plus className='h-3.5 w-3.5' /> 新建团队
          </button>
        ) : (
          <div className='rounded-xl border border-border/80 bg-muted/25 p-2'>
            <input value={newName} onChange={(e) => setNewName(e.target.value)} placeholder='团队名称' maxLength={60} className='mb-1.5 w-full rounded-lg border border-border bg-background px-2 py-1.5 text-[11.5px] outline-none focus:border-foreground' />
            <input value={newDesc} onChange={(e) => setNewDesc(e.target.value)} placeholder='说明（可选）' maxLength={1000} className='mb-1.5 w-full rounded-lg border border-border bg-background px-2 py-1.5 text-[11.5px] outline-none focus:border-foreground' />
            <div className='flex justify-end gap-1.5'>
              <button type='button' disabled={busy} onClick={() => setCreating(false)} className='rounded-lg border border-border px-2 py-1 text-[11px]'>取消</button>
              <button type='button' disabled={!newName.trim() || busy} onClick={() => void createTeam()} className='rounded-lg bg-foreground px-2.5 py-1 text-[11px] font-medium text-background disabled:opacity-40'>创建</button>
            </div>
          </div>
        )}
      </div>

      {selected && (
        <div className='min-w-0'>
          <div className='mb-2 flex flex-wrap items-start justify-between gap-2 rounded-xl border border-border/70 bg-muted/25 px-3 py-2.5'>
            <div className='min-w-0'>
              <div className='flex flex-wrap items-center gap-1.5'>
                <b className='text-[13px]'>{selected.name}</b>
                <span className={`rounded px-1.5 py-0.5 text-[10px] ${ROLE_CLASS[selected.role]}`}>{ROLE_LABEL[selected.role] || selected.role}</span>
                {selected.role === 'owner' && <Crown className='h-3.5 w-3.5 text-amber-600' />}
              </div>
              <div className='mt-1 text-[11px] text-muted-foreground'>
                所有者：{selected.owner_name || `用户 #${selected.owner_id}`} · 成员 {selected.member_count} · 项目 {selected.project_count}
                {selected.description ? ` · ${selected.description}` : ''}
              </div>
            </div>
            <div className='text-right text-[11px]'>
              <div className='text-muted-foreground'>本月用量</div>
              <div className='font-semibold'>¥{usage ? usage.monthly_used.toFixed(2) : selected.monthly_used.toFixed(2)} / {selected.monthly_quota > 0 ? `¥${selected.monthly_quota.toFixed(2)}` : '不限'}</div>
              <div className='text-[10.5px] text-muted-foreground'>{usage ? usage.monthly_tasks : selected.monthly_tasks} 个任务 · 累计 ¥{usage ? usage.total_used.toFixed(2) : '0.00'}</div>
              {rank(myRole) >= 3 && (
                <a href={`/api/astra/agent/teams/${selected.id}/cost/export?days=30`} className='mt-1 inline-flex items-center gap-1 text-[10.5px] text-muted-foreground hover:text-foreground'><Download className='h-3 w-3' />导出成本明细</a>
              )}
            </div>
          </div>

          {rank(myRole) >= 3 && (
            <details className='mb-2 rounded-xl border border-border/70 px-3 py-2' open={quotaSaving}>
              <summary className='cursor-pointer text-[12px] font-medium'>团队设置与月额度</summary>
              <div className='mt-2 grid gap-2 sm:grid-cols-2'>
                <div>
                  <label className='mb-1 block text-[10.5px] text-muted-foreground'>团队名称</label>
                  <input value={nameDraft} onChange={(e) => setNameDraft(e.target.value)} maxLength={60} className='w-full rounded-lg border border-border bg-background px-2 py-1.5 text-[12px] outline-none focus:border-foreground' />
                </div>
                <div>
                  <label className='mb-1 block text-[10.5px] text-muted-foreground'>月额度（元，0 = 不限；低于 ¥0.01 无效）</label>
                  <input value={quotaDraft} onChange={(e) => setQuotaDraft(e.target.value)} inputMode='decimal' placeholder='0' className='w-full rounded-lg border border-border bg-background px-2 py-1.5 text-[12px] outline-none focus:border-foreground' />
                </div>
                <div className='sm:col-span-2'>
                  <label className='mb-1 block text-[10.5px] text-muted-foreground'>团队说明</label>
                  <input value={descDraft} onChange={(e) => setDescDraft(e.target.value)} maxLength={1000} className='w-full rounded-lg border border-border bg-background px-2 py-1.5 text-[12px] outline-none focus:border-foreground' />
                </div>
              </div>
              <div className='mt-2 flex flex-wrap items-center justify-between gap-2'>
                <span className='text-[10.5px] text-muted-foreground'>月额度按团队项目本月创建的任务实际消耗汇总，达到上限后成员将无法在团队项目创建新任务。</span>
                <button type='button' disabled={quotaSaving} onClick={() => void saveSettings()} className='rounded-lg bg-foreground px-3 py-1.5 text-[11.5px] font-medium text-background disabled:opacity-40'>
                  {quotaSaving ? '保存中…' : '保存设置'}
                </button>
              </div>
            </details>
          )}

          <div className='mb-2 rounded-xl border border-border/70'>
            <div className='flex items-center justify-between gap-2 border-b border-border/60 px-3 py-2'>
              <div className='flex items-center gap-1.5 text-[12px] font-medium'><Shield className='h-3.5 w-3.5' /> 成员（{members.length}）</div>
              {rank(myRole) >= 3 && (
                <button type='button' onClick={() => setAddOpen((v) => !v)} className='inline-flex items-center gap-1 rounded-lg border border-border px-2 py-1 text-[11px] hover:bg-muted'>
                  <UserPlus className='h-3 w-3' /> 添加成员
                </button>
              )}
            </div>
            {addOpen && rank(myRole) >= 3 && (
              <div className='flex flex-wrap items-end gap-2 border-b border-border/60 bg-muted/20 px-3 py-2'>
                <div className='min-w-[160px] flex-1'>
                  <label className='mb-1 block text-[10.5px] text-muted-foreground'>用户名或邮箱</label>
                  <input value={addAccount} onChange={(e) => setAddAccount(e.target.value)} placeholder='例如：alice 或 alice@example.com' className='w-full rounded-lg border border-border bg-background px-2 py-1.5 text-[11.5px] outline-none focus:border-foreground' />
                </div>
                <div>
                  <label className='mb-1 block text-[10.5px] text-muted-foreground'>角色</label>
                  <select value={addRole} onChange={(e) => setAddRole(e.target.value)} className='rounded-lg border border-border bg-background px-2 py-1.5 text-[11.5px] outline-none focus:border-foreground'>
                    <option value='member'>成员（可建任务/资源）</option>
                    <option value='viewer'>只读（只能查看）</option>
                    {myRole === 'owner' && <option value='admin'>管理员（可管理团队）</option>}
                  </select>
                </div>
                <button type='button' disabled={!addAccount.trim() || busy} onClick={() => void addMember()} className='inline-flex items-center gap-1 rounded-lg bg-foreground px-3 py-1.5 text-[11.5px] font-medium text-background disabled:opacity-40'>
                  {busy ? <Loader2 className='h-3 w-3 animate-spin' /> : <Plus className='h-3 w-3' />} 添加
                </button>
              </div>
            )}
            <div className='max-h-[200px] overflow-y-auto'>
              {members.map((m) => {
                const editable = rank(myRole) >= 3 && m.role !== 'owner' && (myRole === 'owner' || m.role !== 'admin')
                return (
                  <div key={m.id} className='flex flex-wrap items-center justify-between gap-2 border-b border-border/50 px-3 py-2 last:border-b-0'>
                    <div className='min-w-0'>
                      <div className='flex items-center gap-1.5 text-[12px]'>
                        <span className={`rounded px-1.5 py-0.5 text-[10px] ${ROLE_CLASS[m.role] || 'bg-muted'}`}>{ROLE_LABEL[m.role] || m.role}</span>
                        <b className='truncate'>{m.display_name || m.username || `用户 #${m.user_id}`}</b>
                        {m.username && <span className='text-[10.5px] text-muted-foreground'>@{m.username}</span>}
                        {m.user_id === selected.owner_id && <span className='text-[10px] text-amber-600'>所有者</span>}
                      </div>
                      {m.email && <div className='mt-0.5 text-[10.5px] text-muted-foreground'>{m.email} · 加入于 {fmtTime(m.created_at)}</div>}
                    </div>
                    <div className='flex shrink-0 items-center gap-1.5'>
                      {editable && (
                        <select value={m.role} disabled={busy} onChange={(e) => void changeRole(m, e.target.value)} className='rounded-lg border border-border bg-background px-1.5 py-1 text-[10.5px] outline-none disabled:opacity-50'>
                          <option value='viewer'>只读</option>
                          <option value='member'>成员</option>
                          {myRole === 'owner' && <option value='admin'>管理员</option>}
                        </select>
                      )}
                      {m.role !== 'owner' && (rank(myRole) >= 3 || m.user_id === selected.owner_id) && editable && (
                        <button type='button' disabled={busy} onClick={() => void removeMember(m)} className='rounded-lg border border-border px-2 py-1 text-[10.5px] text-muted-foreground hover:bg-muted hover:text-red-600 disabled:opacity-50'>移除</button>
                      )}
                    </div>
                  </div>
                )
              })}
              {detailLoading && members.length === 0 && (
                <div className='flex items-center justify-center gap-2 py-4 text-[11.5px] text-muted-foreground'><Loader2 className='h-3.5 w-3.5 animate-spin' /> 正在读取成员…</div>
              )}
            </div>
          </div>

          <div className='mb-2 grid gap-2 sm:grid-cols-2'>
            <div className='rounded-xl border border-border/70 px-3 py-2'>
              <div className='mb-1.5 text-[12px] font-medium'>本月成员用量</div>
              {usage?.by_member?.length ? usage.by_member.map((b) => (
                <div key={b.user_id} className='flex items-center justify-between gap-2 border-b border-border/40 py-1 text-[11px] last:border-b-0'>
                  <span className='truncate text-muted-foreground'>{b.display_name || b.username || `用户 #${b.user_id}`}</span>
                  <span className='shrink-0'>{b.task_count} 任务 · ¥{b.cost.toFixed(2)}</span>
                </div>
              )) : <div className='py-1 text-[11px] text-muted-foreground'>本月还没有团队任务消耗</div>}
            </div>
            <div className='rounded-xl border border-border/70 px-3 py-2'>
              <div className='mb-1.5 text-[12px] font-medium'>本月项目用量</div>
              {usage?.by_project?.length ? usage.by_project.map((b) => (
                <div key={b.project_id} className='flex items-center justify-between gap-2 border-b border-border/40 py-1 text-[11px] last:border-b-0'>
                  <span className='truncate text-muted-foreground'>{b.project_name || `项目 #${b.project_id}`}</span>
                  <span className='shrink-0'>{b.task_count} 任务 · ¥{b.cost.toFixed(2)}</span>
                </div>
              )) : <div className='py-1 text-[11px] text-muted-foreground'>本月还没有团队项目消耗</div>}
            </div>
          </div>

          <div className='mb-2 rounded-xl border border-border/70 px-3 py-2'>
            <div className='mb-1.5 flex items-center justify-between'>
              <span className='text-[12px] font-medium'>共享项目（{teamProjects.length}）</span>
              <span className='text-[10.5px] text-muted-foreground'>在「项目工作区」新建项目时归属选择该团队即可共享</span>
            </div>
            {teamProjects.length ? teamProjects.map((p) => (
              <div key={p.id} className='flex items-center justify-between gap-2 border-b border-border/40 py-1 text-[11px] last:border-b-0'>
                <span className='truncate'>{p.name}</span>
                <span className='shrink-0 text-muted-foreground'>{p.task_count} 个任务 · {ROLE_LABEL[p.access_role || ''] || p.access_role || ''}</span>
              </div>
            )) : <div className='py-1 text-[11px] text-muted-foreground'>还没有团队项目</div>}
          </div>

          <div className='mb-2 rounded-xl border border-border/70'>
            <div className='flex items-center justify-between border-b border-border/60 px-3 py-2'>
              <span className='text-[12px] font-medium'>协作审计（最近 {audits.length} 条）</span>
              {rank(myRole) >= 3 && <a href={`/api/astra/agent/teams/${selected.id}/audit/export`} className='inline-flex items-center gap-1 text-[10.5px] text-muted-foreground hover:text-foreground'><Download className='h-3 w-3' />导出 CSV</a>}
            </div>
            <div ref={auditRef} className='max-h-[190px] overflow-y-auto'>
              {audits.length ? audits.map((a) => (
                <div key={a.id} className='border-b border-border/40 px-3 py-1.5 text-[11px] last:border-b-0'>
                  <div className='flex flex-wrap items-center justify-between gap-1'>
                    <span className='font-medium'>{ACTION_LABEL[a.action] || a.action} <span className='font-normal text-muted-foreground'>· {a.username || `用户 #${a.user_id}`}</span></span>
                    <span className='text-[10px] text-muted-foreground'>{fmtTime(a.created_at)}</span>
                  </div>
                  {a.detail && <div className='mt-0.5 truncate text-[10.5px] text-muted-foreground'>{a.detail}</div>}
                </div>
              )) : <div className='px-3 py-3 text-[11px] text-muted-foreground'>暂无团队操作记录</div>}
            </div>
          </div>

          {selected.role === 'owner' && (
            <div className='rounded-xl border border-red-500/20 bg-red-500/[0.03] px-3 py-2.5'>
              <div className='mb-1.5 text-[12px] font-medium text-red-700'>危险操作（仅所有者）</div>
              <div className='flex flex-wrap items-end gap-2'>
                <div>
                  <label className='mb-1 block text-[10.5px] text-muted-foreground'>转让所有权给成员</label>
                  <select value={transferId} onChange={(e) => setTransferId(Number(e.target.value))} className='rounded-lg border border-border bg-background px-2 py-1.5 text-[11.5px] outline-none'>
                    <option value={0}>选择成员…</option>
                    {members.filter((m) => m.role !== 'owner').map((m) => (
                      <option key={m.id} value={m.user_id}>{m.display_name || m.username || `用户 #${m.user_id}`}（{ROLE_LABEL[m.role] || m.role}）</option>
                    ))}
                  </select>
                </div>
                <button type='button' disabled={!transferId || busy} onClick={() => void transferOwner()} className='rounded-lg border border-border px-2.5 py-1.5 text-[11px] hover:bg-muted disabled:opacity-40'>转让所有权</button>
                <div className='flex-1' />
                {!confirmDelete ? (
                  <button type='button' onClick={() => setConfirmDelete(true)} className='inline-flex items-center gap-1 rounded-lg border border-red-300 px-2.5 py-1.5 text-[11px] text-red-600 hover:bg-red-500/10'>
                    <Trash2 className='h-3 w-3' /> 解散团队
                  </button>
                ) : (
                  <div className='flex items-center gap-1.5'>
                    <button type='button' disabled={busy} onClick={() => void deleteTeam()} className='rounded-lg bg-red-600 px-2.5 py-1.5 text-[11px] text-white disabled:opacity-40'>确认解散</button>
                    <button type='button' onClick={() => setConfirmDelete(false)} className='rounded-lg border border-border px-2.5 py-1.5 text-[11px]'>取消</button>
                  </div>
                )}
              </div>
            </div>
          )}
          {selected.role !== 'owner' && (
            <div className='text-[10.5px] text-muted-foreground'>解散团队、转让所有权仅团队所有者可操作；如需退出团队，请联系团队管理员移除自己。</div>
          )}
        </div>
      )}
    </div>
  )
}