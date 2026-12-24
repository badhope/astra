import { Check, Copy, GitBranch, Loader2, Plus, RefreshCw, Send, Terminal, Trash2, Webhook } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'

import { agentJson } from './agent'
import type { AgentProject } from './projects'
import { AgentP8AutomationSections } from './automation_p8'

type CliInfo = {
  version: string
  available: boolean
  download_path: string
  default_model: string
  default_group: string
  webhook_events: string[]
}

type HookMeta = {
  default_model: string
  default_group: string
  providers: string[]
  writeback_providers: string[]
  default_label: string
  default_mention: string
}

type GitHook = {
  id: number
  user_id: number
  team_id: number
  team_name: string
  creator_name: string
  can_manage: boolean
  project_id: number
  name: string
  provider: string
  repo: string
  api_base: string
  secret: string
  token_set: boolean
  github_app_id: number
  github_installation_id: number
  github_private_key_set: boolean
  gate_mode: string
  trigger_label: string
  trigger_mention: string
  instructions: string
  model: string
  group: string
  permission_mode: string
  auto_comment: boolean
  auto_review: boolean
  review_block_on: string
  enabled: boolean
  webhook_url: string
}

type GHInstallation = {
  id: number
  account_login: string
  account_type: string
  repository_selection: string
  html_url: string
  suspended: boolean
  created_at: string
}

type GHRepo = {
  id: number
  full_name: string
  private: boolean
  default_branch: string
  html_url: string
  permissions?: Record<string, unknown>
}

type HookVerify = {
  provider: string
  repo: string
  auth_mode?: string
  html_url?: string
  default_branch?: string
  can_push?: boolean
  can_create_pr?: boolean
  can_review?: boolean
  can_check_run?: boolean
  warnings?: string[]
}

type ReviewFinding = {
  severity: string
  path: string
  line: number
  title: string
  body: string
  rule?: string
  inline?: boolean
}

type GitReview = {
  id: number
  hook_id: number
  project_id: number
  team_id: number
  task_id: number
  fix_task_id?: number
  fix_task_status?: string
  fix_branch?: string
  fix_remote_ref?: string
  fix_remote_sha?: string
  fix_commit?: string
  fix_pushed?: boolean
  fix_push_error?: string
  gate_context?: string
  gate_state?: string
  gate_sha?: string
  gate_posted?: boolean
  gate_error?: string
  provider: string
  repo: string
  number: number
  title: string
  status: string
  verdict: string
  block_on: string
  summary: string
  findings: ReviewFinding[]
  counts: Record<string, number>
  rule_source: string
  diff_stats?: { files?: unknown[]; additions?: number; deletions?: number; truncated?: boolean }
  posted: boolean
  post_error: string
  cost_quota: number
  created_at: number
  finished_at: number
}

type GitEvent = {
  id: number
  hook_id: number
  task_id: number
  provider: string
  event: string
  action: string
  repo: string
  issue_number: number
  is_pr: boolean
  title: string
  actor: string
  status: string
  message: string
  comment_posted: boolean
  created_at: number
}

type UserWebhook = {
  id: number
  name: string
  url: string
  secret: string
  events: string
  enabled: boolean
}

type WebhookDelivery = {
  id: number
  webhook_id: number
  task_id: number
  event: string
  status: string
  attempts: number
  response_code: number
  response_body: string
  error: string
  created_at: number
}

const EVENT_OPTIONS = [
  { id: 'task.done', label: '任务完成' },
  { id: 'task.failed', label: '任务失败' },
  { id: 'task.stopped', label: '任务停止' },
  { id: 'task.waiting_approval', label: '等待审批/回答' },
]

const PROVIDER_LABELS: Record<string, string> = {
  github: 'GitHub',
  gitlab: 'GitLab',
  gitee: 'Gitee',
  gitcode: 'GitCode',
}

function statusClass(status: string) {
  if (status === 'comment_posted' || status === 'success') return 'bg-emerald-500/10 text-emerald-700'
  if (status === 'failed' || status === 'comment_failed') return 'bg-red-500/10 text-red-600'
  if (status === 'skipped') return 'bg-muted text-muted-foreground'
  if (status === 'triggered' || status === 'retrying' || status === 'pending') return 'bg-amber-500/10 text-amber-700'
  return 'bg-muted text-muted-foreground'
}

function statusText(status: string) {
  const map: Record<string, string> = {
    received: '已接收',
    skipped: '已忽略',
    triggered: '已创建任务',
    failed: '失败',
    done: '已完成',
    comment_posted: '已回评',
    comment_failed: '回评失败',
    pending: '待发送',
    retrying: '重试中',
    success: '已送达',
  }
  return map[status] || status
}

function fmtTime(sec: number) {
  if (!sec) return '-'
  try {
    return new Date(sec * 1000).toLocaleString('zh-CN', { hour12: false, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
  } catch {
    return '-'
  }
}

function CopyButton({ text, label, onDone }: { text: string; label?: string; onDone?: (msg: string) => void }) {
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
    onDone?.('已复制到剪贴板')
    window.setTimeout(() => setOk(false), 1600)
  }
  return (
    <button type='button' onClick={() => void copy()} className='inline-flex shrink-0 items-center gap-1 rounded-lg border border-border px-2 py-1 text-[11px] hover:bg-muted'>
      {ok ? <Check className='h-3 w-3 text-emerald-600' /> : <Copy className='h-3 w-3' />}
      {label || (ok ? '已复制' : '复制')}
    </button>
  )
}

function CodeLine({ text, onCopy }: { text: string; onCopy?: (msg: string) => void }) {
  return (
    <div className='flex items-start gap-2 rounded-lg bg-muted/55 px-2.5 py-1.5'>
      <code className='min-w-0 flex-1 whitespace-pre-wrap break-all font-mono text-[11px] leading-relaxed'>{text}</code>
      <CopyButton text={text} onDone={onCopy} />
    </div>
  )
}

export function AgentAutomationPanel({
  projects,
  activeProjectId,
  showToast,
}: {
  projects: AgentProject[]
  activeProjectId: number
  showToast: (msg: string) => void
}) {
  const [info, setInfo] = useState<CliInfo | null>(null)
  const [meta, setMeta] = useState<HookMeta | null>(null)
  const [hooks, setHooks] = useState<GitHook[]>([])
  const [events, setEvents] = useState<GitEvent[]>([])
  const [reviews, setReviews] = useState<GitReview[]>([])
  const [expandedReviewId, setExpandedReviewId] = useState<number | null>(null)
  const [reviewHookId, setReviewHookId] = useState<number>(0)
  const [reviewNumber, setReviewNumber] = useState('')
  const [reviewBusy, setReviewBusy] = useState(false)
  const [fixingReviewId, setFixingReviewId] = useState(0)
  const [pushingReviewId, setPushingReviewId] = useState(0)
  const [retriggerAfterPush, setRetriggerAfterPush] = useState(true)
  const [webhooks, setWebhooks] = useState<UserWebhook[]>([])
  const [deliveries, setDeliveries] = useState<WebhookDelivery[]>([])
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  const [selectedProject, setSelectedProject] = useState<number>(activeProjectId || projects[0]?.id || 0)
  const [showGitForm, setShowGitForm] = useState(false)
  const [showWebhookForm, setShowWebhookForm] = useState(false)
  const [visibleSecrets, setVisibleSecrets] = useState<Record<string, boolean>>({})
  const [deleteHookId, setDeleteHookId] = useState<number | null>(null)
  const [deleteWebhookId, setDeleteWebhookId] = useState<number | null>(null)
  const [createdHook, setCreatedHook] = useState<GitHook | null>(null)
  const [createdWebhook, setCreatedWebhook] = useState<UserWebhook | null>(null)

  const [provider, setProvider] = useState('github')
  const [repo, setRepo] = useState('')
  const [hookName, setHookName] = useState('')
  const [triggerLabel, setTriggerLabel] = useState('xj-agent')
  const [triggerMention, setTriggerMention] = useState('@astra')
  const [hookModel, setHookModel] = useState('')
  const [hookGroup, setHookGroup] = useState('')
  const [hookMode, setHookMode] = useState('build')
  const [autoReview, setAutoReview] = useState(true)
  const [reviewBlockOn, setReviewBlockOn] = useState('high')
  const [accessToken, setAccessToken] = useState('')
  const [apiBase, setApiBase] = useState('')
  const [githubAppId, setGithubAppId] = useState('')
  const [githubInstallationId, setGithubInstallationId] = useState('')
  const [githubPrivateKey, setGithubPrivateKey] = useState('')
  const [ghInstallations, setGhInstallations] = useState<GHInstallation[]>([])
  const [ghRepos, setGhRepos] = useState<GHRepo[]>([])
  const [ghBusy, setGhBusy] = useState<'' | 'installations' | 'repos'>('')
  const [verifyBusyId, setVerifyBusyId] = useState(0)
  const [verifyResults, setVerifyResults] = useState<Record<number, { loading?: boolean; ok?: boolean; message?: string; data?: HookVerify }>>({})
  const [gateMode, setGateMode] = useState('status')
  const [instructions, setInstructions] = useState('')

  const [whName, setWhName] = useState('任务完成通知')
  const [whUrl, setWhUrl] = useState('')
  const [whSecret, setWhSecret] = useState('')
  const [whEvents, setWhEvents] = useState<string[]>(EVENT_OPTIONS.map((e) => e.id))

  useEffect(() => {
    if (activeProjectId > 0) setSelectedProject(activeProjectId)
    else setSelectedProject((prev) => prev || projects[0]?.id || 0)
  }, [activeProjectId, projects])

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      const qs = selectedProject > 0 ? `?project_id=${selectedProject}` : ''
      const [i, m, h, e, rv, w, d] = await Promise.all([
        agentJson<CliInfo>('/api/xj/agent/cli/info'),
        agentJson<HookMeta>('/api/xj/agent/git-hooks/meta'),
        agentJson<GitHook[]>(`/api/xj/agent/git-hooks${qs}`),
        agentJson<GitEvent[]>(`/api/xj/agent/git-events?limit=15${selectedProject > 0 ? `&project_id=${selectedProject}` : ''}`),
        agentJson<GitReview[]>(`/api/xj/agent/reviews?limit=20${selectedProject > 0 ? `&project_id=${selectedProject}` : ''}`),
        agentJson<UserWebhook[]>('/api/xj/agent/webhooks'),
        agentJson<WebhookDelivery[]>('/api/xj/agent/webhook-deliveries?limit=15'),
      ])
      if (i.ok && i.data) setInfo(i.data)
      if (m.ok && m.data) setMeta(m.data)
      if (h.ok && Array.isArray(h.data)) {
        setHooks(h.data)
        setReviewHookId((prev) => (h.data?.some((x) => x.id === prev) ? prev : h.data?.[0]?.id || 0))
      }
      if (e.ok && Array.isArray(e.data)) setEvents(e.data)
      if (rv.ok && Array.isArray(rv.data)) setReviews(rv.data)
      if (w.ok && Array.isArray(w.data)) setWebhooks(w.data)
      if (d.ok && Array.isArray(d.data)) setDeliveries(d.data)
    } finally {
      setLoading(false)
    }
  }, [selectedProject])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const origin = window.location.origin
  const downloadUrl = `${origin}${info?.download_path || '/api/xj/agent/cli/download'}`

  const submitHook = async () => {
    if (busy) return
    if (!selectedProject) {
      showToast('请先选择一个项目工作区，再创建 Git 自动化')
      return
    }
    if (!repo.trim()) {
      showToast('请填写仓库，例如 owner/repo')
      return
    }
    setBusy(true)
    try {
      const r = await agentJson<GitHook>('/api/xj/agent/git-hooks', {
        method: 'POST',
        body: JSON.stringify({
          project_id: selectedProject,
          name: hookName.trim(),
          provider,
          repo: repo.trim(),
          api_base: apiBase.trim(),
          access_token: accessToken.trim(),
          github_app_id: Number(githubAppId.trim()) || 0,
          github_installation_id: Number(githubInstallationId.trim()) || 0,
          github_app_private_key: githubPrivateKey.trim(),
          gate_mode: gateMode,
          trigger_label: triggerLabel.trim(),
          trigger_mention: triggerMention.trim(),
          instructions: instructions.trim(),
          model: hookModel.trim(),
          group: hookGroup.trim(),
          permission_mode: hookMode,
          auto_comment: true,
          auto_review: autoReview,
          review_block_on: reviewBlockOn,
          enabled: true,
        }),
      })
      if (!r.ok || !r.data) {
        showToast(r.message || '创建 Git 自动化失败')
        return
      }
      setCreatedHook(r.data)
      setShowGitForm(false)
      setRepo('')
      setHookName('')
      setAccessToken('')
      setApiBase('')
      setGithubAppId('')
      setGithubInstallationId('')
      setGithubPrivateKey('')
      setGhInstallations([])
      setGhRepos([])
      setGateMode('status')
      setInstructions('')
      setAutoReview(true)
      setReviewBlockOn('high')
      showToast('已创建 Git 自动化，请复制 Webhook 地址和密钥填到仓库设置')
      await refresh()
    } finally {
      setBusy(false)
    }
  }

  const discoverInstallations = async () => {
    if (ghBusy) return
    const appId = Number(githubAppId.trim())
    if (!appId || !githubPrivateKey.trim()) {
      showToast('请先填写 GitHub App ID 和 Private Key')
      return
    }
    setGhBusy('installations')
    const r = await agentJson<{ installations: GHInstallation[] }>('/api/xj/agent/github-app/installations', {
      method: 'POST',
      body: JSON.stringify({ app_id: appId, private_key: githubPrivateKey.trim() }),
    })
    setGhBusy('')
    if (!r.ok || !r.data) {
      showToast(r.message || '读取 GitHub App 安装列表失败')
      return
    }
    const list = r.data.installations || []
    setGhInstallations(list)
    if (list.length === 0) {
      showToast('该 App 还没有安装记录，请先在 GitHub App 设置页安装到目标账号或组织')
      return
    }
    if (list.length === 1 && !githubInstallationId.trim()) setGithubInstallationId(String(list[0].id))
    showToast(`找到 ${list.length} 个安装，请选择目标 Installation ID`)
  }

  const discoverRepos = async () => {
    if (ghBusy) return
    const appId = Number(githubAppId.trim())
    const installationId = Number(githubInstallationId.trim())
    if (!appId || !installationId || !githubPrivateKey.trim()) {
      showToast('请先填写 App ID、Installation ID 和 Private Key')
      return
    }
    setGhBusy('repos')
    const r = await agentJson<{ repositories: GHRepo[] }>('/api/xj/agent/github-app/repositories', {
      method: 'POST',
      body: JSON.stringify({ app_id: appId, installation_id: installationId, private_key: githubPrivateKey.trim() }),
    })
    setGhBusy('')
    if (!r.ok || !r.data) {
      showToast(r.message || '读取 App 可访问仓库失败')
      return
    }
    const repos = r.data.repositories || []
    setGhRepos(repos)
    if (repos.length === 0) {
      showToast('该安装没有可访问的仓库，请在 GitHub 安装设置中授予仓库权限')
      return
    }
    if (repos.length === 1 && !repo.trim()) {
      setRepo(repos[0].full_name)
      if (!hookName.trim()) setHookName(`${repos[0].full_name.split('/').pop() || '仓库'} 自动化`)
    }
    showToast(`找到 ${repos.length} 个可访问仓库`)
  }

  const verifyHook = async (h: GitHook) => {
    if (verifyBusyId) return
    setVerifyBusyId(h.id)
    setVerifyResults((prev) => ({ ...prev, [h.id]: { loading: true } }))
    const r = await agentJson<HookVerify>(`/api/xj/agent/git-hooks/${h.id}/verify`, {
      method: 'POST',
      body: JSON.stringify({}),
    })
    setVerifyBusyId(0)
    if (!r.ok || !r.data) {
      setVerifyResults((prev) => ({ ...prev, [h.id]: { ok: false, message: r.message || '连接检测失败' } }))
      showToast(r.message || '连接检测失败')
      return
    }
    setVerifyResults((prev) => ({ ...prev, [h.id]: { ok: true, data: r.data } }))
    showToast('连接正常')
  }

  const toggleHook = async (h: GitHook) => {
    if (busy) return
    setBusy(true)
    try {
      const r = await agentJson<GitHook>(`/api/xj/agent/git-hooks/${h.id}`, {
        method: 'PUT',
        body: JSON.stringify({
          provider: h.provider,
          repo: h.repo,
          name: h.name,
          api_base: h.api_base,
          trigger_label: h.trigger_label,
          trigger_mention: h.trigger_mention,
          instructions: h.instructions,
          model: h.model,
          group: h.group,
          permission_mode: h.permission_mode,
          auto_comment: h.auto_comment,
          auto_review: h.auto_review,
          review_block_on: h.review_block_on,
          enabled: !h.enabled,
        }),
      })
      if (!r.ok) {
        showToast(r.message || '切换状态失败')
        return
      }
      showToast(!h.enabled ? '已启用该仓库自动化' : '已停用该仓库自动化')
      await refresh()
    } finally {
      setBusy(false)
    }
  }

  const rotateHook = async (h: GitHook) => {
    if (busy) return
    setBusy(true)
    try {
      const r = await agentJson<GitHook>(`/api/xj/agent/git-hooks/${h.id}/rotate-secret`, { method: 'POST', body: JSON.stringify({}) })
      if (!r.ok || !r.data) {
        showToast(r.message || '刷新密钥失败')
        return
      }
      showToast('密钥已刷新，请同步更新仓库 Webhook 配置')
      setCreatedHook(r.data)
      await refresh()
    } finally {
      setBusy(false)
    }
  }

  const triggerReview = async () => {
    if (reviewBusy) return
    const num = Number(reviewNumber.trim())
    if (!reviewHookId || !Number.isFinite(num) || num <= 0) {
      showToast('请选择仓库自动化并填写大于 0 的 PR/MR 编号')
      return
    }
    setReviewBusy(true)
    try {
      const r = await agentJson<{ review: GitReview; task_id: number }>('/api/xj/agent/reviews', {
        method: 'POST',
        body: JSON.stringify({ hook_id: reviewHookId, number: num }),
      })
      if (!r.ok) {
        showToast(r.message || '触发审查失败')
        return
      }
      setReviewNumber('')
      showToast('已启动 PR/MR 自动审查，完成后自动回评')
      await refresh()
    } finally {
      setReviewBusy(false)
    }
  }

  const fixReview = async (rv: GitReview) => {
    if (fixingReviewId) return
    setFixingReviewId(rv.id)
    try {
      const r = await agentJson<{ task_id: number; branch: string; reused?: boolean }>(`/api/xj/agent/reviews/${rv.id}/fix`, {
        method: 'POST',
        body: JSON.stringify({}),
      })
      if (!r.ok) {
        showToast(r.message || '创建修复任务失败')
        return
      }
      showToast(r.message || `已创建修复分支任务 #${r.data?.task_id || ''}`)
      await refresh()
    } finally {
      setFixingReviewId(0)
    }
  }

  const pushReviewFix = async (rv: GitReview) => {
    if (pushingReviewId || fixingReviewId) return
    if (!window.confirm(`确认把修复分支 ${rv.fix_branch || ''} 推送到远端分支 ${rv.fix_remote_ref || ''} 并在 PR/MR 回评？`)) return
    setPushingReviewId(rv.id)
    try {
      const r = await agentJson<{ fix_commit?: string; comment_posted?: boolean; review_retriggered?: boolean; retrigger_message?: string }>(`/api/xj/agent/reviews/${rv.id}/fix/push`, {
        method: 'POST',
        body: JSON.stringify({ retrigger_review: retriggerAfterPush }),
      })
      if (!r.ok) {
        showToast(r.message || '推送修复分支失败')
        await refresh()
        return
      }
      showToast(r.message || '已推送修复分支并回评')
      await refresh()
    } finally {
      setPushingReviewId(0)
    }
  }

  const deleteHook = async (id: number) => {
    if (busy) return
    setBusy(true)
    try {
      const r = await agentJson<{ deleted: boolean }>(`/api/xj/agent/git-hooks/${id}`, { method: 'DELETE' })
      if (!r.ok) {
        showToast(r.message || '删除失败')
        return
      }
      setDeleteHookId(null)
      if (createdHook?.id === id) setCreatedHook(null)
      showToast('已删除 Git 自动化配置')
      await refresh()
    } finally {
      setBusy(false)
    }
  }

  const submitWebhook = async () => {
    if (busy) return
    if (!whUrl.trim()) {
      showToast('请填写回调地址')
      return
    }
    if (whEvents.length === 0) {
      showToast('至少选择一个触发事件')
      return
    }
    setBusy(true)
    try {
      const r = await agentJson<UserWebhook>('/api/xj/agent/webhooks', {
        method: 'POST',
        body: JSON.stringify({ name: whName.trim(), url: whUrl.trim(), secret: whSecret.trim(), events: whEvents.join(',') }),
      })
      if (!r.ok || !r.data) {
        showToast(r.message || '创建 Webhook 失败')
        return
      }
      setCreatedWebhook(r.data)
      setShowWebhookForm(false)
      setWhUrl('')
      setWhSecret('')
      showToast('已创建任务通知 Webhook，请保存签名密钥')
      await refresh()
    } finally {
      setBusy(false)
    }
  }

  const toggleWebhook = async (w: UserWebhook) => {
    if (busy) return
    setBusy(true)
    try {
      const r = await agentJson<UserWebhook>(`/api/xj/agent/webhooks/${w.id}`, {
        method: 'PUT',
        body: JSON.stringify({ name: w.name, url: w.url, events: w.events, enabled: !w.enabled }),
      })
      if (!r.ok) {
        showToast(r.message || '切换状态失败')
        return
      }
      showToast(!w.enabled ? '已启用回调' : '已停用回调')
      await refresh()
    } finally {
      setBusy(false)
    }
  }

  const rotateWebhook = async (w: UserWebhook) => {
    if (busy) return
    setBusy(true)
    try {
      const r = await agentJson<UserWebhook>(`/api/xj/agent/webhooks/${w.id}/rotate-secret`, { method: 'POST', body: JSON.stringify({}) })
      if (!r.ok || !r.data) {
        showToast(r.message || '刷新密钥失败')
        return
      }
      setCreatedWebhook(r.data)
      showToast('签名密钥已刷新')
      await refresh()
    } finally {
      setBusy(false)
    }
  }

  const testWebhook = async (w: UserWebhook) => {
    if (busy) return
    setBusy(true)
    try {
      const r = await agentJson<{ status: string; response_code: number }>(`/api/xj/agent/webhooks/${w.id}/test`, { method: 'POST', body: JSON.stringify({}) })
      if (!r.ok) {
        showToast(r.message || '测试回调失败')
        return
      }
      showToast(`测试回调成功${r.data?.response_code ? `（HTTP ${r.data.response_code}）` : ''}`)
      await refresh()
    } finally {
      setBusy(false)
    }
  }

  const deleteWebhook = async (id: number) => {
    if (busy) return
    setBusy(true)
    try {
      const r = await agentJson<{ deleted: boolean }>(`/api/xj/agent/webhooks/${id}`, { method: 'DELETE' })
      if (!r.ok) {
        showToast(r.message || '删除失败')
        return
      }
      setDeleteWebhookId(null)
      if (createdWebhook?.id === id) setCreatedWebhook(null)
      showToast('已删除 Webhook')
      await refresh()
    } finally {
      setBusy(false)
    }
  }

  const toggleSecret = (key: string) => setVisibleSecrets((prev) => ({ ...prev, [key]: !prev[key] }))

  return (
    <div className='space-y-3'>
      {/* CLI 与 IDE */}
      <section className='rounded-xl border border-border/70 bg-muted/15 p-3'>
        <div className='mb-2 flex items-center gap-2'>
          <span className='flex h-7 w-7 items-center justify-center rounded-lg bg-muted'><Terminal className='h-3.5 w-3.5' /></span>
          <div className='min-w-0 flex-1'>
            <div className='text-[12.5px] font-semibold'>命令行与 IDE 集成</div>
            <div className='text-[10.5px] text-muted-foreground'>在本地仓库直接用命令行跑复杂任务，或生成 VS Code 任务菜单</div>
          </div>
          <button type='button' onClick={() => void refresh()} className='rounded-lg border border-border p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground' aria-label='刷新'>
            {loading ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <RefreshCw className='h-3.5 w-3.5' />}
          </button>
        </div>
        <div className='space-y-1.5'>
          <div className='text-[10.5px] text-muted-foreground'>① 下载并安装（Linux amd64）</div>
          <CodeLine text={`curl -fsSL ${downloadUrl} -o xj-agent && chmod +x xj-agent && sudo mv xj-agent /usr/local/bin/xj-agent`} onCopy={showToast} />
          <div className='text-[10.5px] text-muted-foreground'>② 登录（使用本站账号）</div>
          <CodeLine text={`xj-agent login --base ${origin}`} onCopy={showToast} />
          <div className='text-[10.5px] text-muted-foreground'>③ 绑定项目运行任务{info?.default_model ? `（默认模型 ${info.default_model} / ${info.default_group}）` : ''}</div>
          <CodeLine text={`xj-agent run --project ${selectedProject || '<项目ID>'} "检查并修复项目中的问题"`} onCopy={showToast} />
          <div className='text-[10.5px] text-muted-foreground'>④ 在 VS Code 仓库根目录生成任务菜单</div>
          <CodeLine text={`xj-agent ide init --project ${selectedProject || '<项目ID>'}`} onCopy={showToast} />
        </div>
        {info && !info.available && (
          <div className='mt-2 rounded-lg bg-amber-500/10 px-2.5 py-1.5 text-[11px] text-amber-700'>服务器尚未放置 CLI 二进制，下载暂不可用；其余功能不受影响。</div>
        )}
      </section>

      <AgentP8AutomationSections projects={projects} activeProjectId={activeProjectId} showToast={showToast} />

      {/* Git 仓库自动化 */}
      <section className='rounded-xl border border-border/70 p-3'>
        <div className='mb-2 flex items-center gap-2'>
          <span className='flex h-7 w-7 items-center justify-center rounded-lg bg-muted'><GitBranch className='h-3.5 w-3.5' /></span>
          <div className='min-w-0 flex-1'>
            <div className='text-[12.5px] font-semibold'>Git 仓库自动化</div>
            <div className='text-[10.5px] text-muted-foreground'>Issue/PR 评论 @{meta?.default_mention?.replace(/^@/, '') || 'xingji'} 或打上标签后自动创建 Agent 任务，完成后可自动回评</div>
          </div>
          <button type='button' onClick={() => setShowGitForm((v) => !v)} className='inline-flex shrink-0 items-center gap-1 rounded-lg border border-border px-2.5 py-1.5 text-[11px] font-medium hover:bg-muted'>
            <Plus className='h-3.5 w-3.5' /> 新建
          </button>
        </div>

        {createdHook && (
          <div className='mb-2 rounded-lg border border-emerald-500/25 bg-emerald-500/5 p-2.5 text-[11px]'>
            <div className='mb-1 flex items-center justify-between gap-2'>
              <b>「{createdHook.name}」已生成 Webhook 配置</b>
              <button type='button' onClick={() => setCreatedHook(null)} className='text-muted-foreground hover:text-foreground'>关闭</button>
            </div>
            <div className='mb-1 text-[10.5px] text-muted-foreground'>在 {PROVIDER_LABELS[createdHook.provider] || createdHook.provider} 仓库的 Webhook 设置中填入：</div>
            <div className='space-y-1'>
              <div className='flex items-center gap-2'><span className='w-20 shrink-0 text-muted-foreground'>Payload URL</span><code className='min-w-0 flex-1 break-all rounded bg-background px-1.5 py-1 font-mono text-[10.5px]'>{createdHook.webhook_url}</code><CopyButton text={createdHook.webhook_url} onDone={showToast} /></div>
              <div className='flex items-center gap-2'><span className='w-20 shrink-0 text-muted-foreground'>Secret</span><code className='min-w-0 flex-1 break-all rounded bg-background px-1.5 py-1 font-mono text-[10.5px]'>{visibleSecrets[`h${createdHook.id}`] ? createdHook.secret : '••••••••••••••••••••••••'}</code>
                <button type='button' onClick={() => toggleSecret(`h${createdHook.id}`)} className='rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted'>{visibleSecrets[`h${createdHook.id}`] ? '隐藏' : '显示'}</button>
                <CopyButton text={createdHook.secret} onDone={showToast} />
              </div>
            </div>
            <div className='mt-1.5 text-[10.5px] text-muted-foreground'>Content type 选 JSON；{createdHook.provider === 'github' ? '事件至少勾选 Issues、Issue comments、Pull requests。' : createdHook.provider === 'gitlab' ? '事件勾选 Issues events、Comments、Merge request events。' : '事件勾选 Issue、Issue comment、Pull request。'}{createdHook.provider === 'gitcode' ? ' GitCode 目前仅触发任务，不自动回评。' : ''}</div>
          </div>
        )}

        {showGitForm && (
          <div className='mb-2 rounded-xl border border-border/80 bg-muted/25 p-3'>
            <div className='mb-2 grid grid-cols-1 gap-2 sm:grid-cols-2'>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>绑定项目</label>
                <select value={selectedProject} onChange={(e) => setSelectedProject(Number(e.target.value))} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground'>
                  {projects.length === 0 && <option value={0}>请先创建项目</option>}
                  {projects.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
                </select>
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>平台</label>
                <select value={provider} onChange={(e) => setProvider(e.target.value)} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground'>
                  {(meta?.providers || ['github', 'gitlab', 'gitee', 'gitcode']).map((p) => <option key={p} value={p}>{PROVIDER_LABELS[p] || p}</option>)}
                </select>
              </div>
            </div>
            <div className='mb-2 grid grid-cols-1 gap-2 sm:grid-cols-2'>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>仓库（owner/repo）</label>
                <input value={repo} onChange={(e) => setRepo(e.target.value)} placeholder='例如 octocat/hello-world' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>名称（可选）</label>
                <input value={hookName} onChange={(e) => setHookName(e.target.value)} placeholder='默认用「仓库名 自动化」' maxLength={80} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
            </div>
            <div className='mb-2 grid grid-cols-2 gap-2 sm:grid-cols-4'>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>触发标签</label>
                <input value={triggerLabel} onChange={(e) => setTriggerLabel(e.target.value)} placeholder={meta?.default_label || 'xj-agent'} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>评论关键词</label>
                <input value={triggerMention} onChange={(e) => setTriggerMention(e.target.value)} placeholder={meta?.default_mention || '@astra'} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>模型（可选）</label>
                <input value={hookModel} onChange={(e) => setHookModel(e.target.value)} placeholder={meta?.default_model || '服务端默认'} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>分组（可选）</label>
                <input value={hookGroup} onChange={(e) => setHookGroup(e.target.value)} placeholder={meta?.default_group || '服务端默认'} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
            </div>
            <div className='mb-2 grid grid-cols-1 gap-2 sm:grid-cols-2'>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>访问令牌（可选，用于任务结束后自动回评）</label>
                <input value={accessToken} onChange={(e) => setAccessToken(e.target.value)} type='password' autoComplete='off' placeholder={provider === 'github' ? 'GitHub Personal Access Token（issues 写权限）' : provider === 'gitlab' ? 'GitLab Access Token（api 权限）' : provider === 'gitee' ? 'Gitee 私人令牌' : 'GitCode 暂不支持自动回评'} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>API 地址（可选，自建 GitLab 或代理）</label>
                <input value={apiBase} onChange={(e) => setApiBase(e.target.value)} placeholder={provider === 'github' ? '默认 https://api.github.com' : provider === 'gitlab' ? '默认 https://gitlab.com' : '默认官方地址'} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
            </div>
            <div className='mb-2 grid grid-cols-1 gap-2 sm:grid-cols-3'>
              <div className='sm:col-span-2'>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>附加要求（可选，每次触发任务都会带上）</label>
                <input value={instructions} onChange={(e) => setInstructions(e.target.value)} placeholder='例如：修改后必须运行 npm test；只改 src 目录' maxLength={4000} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>权限模式</label>
                <select value={hookMode} onChange={(e) => setHookMode(e.target.value)} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground'>
                  <option value='build'>build（完整执行）</option>
                  <option value='edit'>edit（仅改文件）</option>
                  <option value='plan'>plan（只读分析）</option>
                  <option value='guarded'>guarded（逐次审批）</option>
                  <option value='yolo'>yolo（自动批准）</option>
                </select>
              </div>
            </div>
            {provider === 'github' && (
              <div className='mb-2 rounded-lg border border-border/70 bg-background/60 p-2.5'>
                <div className='mb-2 flex flex-wrap items-center gap-x-3 gap-y-1.5'>
                  <span className='text-[11.5px] font-medium'>GitHub 门禁回写</span>
                  <select value={gateMode} onChange={(e) => setGateMode(e.target.value)} className='rounded-lg border border-border bg-background px-2 py-1 text-[11px] outline-none focus:border-foreground'>
                    <option value='status'>Commit Status（PAT 即可）</option>
                    <option value='check_run'>Check Run 富摘要（需 GitHub App）</option>
                  </select>
                  <span className='text-[10px] text-muted-foreground'>{gateMode === 'check_run' ? '需配置下方 App ID / Installation ID / Private Key；失败时自动回退 Commit Status' : '兼容现有分支保护，通过 /statuses 回写 xingji/review'}</span>
                </div>
                <div className='grid grid-cols-1 gap-2 sm:grid-cols-2'>
                  <div>
                    <label className='mb-1 block text-[10.5px] text-muted-foreground'>GitHub App ID（Check Run 模式必填）</label>
                    <input value={githubAppId} onChange={(e) => { setGithubAppId(e.target.value.replace(/[^0-9]/g, '')); setGhInstallations([]); setGhRepos([]) }} inputMode='numeric' placeholder='例如 123456' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
                  </div>
                  <div>
                    <label className='mb-1 block text-[10.5px] text-muted-foreground'>Installation ID（安装到该仓库所在的 App 安装 ID）</label>
                    <input value={githubInstallationId} onChange={(e) => { setGithubInstallationId(e.target.value.replace(/[^0-9]/g, '')); setGhRepos([]) }} inputMode='numeric' placeholder='例如 987654' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
                  </div>
                  <div className='sm:col-span-2'>
                    <label className='mb-1 block text-[10.5px] text-muted-foreground'>GitHub App Private Key（PEM；App 需具备 Checks: Read & write、Pull requests: Read & write、Contents: Read、Commit statuses: Read & write）</label>
                    <textarea value={githubPrivateKey} onChange={(e) => { setGithubPrivateKey(e.target.value); setGhInstallations([]); setGhRepos([]) }} rows={3} placeholder='-----BEGIN RSA PRIVATE KEY-----&#10;...&#10;-----END RSA PRIVATE KEY-----' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 font-mono text-[11px] outline-none focus:border-foreground' />
                    <div className='mt-1 text-[10px] text-muted-foreground'>私钥仅用于换取 installation token，加密存储、不回显；不配置 App 时保持 Commit Status 模式即可。</div>
                  </div>
                </div>
                <div className='mt-2 flex flex-wrap items-center gap-2 rounded-lg border border-dashed border-border/70 bg-muted/20 p-2'>
                  <button
                    type='button'
                    disabled={ghBusy !== '' || !githubAppId.trim() || !githubPrivateKey.trim()}
                    onClick={() => void discoverInstallations()}
                    className='inline-flex items-center gap-1 rounded-lg border border-border bg-background px-2.5 py-1 text-[11px] font-medium hover:bg-muted disabled:opacity-40'
                  >
                    {ghBusy === 'installations' ? <Loader2 className='h-3 w-3 animate-spin' /> : <GitBranch className='h-3 w-3' />} 读取安装列表
                  </button>
                  {ghInstallations.length > 0 && (
                    <select
                      value={githubInstallationId}
                      onChange={(e) => { setGithubInstallationId(e.target.value); setGhRepos([]) }}
                      className='h-7 min-w-0 max-w-full rounded-lg border border-border bg-background px-2 text-[11px] outline-none focus:border-foreground'
                    >
                      <option value=''>选择安装账号 / 组织…</option>
                      {ghInstallations.map((it) => (
                        <option key={it.id} value={it.id}>
                          {it.account_login}（#{it.id} · {it.repository_selection === 'all' ? '全部仓库' : '部分仓库'}{it.suspended ? ' · 已挂起' : ''}）
                        </option>
                      ))}
                    </select>
                  )}
                  <button
                    type='button'
                    disabled={ghBusy !== '' || !githubAppId.trim() || !githubInstallationId.trim() || !githubPrivateKey.trim()}
                    onClick={() => void discoverRepos()}
                    className='inline-flex items-center gap-1 rounded-lg border border-border bg-background px-2.5 py-1 text-[11px] font-medium hover:bg-muted disabled:opacity-40'
                  >
                    {ghBusy === 'repos' ? <Loader2 className='h-3 w-3 animate-spin' /> : <RefreshCw className='h-3 w-3' />} 读取仓库
                  </button>
                  {ghRepos.length > 0 && (
                    <select
                      value={repo}
                      onChange={(e) => {
                        const full = e.target.value
                        setRepo(full)
                        if (!hookName.trim()) setHookName(`${full.split('/').pop() || '仓库'} 自动化`)
                      }}
                      className='h-7 min-w-0 max-w-full rounded-lg border border-border bg-background px-2 text-[11px] outline-none focus:border-foreground'
                    >
                      <option value=''>选择 App 可访问的仓库…</option>
                      {ghRepos.map((r) => (
                        <option key={r.id} value={r.full_name}>{r.full_name}{r.private ? ' · 私有' : ''} · {r.default_branch || 'main'}</option>
                      ))}
                    </select>
                  )}
                  <span className='w-full text-[10px] text-muted-foreground'>
                    先安装 GitHub App 到目标账号或组织，再读取安装列表与仓库，自动回填 Installation ID 和 owner/repo；也可以手动填写。
                  </span>
                </div>
              </div>
            )}
            <div className='mb-2 rounded-lg border border-border/70 bg-background/60 p-2.5'>
              <div className='flex flex-wrap items-center gap-x-4 gap-y-2'>
                <label className='inline-flex cursor-pointer items-center gap-1.5 text-[12px] font-medium'>
                  <input type='checkbox' checked={autoReview} onChange={(e) => setAutoReview(e.target.checked)} />
                  PR/MR 自动审查与质量门禁
                </label>
                <div className='flex items-center gap-1.5 text-[11px]'>
                  <span className='text-muted-foreground'>阻断阈值</span>
                  <select value={reviewBlockOn} onChange={(e) => setReviewBlockOn(e.target.value)} disabled={!autoReview} className='rounded-lg border border-border bg-background px-2 py-1 text-[11px] outline-none focus:border-foreground disabled:opacity-50'>
                    <option value='never'>从不阻断（只提示）</option>
                    <option value='critical'>critical 及以上</option>
                    <option value='high'>high 及以上（推荐）</option>
                    <option value='medium'>medium 及以上</option>
                    <option value='any'>任意问题</option>
                  </select>
                </div>
              </div>
              <div className='mt-1 text-[10.5px] text-muted-foreground'>开启后，PR/MR 打开或更新会自动拉取 diff，创建只读审查任务；按级别发布行级评论并在汇总评论中给出 PASS / WARN / BLOCK。支持 GitHub / GitLab；在项目根目录放 <code className='rounded bg-muted px-1'>.xingji/review.json</code> 可自定义审查规则和阻断阈值（{"{"}"rules":[...],"block_on":"high","max_findings":12{"}"}）。</div>
            </div>
            <div className='flex justify-end gap-2'>
              <button type='button' disabled={busy} onClick={() => setShowGitForm(false)} className='rounded-lg border border-border px-3 py-1.5 text-[12px]'>取消</button>
              <button type='button' disabled={busy || !repo.trim() || !selectedProject} onClick={() => void submitHook()} className='inline-flex items-center gap-1.5 rounded-lg bg-foreground px-3.5 py-1.5 text-[12px] font-medium text-background disabled:opacity-40'>
                {busy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <Plus className='h-3.5 w-3.5' />} 创建并生成地址
              </button>
            </div>
          </div>
        )}

        {hooks.length === 0 ? (
          <div className='rounded-lg border border-dashed border-border px-3 py-4 text-center text-[11.5px] text-muted-foreground'>还没有仓库自动化配置。先创建项目，再新建一个 Git Webhook。</div>
        ) : (
          <div className='space-y-2'>
            {hooks.map((h) => (
              <div key={h.id} className='rounded-xl border border-border/70 px-3 py-2.5'>
                <div className='flex items-start gap-2'>
                  <div className='min-w-0 flex-1'>
                    <div className='flex flex-wrap items-center gap-1.5'>
                      <b className='truncate text-[12.5px]'>{h.name}</b>
                      <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>{PROVIDER_LABELS[h.provider] || h.provider}</span>
                      <span className={`rounded px-1.5 py-0.5 text-[10px] ${h.enabled ? 'bg-emerald-500/10 text-emerald-700' : 'bg-muted text-muted-foreground'}`}>{h.enabled ? '已启用' : '已停用'}</span>
                      {h.auto_comment && <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>{h.token_set ? '自动回评' : '未填令牌'}</span>}
                      {h.auto_review && <span className='rounded bg-sky-500/10 px-1.5 py-0.5 text-[10px] text-sky-700'>自动审查 · {h.review_block_on || 'high'} 阻断</span>}
                      {h.auto_review && h.provider === 'github' && <span className='rounded bg-indigo-500/10 px-1.5 py-0.5 text-[10px] text-indigo-700'>{h.gate_mode === 'check_run' ? 'Check Run 门禁' : 'Commit Status 门禁'}</span>}
                      {h.team_name && <span className='rounded bg-violet-500/10 px-1.5 py-0.5 text-[10px] text-violet-700'>团队 · {h.team_name}</span>}
                      {!h.can_manage && <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>只读管理</span>}
                    </div>
                    <div className='mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10.5px] text-muted-foreground'>
                      <span>{h.repo}</span>
                      <span>标签 {h.trigger_label}</span>
                      <span>关键词 {h.trigger_mention}</span>
                      <span>{h.model} / {h.group}</span>
                      {h.creator_name && <span>创建者 {h.creator_name}</span>}
                    </div>
                    {verifyResults[h.id] && (
                      <div className={`mt-1.5 rounded-lg border px-2 py-1.5 text-[10.5px] leading-relaxed ${verifyResults[h.id].loading ? 'border-border bg-muted/30 text-muted-foreground' : verifyResults[h.id].ok ? 'border-emerald-500/40 bg-emerald-50 text-emerald-800' : 'border-red-300/60 bg-red-50 text-red-700'}`}>
                        {verifyResults[h.id].loading ? '正在检测仓库连接与权限…' : verifyResults[h.id].ok && verifyResults[h.id].data ? (
                          <>
                            连接正常 · {verifyResults[h.id].data.auth_mode === 'github_app' ? 'GitHub App' : verifyResults[h.id].data.auth_mode === 'pat' ? 'PAT' : '访问令牌'} · {verifyResults[h.id].data.can_push ? '可推送分支' : '无写权限'}{verifyResults[h.id].data.can_create_pr ? ' · 可创建 PR/MR' : ' · 不能创建 PR/MR'} · 审查{verifyResults[h.id].data.can_review ? '可用' : '不可用'}{verifyResults[h.id].data.provider === 'github' ? ` · Check Run ${verifyResults[h.id].data.can_check_run ? '可用' : '不可用'}` : ''}{verifyResults[h.id].data.default_branch ? ` · 默认分支 ${verifyResults[h.id].data.default_branch}` : ''}
                            {(verifyResults[h.id].data.warnings || []).length > 0 && (
                              <div className='mt-1 text-amber-700'>{(verifyResults[h.id].data.warnings || []).join('；')}</div>
                            )}
                          </>
                        ) : (verifyResults[h.id].message || '连接检测失败')}
                      </div>
                    )}
                    <div className='mt-1 flex items-center gap-1.5'>
                      <code className='min-w-0 flex-1 truncate rounded bg-muted/60 px-1.5 py-1 font-mono text-[10.5px]'>{h.webhook_url}</code>
                      <CopyButton text={h.webhook_url} label='复制地址' onDone={showToast} />
                      <button type='button' onClick={() => toggleSecret(`h${h.id}`)} className='rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted'>{visibleSecrets[`h${h.id}`] ? '隐藏密钥' : '查看密钥'}</button>
                      {visibleSecrets[`h${h.id}`] && <CopyButton text={h.secret} label='复制密钥' onDone={showToast} />}
                    </div>
                  </div>
                  {h.can_manage !== false && (
                    <div className='flex shrink-0 flex-col items-end gap-1'>
                      <button type='button' disabled={busy} onClick={() => void toggleHook(h)} className='rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted disabled:opacity-50'>{h.enabled ? '停用' : '启用'}</button>
                      <button type='button' disabled={verifyBusyId !== 0} onClick={() => void verifyHook(h)} className='rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted disabled:opacity-50'>{verifyBusyId === h.id ? '检测中…' : '检测连接'}</button>
                      <button type='button' disabled={busy} onClick={() => void rotateHook(h)} className='rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted disabled:opacity-50'>刷新密钥</button>
                      {deleteHookId === h.id ? (
                        <div className='flex gap-1'>
                          <button type='button' disabled={busy} onClick={() => void deleteHook(h.id)} className='rounded-lg bg-red-600 px-2 py-1 text-[10.5px] text-white disabled:opacity-50'>确认删除</button>
                          <button type='button' onClick={() => setDeleteHookId(null)} className='rounded-lg border border-border px-2 py-1 text-[10.5px]'>取消</button>
                        </div>
                      ) : (
                        <button type='button' aria-label='删除 Git 自动化' onClick={() => setDeleteHookId(h.id)} className='rounded-lg p-1 text-muted-foreground hover:bg-muted hover:text-red-600'><Trash2 className='h-3.5 w-3.5' /></button>
                      )}
                    </div>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}

        {events.length > 0 && (
          <div className='mt-2'>
            <div className='mb-1 text-[10.5px] font-medium text-muted-foreground'>最近 Webhook 记录</div>
            <div className='max-h-44 space-y-1 overflow-y-auto rounded-lg border border-border/60'>
              {events.map((ev) => (
                <div key={ev.id} className='flex items-start gap-2 border-b border-border/50 px-2.5 py-1.5 text-[10.5px] last:border-b-0'>
                  <span className={`shrink-0 rounded px-1.5 py-0.5 ${statusClass(ev.status)}`}>{statusText(ev.status)}</span>
                  <div className='min-w-0 flex-1'>
                    <div className='truncate'><b>#{ev.issue_number}</b> {ev.title || ev.event} <span className='text-muted-foreground'>· {ev.repo}</span></div>
                    <div className='truncate text-muted-foreground'>{ev.message || `${ev.event} ${ev.action}`}{ev.task_id ? ` · 任务 #${ev.task_id}` : ''}</div>
                  </div>
                  <span className='shrink-0 text-muted-foreground'>{fmtTime(ev.created_at)}</span>
                </div>
              ))}
            </div>
          </div>
        )}

        <div className='mt-3 rounded-xl border border-border/70 p-2.5'>
          <div className='mb-2 flex flex-wrap items-center gap-2'>
            <div className='min-w-0 flex-1'>
              <div className='text-[12px] font-semibold'>PR/MR 审查记录与质量门禁</div>
              <div className='text-[10.5px] text-muted-foreground'>PR 打开或更新时按仓库规则自动审查；也可以在这里手动选择仓库和编号触发一次只读审查。</div>
            </div>
            <button type='button' disabled={loading} onClick={() => void refresh()} className='inline-flex items-center gap-1 rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted disabled:opacity-50'><RefreshCw className={`h-3 w-3 ${loading ? 'animate-spin' : ''}`} /> 刷新</button>
          </div>
          <div className='mb-2 flex flex-wrap items-center gap-1.5'>
            <select value={reviewHookId} onChange={(e) => setReviewHookId(Number(e.target.value))} className='min-w-0 flex-1 rounded-lg border border-border bg-background px-2 py-1.5 text-[11px] outline-none focus:border-foreground sm:max-w-[220px]'>
              {hooks.length === 0 && <option value={0}>先创建仓库自动化</option>}
              {hooks.map((h) => <option key={h.id} value={h.id}>{h.name}（{h.repo}）</option>)}
            </select>
            <input value={reviewNumber} onChange={(e) => setReviewNumber(e.target.value.replace(/[^0-9]/g, ''))} placeholder='PR/MR 编号' inputMode='numeric' className='w-28 rounded-lg border border-border bg-background px-2 py-1.5 text-[11px] outline-none focus:border-foreground' />
            <button type='button' disabled={reviewBusy || !reviewHookId || !reviewNumber} onClick={() => void triggerReview()} className='inline-flex items-center gap-1 rounded-lg bg-foreground px-2.5 py-1.5 text-[11px] font-medium text-background disabled:opacity-40'>
              {reviewBusy ? <Loader2 className='h-3 w-3 animate-spin' /> : <GitBranch className='h-3 w-3' />} 手动触发审查
            </button>
          </div>
          {reviews.length === 0 ? (
            <div className='rounded-lg border border-dashed border-border px-3 py-3 text-center text-[11px] text-muted-foreground'>还没有 PR 审查记录。开启自动审查后，新提交的 PR/MR 会出现在这里；也可以先手动触发一次验证。</div>
          ) : (
            <div className='max-h-72 space-y-1.5 overflow-y-auto'>
              {reviews.map((rv) => {
                const verdictCls = rv.verdict === 'block' ? 'bg-red-500/10 text-red-700' : rv.verdict === 'pass' ? 'bg-emerald-500/10 text-emerald-700' : 'bg-amber-500/10 text-amber-700'
                const statusLabel = rv.status === 'done' ? (rv.verdict === 'block' ? '阻断' : rv.verdict === 'pass' ? '通过' : '有建议') : rv.status === 'failed' ? '失败' : rv.status === 'queued' ? '排队中' : rv.status === 'running' ? '审查中' : rv.status
                const open = expandedReviewId === rv.id
                const total = rv.findings?.length || 0
                return (
                  <div key={rv.id} className='rounded-lg border border-border/60 px-2.5 py-2 text-[11px]'>
                    <button type='button' onClick={() => setExpandedReviewId(open ? null : rv.id)} className='flex w-full items-start gap-2 text-left'>
                      <span className={`shrink-0 rounded px-1.5 py-0.5 text-[10px] font-medium ${verdictCls}`}>{statusLabel}</span>
                      <div className='min-w-0 flex-1'>
                        <div className='truncate'><b>#{rv.number}</b> {rv.title || `${rv.repo} PR/MR`} <span className='text-muted-foreground'>· {rv.repo} · {fmtTime(rv.created_at)}</span></div>
                        <div className='truncate text-muted-foreground'>
                          {rv.status === 'done' ? `共 ${total} 条发现（严重 ${rv.counts?.critical || 0} / 高 ${rv.counts?.high || 0} / 中 ${rv.counts?.medium || 0} / 低 ${rv.counts?.low || 0}）` : rv.summary || '等待审查结果…'}
                          {rv.status === 'done' ? (rv.posted ? ' · 已回评' : rv.post_error ? ` · ${rv.post_error}` : '') : ''}
                          {rv.fix_pushed ? ` · 修复分支已推送 ${rv.fix_remote_ref || ''}` : ''}
                        </div>
                      </div>
                      <span className='shrink-0 text-[10px] text-muted-foreground'>{open ? '收起' : '展开'}</span>
                    </button>
                    {open && (
                      <div className='mt-2 space-y-1.5 border-t border-border/50 pt-2'>
                        {rv.summary && <div className='whitespace-pre-wrap text-[11px] leading-relaxed'>{rv.summary}</div>}
                        <div className='flex flex-wrap gap-x-3 gap-y-0.5 text-[10px] text-muted-foreground'>
                          <span>阻断阈值：{rv.block_on || 'high'}</span>
                          <span>规则来源：{rv.rule_source || 'default'}</span>
                          {rv.diff_stats && <span>新增 {rv.diff_stats.additions || 0} 行 / 删除 {rv.diff_stats.deletions || 0} 行{rv.diff_stats.truncated ? '（已截断）' : ''}</span>}
                          {rv.task_id > 0 && <span>任务 #{rv.task_id}</span>}
                          {rv.status === 'done' && <span>回评：{rv.posted ? '已发布' : (rv.post_error || '未发布')}</span>}
                          {rv.status === 'done' && (
                            <span className={rv.gate_posted ? 'text-emerald-700' : 'text-amber-700'}>
                              提交状态：{rv.gate_posted ? `${rv.gate_context || 'xingji/review'} · ${rv.gate_state || 'success'}` : (rv.gate_error || '未回写')}
                            </span>
                          )}
                        </div>
                        {rv.status === 'done' && (rv.verdict !== 'pass' || (rv.findings || []).length > 0) && (
                          <div className='flex flex-wrap items-center gap-2'>
                            {rv.fix_task_id ? (
                              <span className='rounded-md border border-border/70 px-2 py-1 text-[10.5px] text-muted-foreground'>
                                修复任务 #{rv.fix_task_id}{rv.fix_task_status ? ` · ${rv.fix_task_status === 'done' ? '已完成' : rv.fix_task_status === 'failed' ? '失败' : rv.fix_task_status === 'running' ? '运行中' : '排队中'}` : ''}
                                {rv.fix_branch ? ` · 分支 ${rv.fix_branch}` : ''}
                              </span>
                            ) : null}
                            <button
                              type='button'
                              disabled={fixingReviewId === rv.id || pushingReviewId === rv.id}
                              onClick={() => void fixReview(rv)}
                              className='inline-flex items-center gap-1 rounded-lg border border-border/80 px-2.5 py-1 text-[11px] font-medium hover:bg-muted disabled:opacity-50'
                            >
                              {fixingReviewId === rv.id ? <Loader2 className='h-3 w-3 animate-spin' /> : <GitBranch className='h-3 w-3' />}
                              {fixingReviewId === rv.id ? '正在创建…' : rv.fix_task_id ? '查看/重试修复任务' : '创建修复分支任务'}
                            </button>
                            {(rv.fix_task_id || 0) > 0 && rv.fix_remote_ref && !rv.fix_pushed && (
                              <button
                                type='button'
                                disabled={rv.fix_task_status !== 'done' || pushingReviewId === rv.id || fixingReviewId === rv.id}
                                onClick={() => void pushReviewFix(rv)}
                                title={rv.fix_task_status !== 'done' ? '等待修复任务完成后再推送' : `推送到 ${rv.fix_remote_ref} 并回评`}
                                className='inline-flex items-center gap-1 rounded-lg border border-sky-500/50 bg-sky-500/10 px-2.5 py-1 text-[11px] font-medium text-sky-700 hover:bg-sky-500/20 disabled:opacity-40'
                              >
                                {pushingReviewId === rv.id ? <Loader2 className='h-3 w-3 animate-spin' /> : <Send className='h-3 w-3' />}
                                {pushingReviewId === rv.id ? '正在推送…' : `推送修复分支到 ${rv.fix_remote_ref} 并回评`}
                              </button>
                            )}
                            {rv.fix_pushed && (
                              <span className='rounded-md bg-emerald-500/10 px-2 py-1 text-[10.5px] text-emerald-700'>已推送至 {rv.fix_remote_ref} · 提交 {String(rv.fix_commit || '').slice(0, 12)}</span>
                            )}
                            {(rv.fix_task_id || 0) > 0 && rv.fix_remote_ref && !rv.fix_pushed && rv.fix_task_status === 'done' && (
                              <label className='flex items-center gap-1 text-[10.5px] text-muted-foreground'>
                                <input type='checkbox' checked={retriggerAfterPush} onChange={(e) => setRetriggerAfterPush(e.target.checked)} /> 推送后重新触发审查
                              </label>
                            )}
                            {rv.fix_push_error && !rv.fix_pushed && <span className='text-[10.5px] text-red-600'>{rv.fix_push_error}</span>}
                            <span className='text-[10px] text-muted-foreground'>
                              {rv.fix_remote_ref ? `修复任务已从远端 PR/MR 源分支 ${rv.fix_remote_ref} 拉取；完成后可一键推送并回评，或在「项目工作区 → 分支与合并」本地合并` : '将审查发现注入项目独立分支任务，修复后回到「项目工作区 → 分支与合并」检查并合并'}
                            </span>
                          </div>
                        )}
                        {(rv.findings || []).map((f, idx) => (
                          <div key={idx} className='rounded-md bg-muted/40 px-2 py-1.5'>
                            <div className='flex flex-wrap items-center gap-1.5'>
                              <span className={`rounded px-1 py-0.5 text-[9.5px] font-medium ${f.severity === 'critical' || f.severity === 'high' ? 'bg-red-500/10 text-red-700' : f.severity === 'medium' ? 'bg-amber-500/10 text-amber-700' : 'bg-muted text-muted-foreground'}`}>{f.severity}</span>
                              <b className='text-[11px]'>{f.title}</b>
                              {f.path && <code className='rounded bg-background px-1 py-0.5 text-[9.5px]'>{f.path}{f.line > 0 ? `:${f.line}` : ''}</code>}
                              {f.inline && <span className='rounded bg-sky-500/10 px-1 py-0.5 text-[9.5px] text-sky-700'>行级评论</span>}
                            </div>
                            {f.body && <div className='mt-1 whitespace-pre-wrap text-[10.5px] leading-relaxed text-muted-foreground'>{f.body}</div>}
                            {f.rule && <div className='mt-0.5 text-[9.5px] text-muted-foreground'>规则：{f.rule}</div>}
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </section>

      {/* 出站 Webhook */}
      <section className='rounded-xl border border-border/70 p-3'>
        <div className='mb-2 flex items-center gap-2'>
          <span className='flex h-7 w-7 items-center justify-center rounded-lg bg-muted'><Webhook className='h-3.5 w-3.5' /></span>
          <div className='min-w-0 flex-1'>
            <div className='text-[12.5px] font-semibold'>任务通知 Webhook</div>
            <div className='text-[10.5px] text-muted-foreground'>任务完成、失败、停止或等待审批时，向你的地址发送带签名的 JSON 回调</div>
          </div>
          <button type='button' onClick={() => setShowWebhookForm((v) => !v)} className='inline-flex shrink-0 items-center gap-1 rounded-lg border border-border px-2.5 py-1.5 text-[11px] font-medium hover:bg-muted'>
            <Plus className='h-3.5 w-3.5' /> 新建
          </button>
        </div>

        {createdWebhook && (
          <div className='mb-2 rounded-lg border border-emerald-500/25 bg-emerald-500/5 p-2.5 text-[11px]'>
            <div className='mb-1 flex items-center justify-between gap-2'>
              <b>「{createdWebhook.name}」已创建</b>
              <button type='button' onClick={() => setCreatedWebhook(null)} className='text-muted-foreground hover:text-foreground'>关闭</button>
            </div>
            <div className='flex items-center gap-2'>
              <span className='w-16 shrink-0 text-muted-foreground'>签名密钥</span>
              <code className='min-w-0 flex-1 break-all rounded bg-background px-1.5 py-1 font-mono text-[10.5px]'>{createdWebhook.secret}</code>
              <CopyButton text={createdWebhook.secret} onDone={showToast} />
            </div>
            <div className='mt-1 text-[10.5px] text-muted-foreground'>请求头包含 X-XJ-Event、X-XJ-Delivery、X-XJ-Signature: sha256=HMAC_SHA256(密钥, 原始请求体)。</div>
          </div>
        )}

        {showWebhookForm && (
          <div className='mb-2 rounded-xl border border-border/80 bg-muted/25 p-3'>
            <div className='mb-2 grid grid-cols-1 gap-2 sm:grid-cols-2'>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>名称</label>
                <input value={whName} onChange={(e) => setWhName(e.target.value)} maxLength={80} className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
              <div>
                <label className='mb-1 block text-[10.5px] text-muted-foreground'>签名密钥（可选，留空自动生成）</label>
                <input value={whSecret} onChange={(e) => setWhSecret(e.target.value)} placeholder='留空自动生成 whsec_…' autoComplete='off' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
              </div>
            </div>
            <div className='mb-2'>
              <label className='mb-1 block text-[10.5px] text-muted-foreground'>回调地址（http/https）</label>
              <input value={whUrl} onChange={(e) => setWhUrl(e.target.value)} placeholder='https://example.com/webhooks/xingji' className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] outline-none focus:border-foreground' />
            </div>
            <div className='mb-2'>
              <div className='mb-1 text-[10.5px] text-muted-foreground'>触发事件</div>
              <div className='flex flex-wrap gap-x-3 gap-y-1'>
                {EVENT_OPTIONS.map((e) => (
                  <label key={e.id} className='inline-flex cursor-pointer items-center gap-1 text-[11.5px]'>
                    <input type='checkbox' checked={whEvents.includes(e.id)} onChange={(ev) => setWhEvents((prev) => ev.target.checked ? [...new Set([...prev, e.id])] : prev.filter((x) => x !== e.id))} />
                    {e.label}
                  </label>
                ))}
              </div>
            </div>
            <div className='flex justify-end gap-2'>
              <button type='button' disabled={busy} onClick={() => setShowWebhookForm(false)} className='rounded-lg border border-border px-3 py-1.5 text-[12px]'>取消</button>
              <button type='button' disabled={busy || !whUrl.trim()} onClick={() => void submitWebhook()} className='inline-flex items-center gap-1.5 rounded-lg bg-foreground px-3.5 py-1.5 text-[12px] font-medium text-background disabled:opacity-40'>
                {busy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <Plus className='h-3.5 w-3.5' />} 创建回调
              </button>
            </div>
          </div>
        )}

        {webhooks.length === 0 ? (
          <div className='rounded-lg border border-dashed border-border px-3 py-3 text-center text-[11.5px] text-muted-foreground'>还没有通知 Webhook。</div>
        ) : (
          <div className='space-y-2'>
            {webhooks.map((w) => (
              <div key={w.id} className='rounded-xl border border-border/70 px-3 py-2.5'>
                <div className='flex items-start gap-2'>
                  <div className='min-w-0 flex-1'>
                    <div className='flex flex-wrap items-center gap-1.5'>
                      <b className='truncate text-[12.5px]'>{w.name}</b>
                      <span className={`rounded px-1.5 py-0.5 text-[10px] ${w.enabled ? 'bg-emerald-500/10 text-emerald-700' : 'bg-muted text-muted-foreground'}`}>{w.enabled ? '已启用' : '已停用'}</span>
                    </div>
                    <div className='mt-0.5 truncate font-mono text-[10.5px] text-muted-foreground'>{w.url}</div>
                    <div className='mt-0.5 text-[10.5px] text-muted-foreground'>{w.events.split(',').filter(Boolean).map((e) => EVENT_OPTIONS.find((o) => o.id === e)?.label || e).join(' · ')}</div>
                  </div>
                  <div className='flex shrink-0 flex-wrap justify-end gap-1'>
                    <button type='button' disabled={busy} onClick={() => void testWebhook(w)} className='inline-flex items-center gap-1 rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted disabled:opacity-50'><Send className='h-3 w-3' /> 测试</button>
                    <button type='button' disabled={busy} onClick={() => void toggleWebhook(w)} className='rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted disabled:opacity-50'>{w.enabled ? '停用' : '启用'}</button>
                    <button type='button' disabled={busy} onClick={() => void rotateWebhook(w)} className='rounded-lg border border-border px-2 py-1 text-[10.5px] hover:bg-muted disabled:opacity-50'>刷新密钥</button>
                    {deleteWebhookId === w.id ? (
                      <span className='inline-flex gap-1'>
                        <button type='button' disabled={busy} onClick={() => void deleteWebhook(w.id)} className='rounded-lg bg-red-600 px-2 py-1 text-[10.5px] text-white disabled:opacity-50'>确认删除</button>
                        <button type='button' onClick={() => setDeleteWebhookId(null)} className='rounded-lg border border-border px-2 py-1 text-[10.5px]'>取消</button>
                      </span>
                    ) : (
                      <button type='button' aria-label='删除 Webhook' onClick={() => setDeleteWebhookId(w.id)} className='rounded-lg p-1 text-muted-foreground hover:bg-muted hover:text-red-600'><Trash2 className='h-3.5 w-3.5' /></button>
                    )}
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}

        {deliveries.length > 0 && (
          <div className='mt-2'>
            <div className='mb-1 text-[10.5px] font-medium text-muted-foreground'>最近投递记录</div>
            <div className='max-h-40 space-y-1 overflow-y-auto rounded-lg border border-border/60'>
              {deliveries.map((d) => (
                <div key={d.id} className='flex items-start gap-2 border-b border-border/50 px-2.5 py-1.5 text-[10.5px] last:border-b-0'>
                  <span className={`shrink-0 rounded px-1.5 py-0.5 ${statusClass(d.status)}`}>{statusText(d.status)}</span>
                  <div className='min-w-0 flex-1'>
                    <div className='truncate'><b>{d.event}</b> {d.task_id ? `· 任务 #${d.task_id}` : ''} <span className='text-muted-foreground'>· 尝试 ${d.attempts} 次{d.response_code ? ` · HTTP ${d.response_code}` : ''}</span></div>
                    {(d.error || d.response_body) && <div className='truncate text-muted-foreground'>{d.error || d.response_body}</div>}
                  </div>
                  <span className='shrink-0 text-muted-foreground'>{fmtTime(d.created_at)}</span>
                </div>
              ))}
            </div>
          </div>
        )}
      </section>
    </div>
  )
}