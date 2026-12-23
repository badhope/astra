import { Check, Clock, Copy, KeyRound, Loader2, Play, Plus, RefreshCw, Rocket, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'

import { agentJson } from './agent'
import type { AgentProject } from './projects'

type CIToken = {
  id: number
  user_id?: number
  creator_name?: string
  team_id?: number
  team_name?: string
  can_manage?: boolean
  project_id: number
  project_name: string
  name: string
  token_prefix: string
  model: string
  group: string
  permission_mode: string
  max_cost: number
  enabled: boolean
  last_used_at: number
  created_at: number
  token?: string
}

type Schedule = {
  id: number
  user_id?: number
  creator_name?: string
  team_id?: number
  team_name?: string
  can_manage?: boolean
  project_id: number
  project_name: string
  name: string
  cron_expr: string
  prompt: string
  model: string
  group: string
  permission_mode: string
  max_cost: number
  enabled: boolean
  last_run_at: number
  next_run_at: number
  last_task_id: number
  last_status: string
  last_error: string
}

type ScheduleRun = {
  id: number
  schedule_id: number
  task_id: number
  trigger: string
  status: string
  message: string
  created_at: number
}

function fmtTime(sec: number) {
  if (!sec) return '-'
  try {
    return new Date(sec * 1000).toLocaleString('zh-CN', { hour12: false, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
  } catch {
    return '-'
  }
}

function runStatusText(status: string) {
  const map: Record<string, string> = {
    triggered: '已创建任务', skipped: '已跳过', failed: '失败', done: '已完成', stopped: '已停止', timeout: '等待超时',
  }
  return map[status] || status || '-'
}

function runStatusClass(status: string) {
  if (status === 'done') return 'bg-emerald-500/10 text-emerald-700'
  if (status === 'failed' || status === 'timeout') return 'bg-red-500/10 text-red-600'
  if (status === 'triggered') return 'bg-amber-500/10 text-amber-700'
  return 'bg-muted text-muted-foreground'
}

function SmallCopy({ text, label, onDone }: { text: string; label?: string; onDone: (msg: string) => void }) {
  const [ok, setOk] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
    } catch {
      const el = document.createElement('textarea')
      el.value = text
      document.body.appendChild(el)
      el.select()
      try { document.execCommand('copy') } catch { /* ignore */ }
      document.body.removeChild(el)
    }
    setOk(true)
    onDone('已复制到剪贴板')
    window.setTimeout(() => setOk(false), 1600)
  }
  return (
    <button type='button' onClick={() => void copy()} className='inline-flex shrink-0 items-center gap-1 rounded-lg border border-border px-2 py-1 text-[11px] hover:bg-muted'>
      {ok ? <Check className='h-3 w-3 text-emerald-600' /> : <Copy className='h-3 w-3' />}
      {label || (ok ? '已复制' : '复制')}
    </button>
  )
}

function CodeBlock({ text, onCopy }: { text: string; onCopy: (msg: string) => void }) {
  return (
    <div className='flex items-start gap-2 rounded-lg bg-muted/55 px-2.5 py-1.5'>
      <code className='min-w-0 flex-1 whitespace-pre-wrap break-all font-mono text-[11px] leading-relaxed'>{text}</code>
      <SmallCopy text={text} onDone={onCopy} />
    </div>
  )
}

const MODE_OPTIONS = [
  { id: 'build', label: 'build（完整执行）' },
  { id: 'edit', label: 'edit（仅改文件）' },
  { id: 'plan', label: 'plan（只读分析）' },
  { id: 'guarded', label: 'guarded（逐次审批）' },
  { id: 'yolo', label: 'yolo（自动批准）' },
]

const CRON_PRESETS = [
  { label: '每小时', expr: '0 * * * *' },
  { label: '每天 9 点', expr: '0 9 * * *' },
  { label: '工作日 9 点', expr: '0 9 * * 1-5' },
  { label: '每周一 9 点', expr: '0 9 * * 1' },
]

export function AgentP8AutomationSections({
  projects,
  activeProjectId,
  showToast,
}: {
  projects: AgentProject[]
  activeProjectId: number
  showToast: (msg: string) => void
}) {
  const origin = window.location.origin
  const mcpUrl = `${origin}/api/xj/agent/mcp`

  // CI / MCP 令牌
  const [tokens, setTokens] = useState<CIToken[]>([])
  const [loadingTokens, setLoadingTokens] = useState(false)
  const [tokenBusy, setTokenBusy] = useState(false)
  const [showTokenForm, setShowTokenForm] = useState(false)
  const [deleteTokenId, setDeleteTokenId] = useState<number | null>(null)
  const [freshToken, setFreshToken] = useState<CIToken | null>(null)
  const [showMcp, setShowMcp] = useState(false)
  const [builtinProject, setBuiltinProject] = useState(activeProjectId || projects[0]?.id || 0)
  const [ciName, setCiName] = useState('')
  const [ciModel, setCiModel] = useState('')
  const [ciGroup, setCiGroup] = useState('')
  const [ciMode, setCiMode] = useState('build')
  const [ciMaxCost, setCiMaxCost] = useState('5')

  // 定时任务
  const [schedules, setSchedules] = useState<Schedule[]>([])
  const [runs, setRuns] = useState<ScheduleRun[]>([])
  const [loadingSchedules, setLoadingSchedules] = useState(false)
  const [scheduleBusy, setScheduleBusy] = useState(false)
  const [showScheduleForm, setShowScheduleForm] = useState(false)
  const [deleteScheduleId, setDeleteScheduleId] = useState<number | null>(null)
  const [schProject, setSchProject] = useState(activeProjectId || projects[0]?.id || 0)
  const [schName, setSchName] = useState('每日仓库巡检')
  const [schCron, setSchCron] = useState('0 9 * * 1-5')
  const [schPrompt, setSchPrompt] = useState('检查仓库当前状态：运行已有测试或构建，总结发现的问题并给出最小修复建议。')
  const [schModel, setSchModel] = useState('')
  const [schGroup, setSchGroup] = useState('')
  const [schMode, setSchMode] = useState('build')
  const [schMaxCost, setSchMaxCost] = useState('5')

  useEffect(() => {
    if (activeProjectId > 0) {
      setBuiltinProject(activeProjectId)
      setSchProject(activeProjectId)
    } else {
      setBuiltinProject((prev) => prev || projects[0]?.id || 0)
      setSchProject((prev) => prev || projects[0]?.id || 0)
    }
  }, [activeProjectId, projects])

  const refreshTokens = useCallback(async () => {
    setLoadingTokens(true)
    try {
      const r = await agentJson<CIToken[]>('/api/xj/agent/ci-tokens')
      if (r.ok && Array.isArray(r.data)) setTokens(r.data)
    } finally {
      setLoadingTokens(false)
    }
  }, [])

  const refreshSchedules = useCallback(async () => {
    setLoadingSchedules(true)
    try {
      const [s, r] = await Promise.all([
        agentJson<Schedule[]>('/api/xj/agent/schedules'),
        agentJson<ScheduleRun[]>('/api/xj/agent/schedule-runs?limit=20'),
      ])
      if (s.ok && Array.isArray(s.data)) setSchedules(s.data)
      if (r.ok && Array.isArray(r.data)) setRuns(r.data)
    } finally {
      setLoadingSchedules(false)
    }
  }, [])

  useEffect(() => {
    void refreshTokens()
    void refreshSchedules()
  }, [refreshTokens, refreshSchedules])

  const createToken = async () => {
    if (tokenBusy) return
    if (!builtinProject) {
      showToast('请先选择一个项目工作区，再创建 CI / MCP 令牌')
      return
    }
    const maxCost = Number(ciMaxCost)
    if (!Number.isFinite(maxCost) || maxCost < 0.5 || maxCost > 20) {
      showToast('单任务金额上限需在 0.5 到 20 元之间')
      return
    }
    setTokenBusy(true)
    try {
      const r = await agentJson<CIToken>('/api/xj/agent/ci-tokens', {
        method: 'POST',
        body: JSON.stringify({
          project_id: builtinProject,
          name: ciName.trim(),
          model: ciModel.trim(),
          group: ciGroup.trim(),
          permission_mode: ciMode,
          max_cost: maxCost,
        }),
      })
      if (!r.ok || !r.data) {
        showToast(r.message || '创建 CI 令牌失败')
        return
      }
      setFreshToken(r.data)
      setShowTokenForm(false)
      setCiName('')
      setCiModel('')
      setCiGroup('')
      showToast('已创建 CI / MCP 令牌，明文只显示这一次，请立即保存')
      await refreshTokens()
    } finally {
      setTokenBusy(false)
    }
  }

  const toggleToken = async (t: CIToken) => {
    if (tokenBusy) return
    setTokenBusy(true)
    try {
      const r = await agentJson<CIToken>(`/api/xj/agent/ci-tokens/${t.id}`, {
        method: 'PUT',
        body: JSON.stringify({ enabled: !t.enabled }),
      })
      if (!r.ok) {
        showToast(r.message || '切换 CI 令牌状态失败')
        return
      }
      showToast(!t.enabled ? '已启用该 CI 令牌' : '已停用该 CI 令牌')
      await refreshTokens()
    } finally {
      setTokenBusy(false)
    }
  }

  const rotateToken = async (t: CIToken) => {
    if (tokenBusy) return
    setTokenBusy(true)
    try {
      const r = await agentJson<CIToken>(`/api/xj/agent/ci-tokens/${t.id}/rotate`, { method: 'POST', body: JSON.stringify({}) })
      if (!r.ok || !r.data) {
        showToast(r.message || '轮换 CI 令牌失败')
        return
      }
      setFreshToken(r.data)
      showToast('CI 令牌已轮换，旧令牌立即失效')
      await refreshTokens()
    } finally {
      setTokenBusy(false)
    }
  }

  const deleteToken = async (id: number) => {
    if (tokenBusy) return
    setTokenBusy(true)
    try {
      const r = await agentJson<{ deleted: boolean }>(`/api/xj/agent/ci-tokens/${id}`, { method: 'DELETE' })
      if (!r.ok) {
        showToast(r.message || '删除 CI 令牌失败')
        return
      }
      setDeleteTokenId(null)
      if (freshToken?.id === id) setFreshToken(null)
      showToast('已删除 CI 令牌')
      await refreshTokens()
    } finally {
      setTokenBusy(false)
    }
  }

  const createSchedule = async () => {
    if (scheduleBusy) return
    if (!schProject) {
      showToast('请先选择一个项目工作区')
      return
    }
    if (!schCron.trim()) {
      showToast('请填写 cron 表达式（5 段：分 时 日 月 周）')
      return
    }
    if (!schPrompt.trim()) {
      showToast('请填写定时任务描述')
      return
    }
    const maxCost = Number(schMaxCost)
    if (!Number.isFinite(maxCost) || maxCost < 0.5 || maxCost > 20) {
      showToast('单任务金额上限需在 0.5 到 20 元之间')
      return
    }
    setScheduleBusy(true)
    try {
      const r = await agentJson<Schedule>('/api/xj/agent/schedules', {
        method: 'POST',
        body: JSON.stringify({
          project_id: schProject,
          name: schName.trim(),
          cron_expr: schCron.trim(),
          prompt: schPrompt.trim(),
          model: schModel.trim(),
          group: schGroup.trim(),
          permission_mode: schMode,
          max_cost: maxCost,
          enabled: true,
        }),
      })
      if (!r.ok || !r.data) {
        showToast(r.message || '创建定时任务失败')
        return
      }
      setShowScheduleForm(false)
      showToast(`已创建定时任务「${r.data.name}」，下一次执行：${fmtTime(r.data.next_run_at)}`)
      await refreshSchedules()
    } finally {
      setScheduleBusy(false)
    }
  }

  const toggleSchedule = async (s: Schedule) => {
    if (scheduleBusy) return
    setScheduleBusy(true)
    try {
      const r = await agentJson<Schedule>(`/api/xj/agent/schedules/${s.id}`, {
        method: 'PUT',
        body: JSON.stringify({ enabled: !s.enabled }),
      })
      if (!r.ok) {
        showToast(r.message || '切换定时任务状态失败')
        return
      }
      showToast(!s.enabled ? '已启用该定时任务' : '已停用该定时任务')
      await refreshSchedules()
    } finally {
      setScheduleBusy(false)
    }
  }

  const runScheduleNow = async (s: Schedule) => {
    if (scheduleBusy) return
    setScheduleBusy(true)
    try {
      const r = await agentJson<{ run: ScheduleRun; task: { id: number } }>(`/api/xj/agent/schedules/${s.id}/run`, { method: 'POST', body: JSON.stringify({}) })
      if (!r.ok || !r.data) {
        showToast(r.message || '立即运行失败')
        await refreshSchedules()
        return
      }
      showToast(`已创建任务 #${r.data.task?.id || '-'}，可在任务列表查看进度`)
      await refreshSchedules()
    } finally {
      setScheduleBusy(false)
    }
  }

  const deleteSchedule = async (id: number) => {
    if (scheduleBusy) return
    setScheduleBusy(true)
    try {
      const r = await agentJson<{ deleted: boolean }>(`/api/xj/agent/schedules/${id}`, { method: 'DELETE' })
      if (!r.ok) {
        showToast(r.message || '删除定时任务失败')
        return
      }
      setDeleteScheduleId(null)
      showToast('已删除定时任务')
      await refreshSchedules()
    } finally {
      setScheduleBusy(false)
    }
  }

  const mcpSnippet = JSON.stringify({
    mcpServers: {
      'xingji-agent': {
        type: 'http',
        url: mcpUrl,
        headers: { Authorization: `Bearer ${freshToken?.token || '<你的 CI 令牌 xjci_...>'}` },
      },
    },
  }, null, 2)

  return (
    <div className='space-y-3'>
      {/* CI / CD 与远程 MCP */}
      <section className='rounded-xl border border-border/70 p-3'>
        <div className='mb-2 flex items-center gap-2'>
          <span className='flex h-7 w-7 items-center justify-center rounded-lg bg-muted'><Rocket className='h-3.5 w-3.5' /></span>
          <div className='min-w-0 flex-1'>
            <div className='text-[12.5px] font-semibold'>CI / CD 与远程 MCP</div>
            <div className='text-[10.5px] text-muted-foreground'>用项目级 CI 令牌从 GitHub Actions、GitLab CI 或 MCP 客户端调用Astra Agent；令牌绑定项目、模型与金额上限</div>
          </div>
          <button type='button' onClick={() => void refreshTokens()} className='rounded-lg border border-border p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground' aria-label='刷新 CI 令牌'>
            {loadingTokens ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <RefreshCw className='h-3.5 w-3.5' />}
          </button>
          <button type='button' onClick={() => setShowTokenForm((v) => !v)} className='inline-flex shrink-0 items-center gap-1 rounded-lg border border-border px-2.5 py-1.5 text-[11px] font-medium hover:bg-muted'>
            <Plus className='h-3.5 w-3.5' /> 新建令牌
          </button>
        </div>

        <div className='mb-2 rounded-lg border border-border/60 bg-muted/20 p-2.5 text-[11px]'>
          <div className='mb-1 flex items-center gap-2'>
            <b>远程 MCP Server（Streamable HTTP）</b>
            <button type='button' onClick={() => setShowMcp((v) => !v)} className='ml-auto text-[10.5px] text-muted-foreground hover:text-foreground'>{showMcp ? '收起配置' : '查看接入配置'}</button>
          </div>
          <div className='flex items-center gap-2'>
            <code className='min-w-0 flex-1 break-all rounded bg-background px-1.5 py-1 font-mono text-[10.5px]'>{mcpUrl}</code>
            <SmallCopy text={mcpUrl} onDone={showToast} />
          </div>
          <div className='mt-1 text-[10.5px] text-muted-foreground'>Codex、Claude 等支持 MCP 的客户端可直接接入；工具：xj_run_task、xj_get_task、xj_list_tasks、xj_list_projects、xj_stop_task。认证优先使用下方创建的 CI 令牌（任务权限模式可选），也可使用带「Agent」查看/执行权限的个人访问令牌（<a href='/settings/security' className='underline underline-offset-2'>设置 → 安全 → 访问令牌</a> 中勾选）或当前登录会话。旧版个人访问令牌不再支持 MCP。</div>
          {showMcp && (
            <div className='mt-2 space-y-1.5'>
              <div className='text-[10.5px] text-muted-foreground'>通用 MCP 客户端配置（JSON）：</div>
              <CodeBlock text={mcpSnippet} onCopy={showToast} />
              <div className='text-[10.5px] text-muted-foreground'>Codex config.toml 参考：</div>
              <CodeBlock text={`[mcp_servers.xingji-agent]\nurl = "${mcpUrl}"\nhttp_headers = { Authorization = "Bearer ${freshToken?.token || '<你的 CI 令牌>'}" }`} onCopy={showToast} />
            </div>
          )}
        </div>

        {freshToken?.token && (
          <div className='mb-2 rounded-lg border border-emerald-500/25 bg-emerald-500/5 p-2.5 text-[11px]'>
            <div className='mb-1 flex items-center justify-between gap-2'>
              <b>「{freshToken.name}」的 CI 令牌（明文只显示这一次）</b>
              <button type='button' onClick={() => setFreshToken(null)} className='text-muted-foreground hover:text-foreground'>关闭</button>
            </div>
            <div className='flex items-center gap-2'>
              <code className='min-w-0 flex-1 break-all rounded bg-background px-1.5 py-1 font-mono text-[10.5px]'>{freshToken.token}</code>
              <SmallCopy text={freshToken.token} onDone={showToast} />
            </div>
            <div className='mt-2 space-y-1.5'>
              <div className='text-[10.5px] text-muted-foreground'>本地 / CI 使用：</div>
              <CodeBlock text={`export XJ_AGENT_TOKEN=${freshToken.token}\nxj-agent run --mode ${freshToken.permission_mode} --json "检查仓库并总结待改进项"`} onCopy={showToast} />
              <div className='text-[10.5px] text-muted-foreground'>生成 GitHub Actions / GitLab CI 配置：</div>
              <CodeBlock text={`xj-agent ci init --platform github --schedule "0 1 * * 1-5"\nxj-agent ci init --platform gitlab --schedule "0 1 * * 1-5"`} onCopy={showToast} />
            </div>
          </div>
        )}

        {showTokenForm && (
          <div className='mb-2 rounded-xl border border-border/80 bg-muted/25 p-3'>
            <div className='mb-2 grid grid-cols-1 gap-2 sm:grid-cols-2'>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>绑定项目（令牌只能操作该项目）</label>
                <select value={builtinProject} onChange={(e) => setBuiltinProject(Number(e.target.value))} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground'>
                  {projects.length === 0 && <option value={0}>请先创建项目</option>}
                  {projects.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
                </select>
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>名称（可选）</label>
                <input value={ciName} onChange={(e) => setCiName(e.target.value)} placeholder='例如 GitHub Actions / Cursor MCP' maxLength={80} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
            </div>
            <div className='mb-2 grid grid-cols-2 gap-2 sm:grid-cols-4'>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>模型（可选）</label>
                <input value={ciModel} onChange={(e) => setCiModel(e.target.value)} placeholder='服务端默认' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>分组（可选）</label>
                <input value={ciGroup} onChange={(e) => setCiGroup(e.target.value)} placeholder='服务端默认' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>任务权限模式（可选）</label>
                <select value={ciMode} onChange={(e) => setCiMode(e.target.value)} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground'>
                  {MODE_OPTIONS.map((m) => <option key={m.id} value={m.id}>{m.label}</option>)}
                </select>
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>单任务上限（元）</label>
                <input value={ciMaxCost} onChange={(e) => setCiMaxCost(e.target.value)} inputMode='decimal' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
            </div>
            <div className='flex justify-end gap-2'>
              <button type='button' disabled={tokenBusy} onClick={() => setShowTokenForm(false)} className='rounded-lg border border-border px-3 py-1.5 text-[12px]'>取消</button>
              <button type='button' disabled={tokenBusy || !builtinProject} onClick={() => void createToken()} className='inline-flex items-center gap-1.5 rounded-lg bg-foreground px-3.5 py-1.5 text-[12px] font-medium text-background disabled:opacity-40'>
                {tokenBusy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <KeyRound className='h-3.5 w-3.5' />} 创建 CI 令牌
              </button>
            </div>
          </div>
        )}

        {tokens.length === 0 ? (
          <div className='rounded-lg border border-dashed border-border px-3 py-3 text-center text-[11.5px] text-muted-foreground'>还没有 CI / MCP 令牌。创建一个令牌即可在 GitHub Actions、GitLab CI 或 MCP 客户端调用Astra Agent。</div>
        ) : (
          <div className='space-y-2'>
            {tokens.map((t) => (
              <div key={t.id} className='rounded-xl border border-border/70 px-3 py-2.5'>
                <div className='flex items-start gap-2'>
                  <div className='min-w-0 flex-1'>
                    <div className='flex flex-wrap items-center gap-1.5'>
                      <b className='truncate text-[12.5px]'>{t.name}</b>
                      <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>{t.project_name || `项目 #${t.project_id}`}</span>
                      {t.team_id ? <span className='rounded bg-sky-500/10 px-1.5 py-0.5 text-[10px] text-sky-700'>团队 · {t.team_name || `#${t.team_id}`}</span> : null}
                      {t.creator_name ? <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>创建人 {t.creator_name}</span> : null}
                      <span className={`rounded px-1.5 py-0.5 text-[10px] ${t.enabled ? 'bg-emerald-500/10 text-emerald-700' : 'bg-muted text-muted-foreground'}`}>{t.enabled ? '已启用' : '已停用'}</span>
                    </div>
                    <div className='mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[10.5px] text-muted-foreground'>
                      <code className='rounded bg-muted/60 px-1.5 py-0.5 font-mono'>{t.token_prefix}…</code>
                      <span>{t.model} / {t.group}</span>
                      <span>模式 {t.permission_mode}</span>
                      <span>上限 ¥{t.max_cost}</span>
                      <span>最近使用 {fmtTime(t.last_used_at)}</span>
                    </div>
                  </div>
                  <div className='flex shrink-0 flex-wrap justify-end gap-1'>
                    {t.can_manage === false ? (
                      <span className='rounded px-1.5 py-1 text-[10px] text-muted-foreground'>只读</span>
                    ) : (
                      <>
                        <button type='button' disabled={tokenBusy} onClick={() => void rotateToken(t)} className='rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted disabled:opacity-50'>轮换令牌</button>
                        <button type='button' disabled={tokenBusy} onClick={() => void toggleToken(t)} className='rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted disabled:opacity-50'>{t.enabled ? '停用' : '启用'}</button>
                        {deleteTokenId === t.id ? (
                          <span className='inline-flex gap-1'>
                            <button type='button' disabled={tokenBusy} onClick={() => void deleteToken(t.id)} className='rounded-lg bg-red-600 px-2 py-1 text-[10.5px] text-white disabled:opacity-50'>确认删除</button>
                            <button type='button' onClick={() => setDeleteTokenId(null)} className='rounded-lg border border-border px-2 py-1 text-[10.5px]'>取消</button>
                          </span>
                        ) : (
                          <button type='button' aria-label='删除 CI 令牌' onClick={() => setDeleteTokenId(t.id)} className='rounded-lg p-1 text-muted-foreground hover:bg-muted hover:text-red-600'><Trash2 className='h-3.5 w-3.5' /></button>
                        )}
                      </>
                    )}
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      {/* 仓库定时任务 */}
      <section className='rounded-xl border border-border/70 p-3'>
        <div className='mb-2 flex items-center gap-2'>
          <span className='flex h-7 w-7 items-center justify-center rounded-lg bg-muted'><Clock className='h-3.5 w-3.5' /></span>
          <div className='min-w-0 flex-1'>
            <div className='text-[12.5px] font-semibold'>仓库定时任务</div>
            <div className='text-[10.5px] text-muted-foreground'>按 cron 周期自动创建 Agent 任务（每日巡检、每周依赖检查、定时跑测试），到点由服务端自动执行并记录结果</div>
          </div>
          <button type='button' onClick={() => void refreshSchedules()} className='rounded-lg border border-border p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground' aria-label='刷新定时任务'>
            {loadingSchedules ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <RefreshCw className='h-3.5 w-3.5' />}
          </button>
          <button type='button' onClick={() => setShowScheduleForm((v) => !v)} className='inline-flex shrink-0 items-center gap-1 rounded-lg border border-border px-2.5 py-1.5 text-[11px] font-medium hover:bg-muted'>
            <Plus className='h-3.5 w-3.5' /> 新建定时任务
          </button>
        </div>

        {showScheduleForm && (
          <div className='mb-2 rounded-xl border border-border/80 bg-muted/25 p-3'>
            <div className='mb-2 grid grid-cols-1 gap-2 sm:grid-cols-2'>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>绑定项目</label>
                <select value={schProject} onChange={(e) => setSchProject(Number(e.target.value))} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground'>
                  {projects.length === 0 && <option value={0}>请先创建项目</option>}
                  {projects.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
                </select>
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>任务名称</label>
                <input value={schName} onChange={(e) => setSchName(e.target.value)} maxLength={80} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
            </div>
            <div className='mb-2 grid grid-cols-1 gap-2 sm:grid-cols-2'>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>执行周期（cron：分 时 日 月 周，服务器使用北京时间）</label>
                <input value={schCron} onChange={(e) => setSchCron(e.target.value)} placeholder='0 9 * * 1-5' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 font-mono text-[12px] outline-none focus:border-foreground' />
                <div className='mt-1 flex flex-wrap gap-1'>
                  {CRON_PRESETS.map((p) => (
                    <button key={p.expr} type='button' onClick={() => setSchCron(p.expr)} className='rounded-md border border-border px-1.5 py-0.5 text-[10px] text-muted-foreground hover:bg-background hover:text-foreground'>{p.label}</button>
                  ))}
                </div>
              </div>
              <div className='grid grid-cols-2 gap-2'>
                <div>
                  <label className='mb-1 block text-[10.5px] text-muted-foreground'>模型（可选）</label>
                  <input value={schModel} onChange={(e) => setSchModel(e.target.value)} placeholder='服务端默认' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
                </div>
                <div>
                  <label className='mb-1 block text-[10.5px] text-muted-foreground'>分组（可选）</label>
                  <input value={schGroup} onChange={(e) => setSchGroup(e.target.value)} placeholder='服务端默认' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
                </div>
                <div>
                  <label className='mb-1 block text-[10.5px] text-muted-foreground'>任务权限模式（可选）</label>
                  <select value={schMode} onChange={(e) => setSchMode(e.target.value)} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground'>
                    {MODE_OPTIONS.map((m) => <option key={m.id} value={m.id}>{m.label}</option>)}
                  </select>
                </div>
                <div>
                  <label className='mb-1 block text-[10.5px] text-muted-foreground'>单任务上限（元）</label>
                  <input value={schMaxCost} onChange={(e) => setSchMaxCost(e.target.value)} inputMode='decimal' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
                </div>
              </div>
            </div>
            <div className='mb-2'>
              <label className='mb-1 block text-[10.5px] text-muted-foreground'>任务描述（每次触发时发给 Agent）</label>
              <textarea value={schPrompt} onChange={(e) => setSchPrompt(e.target.value)} rows={3} maxLength={4000} className='w-full resize-y rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] leading-relaxed outline-none focus:border-foreground' />
            </div>
            <div className='flex justify-end gap-2'>
              <button type='button' disabled={scheduleBusy} onClick={() => setShowScheduleForm(false)} className='rounded-lg border border-border px-3 py-1.5 text-[12px]'>取消</button>
              <button type='button' disabled={scheduleBusy || !schProject || !schCron.trim() || !schPrompt.trim()} onClick={() => void createSchedule()} className='inline-flex items-center gap-1.5 rounded-lg bg-foreground px-3.5 py-1.5 text-[12px] font-medium text-background disabled:opacity-40'>
                {scheduleBusy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <Clock className='h-3.5 w-3.5' />} 创建定时任务
              </button>
            </div>
          </div>
        )}

        {schedules.length === 0 ? (
          <div className='rounded-lg border border-dashed border-border px-3 py-3 text-center text-[11.5px] text-muted-foreground'>还没有仓库定时任务。创建后会按 cron 自动在项目工作区发起 Agent 任务。</div>
        ) : (
          <div className='space-y-2'>
            {schedules.map((s) => (
              <div key={s.id} className='rounded-xl border border-border/70 px-3 py-2.5'>
                <div className='flex items-start gap-2'>
                  <div className='min-w-0 flex-1'>
                    <div className='flex flex-wrap items-center gap-1.5'>
                      <b className='truncate text-[12.5px]'>{s.name}</b>
                      <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>{s.project_name || `项目 #${s.project_id}`}</span>
                      {s.team_id ? <span className='rounded bg-sky-500/10 px-1.5 py-0.5 text-[10px] text-sky-700'>团队 · {s.team_name || `#${s.team_id}`}</span> : null}
                      {s.creator_name ? <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>创建人 {s.creator_name}</span> : null}
                      <span className={`rounded px-1.5 py-0.5 text-[10px] ${s.enabled ? 'bg-emerald-500/10 text-emerald-700' : 'bg-muted text-muted-foreground'}`}>{s.enabled ? '已启用' : '已停用'}</span>
                      {s.last_status && <span className={`rounded px-1.5 py-0.5 text-[10px] ${runStatusClass(s.last_status)}`}>上次：{runStatusText(s.last_status)}</span>}
                    </div>
                    <div className='mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10.5px] text-muted-foreground'>
                      <code className='rounded bg-muted/60 px-1.5 py-0.5 font-mono'>{s.cron_expr}</code>
                      <span>下次 {fmtTime(s.next_run_at)}</span>
                      <span>上次 {fmtTime(s.last_run_at)}</span>
                      {s.last_task_id > 0 && <span>任务 #{s.last_task_id}</span>}
                      <span>{s.model} / {s.group}</span>
                      <span>模式 {s.permission_mode}</span>
                      <span>上限 ¥{s.max_cost}</span>
                    </div>
                    <div className='mt-1 line-clamp-2 text-[10.5px] text-muted-foreground'>{s.prompt}</div>
                    {s.last_error && <div className='mt-1 text-[10.5px] text-red-600'>{s.last_error}</div>}
                  </div>
                  <div className='flex shrink-0 flex-wrap justify-end gap-1'>
                    {s.can_manage === false ? (
                      <span className='rounded px-1.5 py-1 text-[10px] text-muted-foreground'>只读</span>
                    ) : (
                      <>
                        <button type='button' disabled={scheduleBusy} onClick={() => void runScheduleNow(s)} className='inline-flex items-center gap-1 rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted disabled:opacity-50'><Play className='h-3 w-3' /> 立即运行</button>
                        <button type='button' disabled={scheduleBusy} onClick={() => void toggleSchedule(s)} className='rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted disabled:opacity-50'>{s.enabled ? '停用' : '启用'}</button>
                        {deleteScheduleId === s.id ? (
                          <span className='inline-flex gap-1'>
                            <button type='button' disabled={scheduleBusy} onClick={() => void deleteSchedule(s.id)} className='rounded-lg bg-red-600 px-2 py-1 text-[10.5px] text-white disabled:opacity-50'>确认删除</button>
                            <button type='button' onClick={() => setDeleteScheduleId(null)} className='rounded-lg border border-border px-2 py-1 text-[10.5px]'>取消</button>
                          </span>
                        ) : (
                          <button type='button' aria-label='删除定时任务' onClick={() => setDeleteScheduleId(s.id)} className='rounded-lg p-1 text-muted-foreground hover:bg-muted hover:text-red-600'><Trash2 className='h-3.5 w-3.5' /></button>
                        )}
                      </>
                    )}
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}

        {runs.length > 0 && (
          <div className='mt-2'>
            <div className='mb-1 text-[10.5px] font-medium text-muted-foreground'>最近定时运行记录</div>
            <div className='max-h-44 space-y-1 overflow-y-auto rounded-lg border border-border/60'>
              {runs.map((r) => (
                <div key={r.id} className='flex items-start gap-2 border-b border-border/50 px-2.5 py-1.5 text-[10.5px] last:border-b-0'>
                  <span className={`shrink-0 rounded px-1.5 py-0.5 ${runStatusClass(r.status)}`}>{runStatusText(r.status)}</span>
                  <div className='min-w-0 flex-1'>
                    <div className='truncate'><b>{schedules.find((s) => s.id === r.schedule_id)?.name || `定时任务 #${r.schedule_id}`}</b> <span className='text-muted-foreground'>· {r.trigger === 'manual' ? '手动运行' : '定时触发'}{r.task_id ? ` · 任务 #${r.task_id}` : ''}</span></div>
                    {r.message && <div className='truncate text-muted-foreground'>{r.message}</div>}
                  </div>
                  <span className='shrink-0 text-muted-foreground'>{fmtTime(r.created_at)}</span>
                </div>
              ))}
            </div>
          </div>
        )}
      </section>
    </div>
  )
}