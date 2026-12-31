import {
  Brain,
  Check,
  ChevronDown,
  Code2,
  Command,
  Folder,
  GitBranch,
  Globe,
  KeyRound,
  ListOrdered,
  Loader2,
  LogIn,
  Paperclip,
  PenLine,
  Send,
  Settings2,
  Square,
  Wallet,
  X,
  Zap,
} from 'lucide-react'
import { Link, useSearch } from '@tanstack/react-router'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'

import { LoadingState } from '@/components/loading-state'
import { RouterLink } from '@/components/router-link'
import { WorkspaceShell, AstraMark } from '@/components/layout/workspace-shell'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ConfirmHost } from '@/components/ui/confirm-host'
import { cn } from '@/lib/utils'
import { copyToClipboard } from '@/lib/copy-to-clipboard'
import { useAuthStore } from '@/stores/auth-store'

import { getFreshAuthHeaders } from '@/lib/api'
import { getAstraSiteContent,type AstraSiteContent } from '@/lib/astra-site-content'
import { ATTACHMENT_ACCEPT, readAttachment } from './attachments'
import { AGENT_MODE_LABEL, AGENT_MODE_OPTIONS, AgentTaskSheet, agentJson, downloadAgentArtifactFile, previewAgentTask, startAgentTask, stopAgentTask,type AgentPreview,type AgentPromptTemplate,type AgentTask } from './agent'
import { MemoryPanel, useMemories } from './memory'
import { selectRelevantMemories } from './memory-select'
import { AgentPromptsPanel, expandSlashInput, filterSlashTemplates, slashQueryOf, useAgentPrompts } from './prompts'
import { AgentSkillsPanel, useAgentSkills } from './skills'
import {
  compactMessages,
  ContextSummaryCard,
  contextCutoffIndex,
  filterSystemCommands,
  forkConversation,
  formatTokenCount,
  localCompactSummary,
  parseSystemCommand,
  rewindConversation,
  rewindLastTurn,
  summarySavings,
  SystemCommandsHelp,type SystemCommand
} from './threads'
import { loadActive, loadConversations, loadDefaultTier, loadGuestImportSeen, normalizeConversations, saveActive, saveConversations, saveGuestImportSeen } from './storage'
import { estimateSendCost, orderedCandidates,type ChatScenario } from './scenarios'
import { loadChatPresets, removeChatPreset, upsertChatPreset,type ChatPreset } from './presets'
import { AgentProjectModal, useAgentProjects } from './projects'
import { ProviderSettingsModal } from './provider-settings'
import { getProviderConfig, providerReady, providerToTierData, selectProviderModel, type ProviderConfig } from './provider'
import { ZCodeChatSidebar } from './zcode-chat-sidebar'
import { ZCodeCommandPalette } from './zcode-command-palette'
import { streamChat } from './stream'
import { deleteRemoteConversation, fetchRemoteConversations, importRemoteConversations, saveRemoteConversation } from './sync'
import { activeTaskOptionLabels, agentTaskOptionsFromConversation } from './task-options'
import { buildTierData, type TierData, type TierModel } from './tiers'
import type { Attachment, Conversation, Reply, Turn, Usage } from './types'
import { type AgentAccessMode, readAccessMode, uid, quotaToCNY, fmtCost, deriveAgentTitle, looksLikeAgentTask, createConversation, type ChatMsg, webSearchContext, buildMessages, initScope } from './chat-utils'
import { ModelQuickPicker, ToggleChip, ModelAccessSwitch, ModelPicker, TierBar, ComparePicker, TurnView } from './chat-parts'

// 纯函数工具已拆到 chat-utils.ts


export function AstraChatPage() {
  const user = useAuthStore((s) => s.auth.user)
  const accessToken = useAuthStore((s) => s.auth.accessToken)
  const isLoggedIn = Boolean(user && accessToken)
  const scope = isLoggedIn && user ? `u${user.id}` : 'guest'

  const [siteTierData, setSiteTierData] = useState<TierData | null>(null)
  const [accessMode, setAccessModeState] = useState<AgentAccessMode>(() => readAccessMode(scope))
  const [provider, setProvider] = useState<ProviderConfig | null>(null)
  const [providerOpen, setProviderOpen] = useState(false)
  const [dataError, setDataError] = useState('')
  const [loadedScope, setLoadedScope] = useState(scope)
  const [init] = useState(() => initScope(scope))
  const [convs, setConvs] = useState<Conversation[]>(init.convs)
  const [activeId, setActiveId] = useState<string>(init.activeId)
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [folderFilter, setFolderFilter] = useState('')
  const [menuId, setMenuId] = useState<string | null>(null)
  type SidebarDialog =
    | { kind: 'rename' | 'folder' | 'delete'; conv: Conversation }
    | { kind: 'confirm'; title: string; description: string; confirmLabel: string; onConfirm: () => void }
  const [sidebarDialog, setSidebarDialog] = useState<SidebarDialog | null>(null)
  const [commandOpen, setCommandOpen] = useState(false)
  const [dialogValue, setDialogValue] = useState('')
  const [comparePickerOpen, setComparePickerOpen] = useState(false)
  const [advOpen, setAdvOpen] = useState(false)
  const [mobileToolsOpen, setMobileToolsOpen] = useState(false)
  const [compactBusy, setCompactBusy] = useState(false)
  useEffect(() => {
    setAdvOpen(false)
    setMobileToolsOpen(false)
  }, [activeId])
  const [compactProgress, setCompactProgress] = useState('')
  const [commandHelpOpen, setCommandHelpOpen] = useState(false)
  const [input, setInput] = useState('')
  const [chatPresets, setChatPresets] = useState<ChatPreset[]>(() => loadChatPresets())
  const [atts, setAtts] = useState<Attachment[]>([])
  const [attBusy, setAttBusy] = useState(false)
  const [toast, setToast] = useState('')
  const [streamingCount, setStreamingCount] = useState(0)
  // ZCode 参照：v4/ConversationQueuePanel —— 运行中继续发送先进入队列，当前回答结束后自动发出。
  const [pendingQueue, setPendingQueue] = useState<Array<{ id: string; text: string; atts: Attachment[] }>>([])
  const [autoSendQueued, setAutoSendQueued] = useState(false)
  const handleSendRef = useRef<() => void>(() => {})
  const [cloudReady, setCloudReady] = useState(!isLoggedIn)
  const [importPrompt, setImportPrompt] = useState<{ convs: Conversation[]; activeId: string } | null>(null)
  const [importBusy, setImportBusy] = useState(false)
  const [site, setSite] = useState<AstraSiteContent | null>(null)
  const [announceDismissed, setAnnounceDismissed] = useState(false)
  const [changelogOpen, setChangelogOpen] = useState(false)

  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const scrollRef = useRef<HTMLDivElement | null>(null)
  const stopMap = useRef<Map<string, () => void>>(new Map())
  const memoriesRef = useRef<string[]>([])
  const toastTimer = useRef<number | null>(null)
  const scopeRef = useRef(scope)
  scopeRef.current = scope
  useEffect(() => {
    setAccessModeState(readAccessMode(scope))
  }, [scope])
  const providerTierData = useMemo(() => providerToTierData(provider), [provider])
  const tierData = useMemo<TierData | null>(
    () => (accessMode === 'site' ? siteTierData : providerTierData),
    [accessMode, siteTierData, providerTierData]
  )
  const selectAccessMode = useCallback(
    (mode: AgentAccessMode) => {
      setAccessModeState(mode)
      try {
        window.localStorage.setItem(`astra_agent_access_mode_${scope}`, mode)
      } catch {
        // ignore storage failures
      }
    },
    [scope]
  )
  const syncedRef = useRef<Map<string, string>>(new Map())
  const modelParamAppliedRef = useRef(false)

  const showToast = useCallback((msg: string) => {
    setToast(msg)
    if (toastTimer.current) window.clearTimeout(toastTimer.current)
    toastTimer.current = window.setTimeout(() => setToast(''), 2600)
  }, [])

  // ---- 主聊天内置 Agent：预览、后台任务、产物下载（不轮询整张任务列表，只在对话卡片内跟踪当前任务）
  const [agentPending, setAgentPending] = useState<{
    convId: string
    turnId: string
    prompt: string
    title: string
    model: string
    group: string
    accessMode: AgentAccessMode
    projectId: number
    preview: AgentPreview
    userText: string
    attachments: Attachment[]
    goalMode: boolean
    goal: string
    acceptance: string
    networkAllowlist: string[]
  } | null>(null)
  const [agentPreviewing, setAgentPreviewing] = useState(false)
  const [agentSubmitting, setAgentSubmitting] = useState(false)
  const [agentTaskState, setAgentTaskState] = useState<Record<number, { status: string; title: string }>>({})
  const [agentQueue, setAgentQueue] = useState<Array<{ id: number; title: string; status: string; model?: string; step_count?: number; max_steps?: number; created_at?: number }>>([])
  const [queueBusyId, setQueueBusyId] = useState<number | null>(null)

  const memory = useMemories(isLoggedIn, showToast)
  const agentSkills = useAgentSkills(isLoggedIn, showToast)
  const agentPrompts = useAgentPrompts(isLoggedIn, showToast)
  const agentProjects = useAgentProjects(isLoggedIn, showToast)
  const promptTemplates = agentPrompts.items
  const composerInputRef = useRef<HTMLTextAreaElement | null>(null)
  const [slashDismissed, setSlashDismissed] = useState(false)
  const [slashIndex, setSlashIndex] = useState(0)
  const slashQueryText = useMemo(() => slashQueryOf(input), [input])
  const slashSystemMatches = useMemo(
    () => (slashQueryText == null ? [] : filterSystemCommands(slashQueryText)),
    [slashQueryText]
  )
  const slashPromptMatches = useMemo(
    () => (slashQueryText == null ? [] : filterSlashTemplates(slashQueryText, promptTemplates)),
    [slashQueryText, promptTemplates]
  )
  const slashEntries = useMemo<
    Array<{ kind: 'system'; command: SystemCommand } | { kind: 'prompt'; template: AgentPromptTemplate }>
  >(
    () => [
      ...slashSystemMatches.map((command) => ({ kind: 'system' as const, command })),
      ...slashPromptMatches.map((template) => ({ kind: 'prompt' as const, template })),
    ],
    [slashSystemMatches, slashPromptMatches]
  )
  const slashMenuOpen = slashQueryText != null && !slashDismissed && slashEntries.length > 0
  useEffect(() => {
    setSlashIndex(0)
  }, [slashQueryText, slashEntries.length])
  const chooseSlashEntry = useCallback(
    (entry?: { kind: 'system'; command: SystemCommand } | { kind: 'prompt'; template: AgentPromptTemplate }) => {
      if (!entry) return
      const name = entry.kind === 'system' ? entry.command.name : entry.template.name
      const next = `/${name} `
      setInput(next)
      setSlashDismissed(true)
      window.requestAnimationFrame(() => {
        const el = composerInputRef.current
        if (el) {
          el.focus()
          el.setSelectionRange(next.length, next.length)
        }
      })
    },
    []
  )

  // ---- 模型价格数据
  useEffect(() => {
    memoriesRef.current = memory.memories.map((m) => m.content)
  }, [memory.memories])

  const loadTiers = useCallback(() => {
    setDataError('')
    if (!isLoggedIn) {
      setProvider(null)
      setSiteTierData(null)
      return
    }
    void buildTierData()
      .then((sd) => {
        setSiteTierData(sd)
      })
      .catch((e: unknown) => {
        setSiteTierData(null)
        setDataError((e as Error)?.message || '加载站内模型失败')
      })
    void getProviderConfig()
      .then((r) => {
        if (r.ok && r.data) setProvider(r.data)
        else setProvider(null)
      })
      .catch(() => setProvider(null))
  }, [isLoggedIn])

  useEffect(() => {
    loadTiers()
  }, [loadTiers])

  const hasProvider = providerReady(provider)
  const hasSiteModels = Boolean(siteTierData && siteTierData.all.length > 0)
  const accessReady = accessMode === 'site' ? hasSiteModels : hasProvider

  useEffect(() => {
    let alive = true
    getAstraSiteContent().then((c) => {
      if (!alive) return
      setSite(c)
      if (c.seoTitle) document.title = c.seoTitle
      if (c.seoDesc) {
        let meta = document.querySelector('meta[name="description"]')
        if (!meta) {
          meta = document.createElement('meta')
          meta.setAttribute('name', 'description')
          document.head.appendChild(meta)
        }
        meta.setAttribute('content', c.seoDesc)
      }
    }).catch(() => {})
    return () => {
      alive = false
    }
  }, [])

  // 左侧会话状态与 Agent 队列：轮询活跃任务，支持同用户多任务并行时在侧栏统一查看、跳转与停止。
  useEffect(() => {
    if (!isLoggedIn) {
      setAgentTaskState({})
      setAgentQueue([])
      return
    }
    let alive = true
    let timer: number | null = null
    const load = async () => {
      if (timer) {
        window.clearTimeout(timer)
        timer = null
      }
      const r = await agentJson<{ tasks: AgentTask[] }>('/api/astra/agent/tasks')
      if (!alive) return
      if (r.ok && r.data) {
        const next: Record<number, { status: string; title: string }> = {}
        const active: Array<{ id: number; title: string; status: string; model?: string; step_count?: number; max_steps?: number; created_at?: number }> = []
        for (const t of r.data.tasks || []) {
          if (t.status === 'running' || t.status === 'queued' || t.status === 'waiting_approval') {
            next[t.id] = { status: t.status, title: t.title || '' }
            active.push({
              id: t.id,
              title: t.title || `任务 #${t.id}`,
              status: t.status,
              model: t.model,
              step_count: t.step_count,
              max_steps: t.max_steps,
              created_at: t.created_at,
            })
          }
        }
        const rank: Record<string, number> = { waiting_approval: 0, running: 1, queued: 2 }
        active.sort((a, b) => (rank[a.status] ?? 9) - (rank[b.status] ?? 9) || (a.created_at || 0) - (b.created_at || 0))
        setAgentTaskState(next)
        setAgentQueue(active)
      }
      if (alive) timer = window.setTimeout(load, 8000)
    }
    const onQueueChanged = () => {
      if (alive) void load()
    }
    window.addEventListener('astra-agent-queue-changed', onQueueChanged)
    void load()
    return () => {
      alive = false
      window.removeEventListener('astra-agent-queue-changed', onQueueChanged)
      if (timer) window.clearTimeout(timer)
    }
  }, [isLoggedIn])

  const stopQueueTask = useCallback(
    async (taskId: number) => {
      if (queueBusyId !== null) return
      setQueueBusyId(taskId)
      const r = await stopAgentTask(taskId)
      setQueueBusyId(null)
      if (r.ok) {
        setAgentQueue((prev) => prev.filter((t) => t.id !== taskId))
        setAgentTaskState((prev) => {
          const next = { ...prev }
          delete next[taskId]
          return next
        })
        showToast('已停止该 Agent 任务')
      } else {
        showToast(r.message || '停止任务失败，请重试')
      }
    },
    [queueBusyId, showToast]
  )

  const applyRemote = useCallback((remote: Conversation[], scopeKey: string, preferredActive?: string) => {
    const sorted = [...normalizeConversations(remote)].sort((a, b) => Number(Boolean(b.pinned)) - Number(Boolean(a.pinned)) || b.updatedAt - a.updatedAt)
    const next = sorted.length ? sorted : [createConversation(loadDefaultTier())]
    syncedRef.current = new Map(sorted.map((c) => [c.id, JSON.stringify(c)]))
    setLoadedScope(scopeKey)
    setConvs(next)
    const saved = loadActive(scopeKey)
    const pick =
      preferredActive && next.some((c) => c.id === preferredActive)
        ? preferredActive
        : saved && next.some((c) => c.id === saved)
          ? saved
          : next[0].id
    setActiveId(pick)
    setCloudReady(true)
  }, [])

  // ---- 登录/退出后切换本地会话空间；登录用户从云端加载
  useEffect(() => {
    const local = initScope(scope)
    setLoadedScope(scope)
    setConvs(local.convs)
    setActiveId(local.activeId)
    setSidebarOpen(false)
    setMenuId(null)
    stopMap.current.clear()
    setStreamingCount(0)
    syncedRef.current.clear()
    setImportPrompt(null)
    if (!isLoggedIn) {
      setCloudReady(true)
      return
    }
    setCloudReady(false)
    let cancelled = false
    const still = () => !cancelled && scopeRef.current === scope

    // 游客登录（包含登录页跳转回来后的首次加载）：询问导入本地游客对话（默认只导入当前会话）
    const seenGuestIds = loadGuestImportSeen(scope)
    const guestConvs = scope !== 'guest'
      ? loadConversations('guest').filter((c) => c.turns.length > 0 && !seenGuestIds.has(c.id))
      : []
    if (guestConvs.length) {
      const guestActive = loadActive('guest')
      const current = guestConvs.find((c) => c.id === guestActive) || guestConvs[0]
      setImportPrompt({ convs: guestConvs, activeId: current.id })
      return () => {
        cancelled = true
      }
    }

    ;(async () => {
      const remote = await fetchRemoteConversations()
      if (!still()) return
      if (remote === null) {
        setCloudReady(true)
        showToast('云端同步暂不可用，当前使用本地记录')
        return
      }
      if (remote.length === 0) {
        const localHasTurns = local.convs.filter((c) => c.turns.length > 0)
        if (localHasTurns.length) {
          const ok = await importRemoteConversations(localHasTurns)
          if (!still()) return
          if (ok) syncedRef.current = new Map(localHasTurns.map((c) => [c.id, JSON.stringify(c)]))
        }
        if (!still()) return
        setCloudReady(true)
        return
      }
      applyRemote(remote, scope, local.activeId)
    })()

    return () => {
      cancelled = true
    }
  }, [scope, isLoggedIn, showToast, applyRemote])

  const finishGuestImport = async (mode: 'current' | 'all' | 'none') => {
    const p = importPrompt
    if (!p || importBusy) return
    setImportBusy(true)
    setCloudReady(false)
    const selected = mode === 'all' ? p.convs : mode === 'current' ? p.convs.filter((c) => c.id === p.activeId) : []
    let ok = true
    if (selected.length) ok = await importRemoteConversations(selected)
    if (!ok) {
      setImportBusy(false)
      setImportPrompt(null)
      showToast('导入失败，游客对话已保留在本地')
      const remote = await fetchRemoteConversations()
      if (remote) applyRemote(remote, scope)
      else setCloudReady(true)
      return
    }
    if (selected.length) {
      const ids = new Set(selected.map((c) => c.id))
      saveConversations('guest', loadConversations('guest').filter((c) => !ids.has(c.id)))
    }
    const seen = loadGuestImportSeen(scope)
    for (const c of p.convs) seen.add(c.id)
    saveGuestImportSeen(scope, seen)
    const remote = await fetchRemoteConversations()
    setImportBusy(false)
    setImportPrompt(null)
    if (remote) {
      applyRemote(remote, scope, selected[0]?.id)
    } else {
      if (selected.length) {
        syncedRef.current = new Map(selected.map((c) => [c.id, JSON.stringify(c)]))
        setConvs(selected)
        setActiveId(selected[0].id)
        saveConversations(scope, selected)
      }
      setCloudReady(true)
    }
    if (selected.length) showToast(`已导入 ${selected.length} 条游客对话到云端`)
  }

  useEffect(() => {
    if (loadedScope !== scope) return
    saveConversations(scope, convs)
  }, [scope, loadedScope, convs])

  useEffect(() => {
    saveActive(scope, activeId)
  }, [scope, activeId])

  // ---- 登录用户对话自动同步到云端（防抖，空对话不上传）
  useEffect(() => {
    if (!isLoggedIn || !cloudReady || loadedScope !== scope) return
    const timer = window.setTimeout(() => {
      const ids = new Set(convs.map((c) => c.id))
      for (const id of syncedRef.current.keys()) {
        if (!ids.has(id)) {
          syncedRef.current.delete(id)
          void deleteRemoteConversation(id)
        }
      }
      for (const c of convs) {
        if (c.turns.length === 0) continue
        const raw = JSON.stringify(c)
        if (syncedRef.current.get(c.id) === raw) continue
        syncedRef.current.set(c.id, raw)
        void saveRemoteConversation(c).then((ok) => {
          if (!ok && syncedRef.current.get(c.id) === raw) syncedRef.current.delete(c.id)
        })
      }
    }, 900)
    return () => window.clearTimeout(timer)
  }, [convs, isLoggedIn, cloudReady, loadedScope, scope])

  const active = useMemo(
    () => convs.find((c) => c.id === activeId) || convs[0] || null,
    [convs, activeId]
  )

  const predictedModel = useMemo(() => {
    if (!tierData || !active) return null
    if (active.mode !== 'compare' && active.preferredModel) {
      const picked = tierData.byName[active.preferredModel]
      if (picked) return picked
    }
    const saved = accessMode === 'provider' && provider?.model ? tierData.byName[provider.model] : null
    if (saved) return saved
    const list = orderedCandidates(tierData, active, false)
    return list[0] || null
  }, [tierData, active, provider?.model, accessMode])

  const historyChars = useMemo(() => {
    if (!active) return 0
    let n = active.summary ? active.summary.length : 0
    const cutoff = contextCutoffIndex(active)
    for (let i = 0; i < active.turns.length; i++) {
      if (cutoff >= 0 && i <= cutoff) continue
      const t = active.turns[i]
      n += t.userText.length
      for (const a of t.attachments) n += (a.text || '').length
      for (const r of t.replies) n += (r.content || '').length
    }
    return n
  }, [active])

  const inputChars = useMemo(() => {
    let n = input.length
    for (const a of atts) n += (a.text || '').length
    return n
  }, [input, atts])

  const estimatedCost = useMemo(
    () => (predictedModel ? estimateSendCost(predictedModel, inputChars, historyChars) : 0),
    [predictedModel, inputChars, historyChars]
  )

  const balanceCNY = isLoggedIn ? quotaToCNY(user?.quota) : null
  const balanceWarning = useMemo(() => {
    if (!isLoggedIn || balanceCNY == null || accessMode !== 'site') return ''
    if (predictedModel && !predictedModel.free && estimatedCost > balanceCNY) {
      return `本次预计 ${fmtCost(estimatedCost)}，余额只剩 ¥${balanceCNY.toFixed(2)}`
    }
    if (balanceCNY <= 0.01) return `余额 ¥${balanceCNY.toFixed(2)}，付费模型暂时不可用`
    return ''
  }, [isLoggedIn, balanceCNY, predictedModel, estimatedCost, accessMode])

  const patchConv = useCallback(
    (id: string, patch: Partial<Conversation> | ((c: Conversation) => Conversation)) => {
      setConvs((prev) =>
        prev.map((c) =>
          c.id === id ? (typeof patch === 'function' ? patch(c) : { ...c, ...patch }) : c
        )
      )
    },
    []
  )

  // 从模型广场/详情页带 ?model= 进入时，优先选中该模型（空会话直接改偏好，已有对话则新建一条）
  useEffect(() => {
    if (modelParamAppliedRef.current || !tierData) return
    let pm: string | null = null
    try {
      pm = new URLSearchParams(window.location.search).get('model')
    } catch {
      pm = null
    }
    if (!pm) return
    modelParamAppliedRef.current = true
    const info = tierData.byName[pm]
    if (!info) {
      showToast('这个模型暂不可用，请重新选择')
      return
    }
    window.history.replaceState({}, '', window.location.pathname + window.location.search.replace(/[?&]model=[^&]*/, '').replace(/^&/, '?'))
    const current = convs.find((c) => c.id === activeId)
    if (current && current.turns.length === 0) {
      patchConv(current.id, {
        preferredModel: pm,
        tier: info.tier,
        mode: 'single',
        compareModels: [],
      })
    } else {
      const c = createConversation(info.tier)
      c.preferredModel = pm
      setConvs((prev) => [c, ...prev.filter((x) => x.turns.length > 0)])
      setActiveId(c.id)
    }
    showToast(`已为你选中 ${pm}`)
  }, [tierData, convs, activeId, patchConv, showToast])

  const updateReply = useCallback(
    (convId: string, turnId: string, replyId: string, patch: Partial<Reply>) => {
      setConvs((prev) =>
        prev.map((c) => {
          if (c.id !== convId) return c
          return {
            ...c,
            updatedAt: Date.now(),
            turns: c.turns.map((t) =>
              t.id === turnId
                ? {
                    ...t,
                    replies: t.replies.map((r) => (r.id === replyId ? { ...r, ...patch } : r)),
                  }
                : t
            ),
          }
        })
      )
    },
    []
  )

  // ---- 自动滚到底部（仅当最后一条回答内容在增长时）
  const lastLen = useMemo(() => {
    if (!active || !active.turns.length) return 0
    const t = active.turns.at(-1)
    if (!t) return 0
    return t.replies.reduce((n, r) => n + r.content.length + (r.reasoning?.length || 0), 0)
  }, [active])

  useEffect(() => {
    const el = scrollRef.current
    if (!el) return
    if (!active?.turns.length) {
      el.scrollTop = 0
      return
    }
    el.scrollTop = el.scrollHeight
  }, [lastLen, activeId, active?.turns.length])

  // ---- 会话管理
  const newChat = () => {
    const c = createConversation(active?.tier || loadDefaultTier())
    setConvs((prev) => [c, ...prev.filter((x) => x.turns.length > 0)])
    setActiveId(c.id)
    setSidebarOpen(false)
    setInput('')
    setAtts([])
  }

  const selectConv = (id: string) => {
    setConvs((prev) => prev.filter((c) => c.turns.length > 0 || c.id === id))
    setActiveId(id)
    setSidebarOpen(false)
    setMenuId(null)
  }

  useEffect(() => {
    if (typeof window === 'undefined') return
    const params = new URLSearchParams(window.location.search)
    const rawNew = params.get('new')
    if (rawNew === 'yes' || rawNew === '1' || rawNew === '"1"' || rawNew === 'true') {
      newChat()
      params.delete('new')
      params.set('view', 'chat')
      window.history.replaceState(null, '', `/?${params.toString()}`)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // ZCode 参照：project-sidebar 的行操作弹层 —— 用应用内对话框替代 window.prompt/confirm。
  const deleteConv = (id: string) => {
    const conv = convs.find((c) => c.id === id)
    if (!conv) return
    setMenuId(null)
    setSidebarDialog({ kind: 'delete', conv })
  }

  const confirmDeleteConv = (id: string) => {
    let rest = convs.filter((c) => c.id !== id)
    if (rest.length === 0) {
      rest = [createConversation(loadDefaultTier())]
      setActiveId(rest[0].id)
    } else if (id === activeId) {
      setActiveId(rest[0].id)
    }
    setConvs(rest)
    setSidebarDialog(null)
    // 从云端加载的对话不在 syncedRef 里，删除时必须显式调用远端删除，否则重新登录/换设备会复活。
    if (isLoggedIn) {
      syncedRef.current.delete(id)
      void deleteRemoteConversation(id).then((ok) => {
        if (!ok) showToast('云端删除失败，刷新后这条对话可能还会出现')
      })
    }
  }

  const renameConv = (c: Conversation) => {
    setMenuId(null)
    setDialogValue(c.title || '')
    setSidebarDialog({ kind: 'rename', conv: c })
  }

  const moveFolder = (c: Conversation) => {
    setMenuId(null)
    setDialogValue(c.folder || '')
    setSidebarDialog({ kind: 'folder', conv: c })
  }

  const submitSidebarDialog = () => {
    if (!sidebarDialog || sidebarDialog.kind === 'confirm') return
    if (sidebarDialog.kind === 'rename') {
      const next = dialogValue.trim()
      if (next) patchConv(sidebarDialog.conv.id, { title: next.slice(0, 60) })
    } else if (sidebarDialog.kind === 'folder') {
      const next = dialogValue.trim()
      patchConv(sidebarDialog.conv.id, { folder: next ? next.slice(0, 20) : undefined })
    }
    setSidebarDialog(null)
  }

  const exportConv = (c: Conversation) => {
    setMenuId(null)
    const lines: string[] = [`# ${c.title}`, '']
    for (const t of c.turns) {
      lines.push('## 我', '')
      lines.push(t.userText || (t.attachments.length ? `（附带了 ${t.attachments.length} 个文件）` : ''), '')
      for (const r of t.replies) {
        lines.push(`## ${r.model}${r.status === 'error' ? '（失败）' : r.status === 'stopped' ? '（已停止）' : ''}`, '')
        lines.push(r.error || r.content || '', '')
      }
      if (t.agentTaskId) {
        lines.push(`> Agent 任务 #${t.agentTaskId}（${t.agentModel || ''}）`, '')
      }
    }
    const blob = new Blob([lines.join('\n')], { type: 'text/markdown;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${(c.title || '对话').split(/[\\/:*?"<>|]/).join('_')}.md`
    a.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 3000)
  }

  // ---- Codex 式上下文压缩
  const compactConversation = useCallback(
    async (activeConv: Conversation, keepArg?: string) => {
      if (compactBusy) {
        showToast('正在压缩上下文，请稍候')
        return
      }
      if (!activeConv.turns.length) {
        showToast('当前对话还没有内容，无需压缩')
        return
      }
      const m = keepArg ? /(\d+)/.exec(keepArg) : null
      const keep = m ? Math.min(20, Math.max(1, Number(m[1]))) : 4
      const throughIdx = activeConv.turns.length - keep - 1
      if (throughIdx < 0) {
        showToast(`当前共 ${activeConv.turns.length} 轮对话，保留最近 ${keep} 轮后没有可压缩的内容`)
        return
      }
      const existingCutoff = contextCutoffIndex(activeConv)
      if (existingCutoff > throughIdx) {
        showToast('已有摘要覆盖范围更大；如需重新压缩请先清除摘要，或减少保留轮数')
        return
      }
      const coveredTurns = throughIdx + 1
      const beforeChars = summarySavings(activeConv, throughIdx, '').savedChars
      if (beforeChars < 500) {
        showToast(`前 ${coveredTurns} 轮内容较少（约 ${beforeChars} 字），无需压缩；继续对话后再试`)
        return
      }
      const info = predictedModel || (tierData ? orderedCandidates(tierData, activeConv, !isLoggedIn)[0] : null)
      setCompactBusy(true)
      setCompactProgress(info ? `正在用 ${info.model} 压缩前 ${coveredTurns} 轮对话…` : `正在本地压缩前 ${coveredTurns} 轮对话…`)
      try {
        let summary = ''
        let usedModel = ''
        if (info) {
          try {
            let acc = ''
            const handle = streamChat(
              {
                model: info.model,
                ...(info.group ? { group: info.group } : {}),
                messages: compactMessages(activeConv, throughIdx),
                stream: true,
                stream_options: { include_usage: true },
              },
              {
                isLoggedIn,
                endpoint: info.group === 'provider' ? '/api/astra/agent/provider/chat' : undefined,
                onContent: (chunk) => {
                  acc += chunk
                },
                connectTimeoutMs: 30000,
                idleTimeoutMs: 60000,
              }
            )
            const result = await handle.promise
            const clean = acc.trim()
            const looksValid = clean.length >= 40 && /对话主题|目标|结论|事实|关键|未完成|偏好|约束|摘要/.test(clean)
            if (result.ok && looksValid) {
              summary = [...clean].slice(0, 6000).join('')
              usedModel = info.model
            }
          } catch {
            summary = ''
          }
        }
        let fallback = false
        if (!summary) {
          summary = localCompactSummary(activeConv, throughIdx)
          usedModel = '本地摘要'
          fallback = true
        }
        const stats = summarySavings(activeConv, throughIdx, summary)
        patchConv(activeConv.id, (c) => {
          const cutoffIdxNow = c.turns.findIndex((t) => t.id === activeConv.turns[throughIdx]?.id)
          const safeIdx = cutoffIdxNow >= 0 ? cutoffIdxNow : Math.min(throughIdx, Math.max(0, c.turns.length - 1))
          const cutoffTurn = c.turns[safeIdx]
          return {
            ...c,
            summary,
            summaryThroughTurnId: cutoffTurn?.id,
            summaryAt: Date.now(),
            summaryModel: usedModel,
            summarySavedChars: stats.savedChars,
            updatedAt: Date.now(),
          }
        })
        showToast(
          fallback
            ? `模型摘要暂不可用，已生成本地摘要（覆盖 ${coveredTurns} 轮）`
            : `上下文已压缩：覆盖 ${coveredTurns} 轮，约节省 ${formatTokenCount(stats.savedTokens)} tokens`
        )
      } finally {
        setCompactBusy(false)
        setCompactProgress('')
      }
    },
    [compactBusy, isLoggedIn, patchConv, predictedModel, showToast, tierData]
  )

  const clearSummary = useCallback(
    (convId: string) => {
      patchConv(convId, (c) => {
        const next = { ...c }
        delete next.summary
        delete next.summaryThroughTurnId
        delete next.summaryAt
        delete next.summaryModel
        delete next.summarySavedChars
        return { ...next, updatedAt: Date.now() }
      })
      showToast('已清除压缩摘要，后续回答将发送完整历史')
    },
    [patchConv, showToast]
  )

  const recompactConv = useCallback(
    (c: Conversation) => {
      const idx = contextCutoffIndex(c)
      const keep = idx >= 0 ? Math.max(1, c.turns.length - idx - 1) : 4
      void compactConversation(c, String(keep))
    },
    [compactConversation]
  )

  // ---- Codex 式对话分支与回退
  const forkFrom = useCallback(
    (source: Conversation, turnId?: string) => {
      if (streamingCount > 0) {
        showToast('等当前回答完成，或点「停止」后再创建分支')
        return
      }
      if (!source.turns.length) {
        showToast('当前还没有对话内容，暂无可分支的轮次')
        return
      }
      const branch = forkConversation(source, turnId)
      const kept = branch.turns.length
      setConvs((prev) => [branch, ...prev])
      setActiveId(branch.id)
      setSidebarOpen(false)
      setInput('')
      setAtts([])
      showToast(turnId ? `已从第 ${kept} 轮创建分支（${kept} 轮对话）` : `已创建对话分支（${kept} 轮对话）`)
    },
    [setAtts, setInput, setSidebarOpen, showToast, streamingCount]
  )

  const rewindTo = useCallback(
    (source: Conversation, turnId: string) => {
      if (streamingCount > 0) {
        showToast('等当前回答完成，或点「停止」后再回退')
        return
      }
      const idx = source.turns.findIndex((t) => t.id === turnId)
      if (idx < 0) return
      const removed = source.turns.length - idx - 1
      if (removed <= 0) {
        showToast('已经是最后一轮，无需回退')
        return
      }
      setSidebarDialog({
        kind: 'confirm',
        title: '回退对话',
        description: `回退到这一轮？其后的 ${removed} 轮对话将被删除，且无法恢复。`,
        confirmLabel: '回退',
        onConfirm: () => {
          patchConv(source.id, (c) => rewindConversation(c, turnId))
          showToast(`已回退，删除了其后 ${removed} 轮对话`)
        },
      })
    },
    [patchConv, showToast, streamingCount]
  )

  const rewindLast = useCallback(
    (source: Conversation) => {
      if (streamingCount > 0) {
        showToast('等当前回答完成，或点「停止」后再回退')
        return
      }
      if (!source.turns.length) {
        showToast('当前没有可回退的对话')
        return
      }
      const last = source.turns.at(-1)
      if (!last) {
        showToast('当前没有可回退的对话')
        return
      }
      const q = (last.userText || '这一轮').replaceAll(/\s+/g, ' ').slice(0, 28)
      setSidebarDialog({
        kind: 'confirm',
        title: '回退最后一条提问',
        description: `回退最后一条提问「${q}」及其回答？`,
        confirmLabel: '回退',
        onConfirm: () => {
          patchConv(source.id, (c) => rewindLastTurn(c))
          showToast('已回退到最后一条提问之前')
        },
      })
    },
    [patchConv, showToast, streamingCount]
  )

  const runSystemCommand = useCallback(
    (command: SystemCommand, args: string) => {
      if (streamingCount > 0 && (command.name === 'compact' || command.name === 'fork' || command.name === 'rewind')) {
        showToast('等当前回答完成，或点「停止」后再执行这个命令')
        return
      }
      const current = active
      switch (command.name) {
        case 'compact':
          if (current) void compactConversation(current, args)
          break
        case 'fork':
          if (current) forkFrom(current)
          break
        case 'rewind':
          if (current) rewindLast(current)
          break
        case 'new':
          newChat()
          showToast('已开启新对话')
          break
        case 'export':
          if (current) exportConv(current)
          break
        case 'help':
          setCommandHelpOpen(true)
          break
      }
    },
    [active, compactConversation, exportConv, forkFrom, newChat, rewindLast, showToast, streamingCount]
  )

  const shareConv = async (c: Conversation) => {
    setMenuId(null)
    if (!isLoggedIn) {
      showToast('登录后可以生成只读分享链接')
      return
    }
    try {
      const headers = await getFreshAuthHeaders()
      const data = {
        v: 1,
        mode: c.mode,
        createdAt: c.createdAt,
        turns: c.turns.map((t) => ({
          userText: t.userText,
          createdAt: t.createdAt,
          attachments: t.attachments.map((a) => ({ name: a.name, kind: a.kind })),
          replies: t.replies.map((r) => ({
            model: r.model,
            content: r.content,
            status: r.status,
            error: r.error,
            durationMs: r.durationMs,
          })),
        })),
      }
      const res = await fetch('/api/astra/share', {
        method: 'POST',
        headers: { ...headers, 'Content-Type': 'application/json' },
        body: JSON.stringify({ title: c.title, data }),
      })
      const j = (await res.json().catch(() => ({}))) as { success?: boolean; message?: string; data?: { slug?: string } }
      if (!res.ok || !j.success || !j.data?.slug) {
        showToast(j.message || '生成分享链接失败')
        return
      }
      const url = `${window.location.origin  }/share/${  j.data.slug}`
      await copyToClipboard(url)
      showToast(`只读分享链接已复制：${  url}`)
    } catch {
      showToast('生成分享链接失败，请稍后再试')
    }
  }

  const folders = useMemo(() => {
    const set = new Set<string>()
    for (const c of convs) if (c.folder) set.add(c.folder)
    return [...set]
  }, [convs])

  const visibleConvs = useMemo(() => {
    const kw = query.trim().toLowerCase()
    const list = convs.filter((c) => {
      if (c.turns.length === 0) return false
      if (folderFilter && c.folder !== folderFilter) return false
      if (!kw) return true
      if (c.title.toLowerCase().includes(kw)) return true
      return c.turns.some(
        (t) =>
          t.userText.toLowerCase().includes(kw) ||
          t.replies.some((r) => (r.content || '').toLowerCase().includes(kw))
      )
    })
    return [...list]
      .sort((a, b) => Number(Boolean(b.pinned)) - Number(Boolean(a.pinned)) || b.updatedAt - a.updatedAt)
  }, [convs, query, folderFilter])

  // ---- 发送核心
  const runReply = useCallback(
    async (
      convId: string,
      turnId: string,
      replyId: string,
      candidates: TierModel[],
      messagesFor: (m: TierModel) => ChatMsg[],
      temperature: number
    ) => {
      let remaining = candidates.slice(0, 4)
      const firstCandidate = remaining[0]?.model || ''
      let attempt = 0
      while (attempt < remaining.length) {
        const m = remaining[attempt]
        attempt += 1
        const startedAt = Date.now()
        updateReply(convId, turnId, replyId, {
          model: m.model,
          group: m.group,
          tier: m.tier,
          pct: m.pct,
          status: 'streaming',
          content: '',
          reasoning: undefined,
          error: undefined,
          errorCode: undefined,
          errorStatus: undefined,
          usage: undefined,
          costCNY: null,
          startedAt,
          firstTokenMs: undefined,
          durationMs: undefined,
        })

        let content = ''
        let reasoning = ''
        let usage: Usage | undefined
        let firstTokenMs: number | undefined
        let flushTimer: number | null = null
        const flush = () => {
          flushTimer = null
          updateReply(convId, turnId, replyId, {
            content,
            reasoning: reasoning || undefined,
          })
        }
        const schedule = () => {
          if (flushTimer == null) flushTimer = window.setTimeout(flush, 50)
        }

        const payload: Record<string, unknown> = {
          model: m.model,
          messages: messagesFor(m),
          stream: true,
          stream_options: { include_usage: true },
        }
        // 默认 0.7 时不传 temperature，交给模型用自身默认值（思考类模型只接受 temperature=1，传入会 400）
        if (Math.abs(temperature - 0.7) > 1e-6) payload.temperature = temperature
        if (m.group && m.group !== 'provider') payload.group = m.group

        const isProviderReply = m.group === 'provider'
        const handle = streamChat(payload, {
          isLoggedIn: true,
          ...(isProviderReply ? { endpoint: '/api/astra/agent/provider/chat' } : {}),
          onContent: (s) => {
            content += s
            schedule()
          },
          onReasoning: (s) => {
            reasoning += s
            schedule()
          },
          onUsage: (u) => {
            usage = u
          },
          onFirstToken: () => {
            if (firstTokenMs != null) return
            firstTokenMs = Date.now() - startedAt
            updateReply(convId, turnId, replyId, { firstTokenMs })
          },
        })
        stopMap.current.set(replyId, handle.stop)
        setStreamingCount((n) => n + 1)
        const result = await handle.promise
        setStreamingCount((n) => Math.max(0, n - 1))
        stopMap.current.delete(replyId)
        if (flushTimer != null) {
          window.clearTimeout(flushTimer)
          flushTimer = null
        }

        const durationMs = Date.now() - startedAt
        if (result.ok) {
          if (!result.aborted && attempt > 1 && firstCandidate && firstCandidate !== m.model) {
            showToast(`原线路 ${firstCandidate} 暂不可用，已自动切换到 ${m.model}`)
          }
          const stopped = Boolean(result.aborted)
          const cost =
            m.group === 'provider' || stopped || !usage || usage.prompt_tokens == null
              ? null
              : (usage.prompt_tokens / 1e6) * m.inputCNY +
                ((usage.completion_tokens || 0) / 1e6) * m.outputCNY
          updateReply(convId, turnId, replyId, {
            content,
            reasoning: reasoning || undefined,
            status: stopped ? 'stopped' : 'done',
            firstTokenMs,
            durationMs,
            usage,
            costCNY: cost,
          })
          return
        }

        const code = (result.code || '').toLowerCase()
        const errText = result.error || ''
        const retryable =
          !result.aborted &&
          Boolean(result.retryable || result.status === 429 || (result.status || 0) >= 500 || !result.status)
        if (retryable && attempt < remaining.length) {
          // 如果是「今日免费额度用完」，后面的免费模型也不用试了，直接跳到付费候选
          if (code.includes('daily_limit') || /免费.*额度/.test(errText)) {
            remaining = remaining.filter((c, i) => i < attempt || !c.free)
          }
          if (attempt < remaining.length) continue
        }
        updateReply(convId, turnId, replyId, {
          content,
          reasoning: reasoning || undefined,
          status: 'error',
          firstTokenMs,
          durationMs,
          error: errText || '请求失败',
          errorCode: result.code,
          errorStatus: result.status,
          usage,
        })
        return
      }
      updateReply(convId, turnId, replyId, {
        status: 'error',
        error: '没有可用的模型线路，请稍后再试',
      })
    },
    [isLoggedIn, showToast, updateReply]
  )

  const handleSend = useCallback(() => {
    const text = input.trim()
    const pendingAtts = atts
    if ((!text && pendingAtts.length === 0) || !active) return
    setMobileToolsOpen(false)
    const sysCmd = pendingAtts.length === 0 ? parseSystemCommand(text) : null
    if (sysCmd) {
      setInput('')
      setAtts([])
      setSlashDismissed(true)
      runSystemCommand(sysCmd.command, sysCmd.args)
      return
    }
    if (streamingCount > 0) {
      if (!isLoggedIn) {
        showToast('请先登录后使用')
        return
      }
      setPendingQueue((q) => [...q, { id: uid(), text, atts: pendingAtts }])
      setInput('')
      setAtts([])
      setSlashDismissed(true)
      showToast('已加入发送队列，当前回答结束后自动发送')
      return
    }
    if (!isLoggedIn) {
      showToast('请先登录后使用')
      return
    }
    if (accessMode === 'provider' && !providerReady(provider)) {
      setProviderOpen(true)
      showToast('请先填写中转接口地址和 API Key，识别模型后再对话')
      return
    }
    if (!tierData || !accessReady) {
      showToast(accessMode === 'site' ? dataError || '站内模型列表加载中，请稍候' : '模型列表加载中，请稍候')
      return
    }
    const conv = active
    const convId = conv.id
    const turnId = uid()
    const expandedText = expandSlashInput(text, promptTemplates) ?? text
    const relevantMemories = selectRelevantMemories(memoriesRef.current, expandedText || text)
    const convTaskOptions = agentTaskOptionsFromConversation(conv)
    const autoAgent = looksLikeAgentTask(expandedText, pendingAtts)
    if (autoAgent && isLoggedIn) {
      if (agentPreviewing) return
      if (!text && pendingAtts.length === 0) return
      const singleConv: Conversation = { ...conv, mode: 'single' }
      const ordered = orderedCandidates(tierData, singleConv, false)
      const savedDefault = accessMode === 'provider' && provider?.model ? tierData.byName[provider.model] : null
      const chosen = (conv.preferredModel ? tierData.byName[conv.preferredModel] : null) || savedDefault || ordered[0] || predictedModel
      if (!chosen) {
        showToast('当前没有可用模型，请稍后再试')
        return
      }
      let taskPrompt = expandedText.trim()
      if (!taskPrompt && pendingAtts.length > 0) {
        taskPrompt = `请阅读并处理我附带的文件：${pendingAtts.map((a) => a.name).join('、')}`
      }
      if (!taskPrompt) {
        showToast('请先输入任务内容')
        return
      }
      const title = deriveAgentTitle(text || pendingAtts[0]?.name || 'Agent 任务')
      setAgentPreviewing(true)
      void previewAgentTask(taskPrompt, chosen.model, chosen.group, accessMode)
        .then((r) => {
          setAgentPreviewing(false)
          if (!r.ok || !r.preview) {
            showToast(r.message || '任务评估失败，请稍后重试')
            return
          }
          setAgentPending({
            convId,
            turnId,
            prompt: taskPrompt,
            title,
            model: chosen.model,
            group: chosen.group,
            accessMode,
            projectId: agentProjects.activeId,
            preview: r.preview,
            userText: text || pendingAtts[0]?.name || '',
            attachments: pendingAtts,
            goalMode: convTaskOptions.goalMode,
            goal: convTaskOptions.goal,
            acceptance: convTaskOptions.acceptance,
            networkAllowlist: convTaskOptions.networkAllowlist,
          })
        })
        .catch(() => {
          setAgentPreviewing(false)
          showToast('任务评估失败，请稍后重试')
        })
      return
    }
    if (isLoggedIn && pendingAtts.length === 0 && /^记住[：:，,\s]?/.test(text)) {
      const content = text.replace(/^记住[：:，,\s]*/, '').trim()
      if (content.length > 1) {
        void memory.addMemory(content).then((ok) => {
          if (!ok) return
          const t: Turn = {
            id: turnId,
            createdAt: Date.now(),
            userText: text,
            attachments: [],
            replies: [
              {
                id: uid(),
                model: '长期记忆',
                content: `已记住：${content}\n\n以后所有对话我都会参考这条记忆；可以在左侧「长期记忆」里查看或删除。`,
                status: 'done',
                startedAt: Date.now(),
                durationMs: 0,
              },
            ],
          }
          setConvs((prev) =>
            prev.map((cx) => (cx.id === convId ? { ...cx, updatedAt: Date.now(), turns: [...cx.turns, t] } : cx))
          )
          setInput('')
          setAtts([])
          setAdvOpen(false)
          showToast('已保存到长期记忆')
        })
        return
      }
    }
    const turn: Turn = {
      id: turnId,
      createdAt: Date.now(),
      userText: text,
      expandedUserText: expandedText !== text ? expandedText : undefined,
      attachments: pendingAtts,
      replies: [],
    }

    let targets: TierModel[] = []
    let candidates: TierModel[] = []
    if (conv.mode === 'compare') {
      targets = conv.compareModels.map((n) => tierData.byName[n]).filter(Boolean)
      if (targets.length < 2) {
        setComparePickerOpen(true)
        showToast('请先选好要对比的模型（2–4 个）')
        return
      }
    } else {
      const savedDefault = accessMode === 'provider' && provider?.model ? tierData.byName[provider.model] : null
      const picked = (conv.preferredModel ? tierData.byName[conv.preferredModel] : null) || savedDefault
      if (picked) {
        // 用户明确选了模型就只用这个，失败直接报错，不再偷偷切到别的模型
        candidates = [picked]
        targets = [picked]
      } else {
        if (conv.preferredModel) showToast('之前选择的模型已不可用，已改用当前可用模型')
        candidates = orderedCandidates(tierData, conv, !isLoggedIn)
        if (!candidates.length) {
          showToast('当前没有可用模型')
          return
        }
        targets = [candidates[0]]
      }
    }

    const replies: Reply[] = targets.map((m) => ({
      id: uid(),
      model: m.model,
      group: m.group,
      tier: m.tier,
      pct: m.pct,
      content: '',
      status: 'streaming',
      startedAt: Date.now(),
    }))

    setConvs((prev) =>
      prev.map((c) => {
        if (c.id !== convId) return c
        const isFirst = c.turns.length === 0
        const title = isFirst ? (text || pendingAtts[0]?.name || '新对话').slice(0, 28) : c.title
        return {
          ...c,
          title,
          updatedAt: Date.now(),
          turns: [...c.turns, { ...turn, replies }],
        }
      })
    )
    setInput('')
    setAtts([])
    setAdvOpen(false)

    const launch = (turnWithSearch: Turn) => {
      if (conv.mode === 'compare') {
        replies.forEach((r) => {
          const m = tierData.byName[r.model]
          if (!m) return
          void runReply(
            convId,
            turnId,
            r.id,
            [m],
            (mm) => buildMessages(conv, turnWithSearch, mm.model, relevantMemories),
            conv.temperature
          )
        })
      } else {
        void runReply(
          convId,
          turnId,
          replies[0].id,
          candidates,
          (mm) => buildMessages(conv, turnWithSearch, mm.model, relevantMemories),
          conv.temperature
        )
      }
    }

    if (conv.webSearch && expandedText.trim()) {
      void webSearchContext(expandedText).then((ctx) => {
        if (ctx) {
          setConvs((prev) =>
            prev.map((c) =>
              c.id === convId
                ? { ...c, turns: c.turns.map((t) => (t.id === turnId ? { ...t, searchContext: ctx } : t)) }
                : c
            )
          )
        } else {
          showToast('联网搜索这次没取到结果，已直接回答')
        }
        launch(ctx ? { ...turn, searchContext: ctx } : turn)
      })
    } else {
      launch(turn)
    }
  }, [
	accessMode,
	accessReady,
	active,
	agentPreviewing,
	agentProjects.activeId,
	atts,
	dataError,
	input,
	isLoggedIn,
	memory,
	predictedModel,
	promptTemplates,
	runReply,
	runSystemCommand,
	showToast,
	streamingCount,
	tierData
])
  handleSendRef.current = handleSend

  // 当前回答全部结束后，从队列取出下一条消息填入输入区并自动发送。
  useEffect(() => {
    if (streamingCount > 0 || autoSendQueued || pendingQueue.length === 0 || !active) return
    const next = pendingQueue[0]
    setPendingQueue((q) => q.slice(1))
    setInput(next.text)
    setAtts(next.atts)
    setSlashDismissed(true)
    setAutoSendQueued(true)
  }, [streamingCount, autoSendQueued, pendingQueue, active])

  useEffect(() => {
    if (!autoSendQueued || streamingCount > 0) return
    setAutoSendQueued(false)
    const timer = window.setTimeout(() => handleSendRef.current(), 0)
    return () => window.clearTimeout(timer)
  }, [autoSendQueued, streamingCount])

  const confirmAgentTask = useCallback(
    async (maxCost: number, permissionMode = 'guarded') => {
      if (!agentPending || agentSubmitting) return
      const pending = agentPending
      setAgentSubmitting(true)
      const r = await startAgentTask(pending.prompt, pending.model, pending.group, pending.title, maxCost, permissionMode, pending.attachments, pending.projectId, pending.accessMode, pending.goalMode, pending.goal, pending.acceptance, pending.networkAllowlist)
      setAgentSubmitting(false)
      if (!r.ok || !r.task) {
        showToast(r.message || '任务创建失败')
        return
      }
      const task = r.task
      const t: Turn = {
        id: pending.turnId,
        createdAt: Date.now(),
        userText: pending.userText,
        attachments: pending.attachments,
        agentTaskId: task.id,
        agentModel: task.model || pending.model,
        replies: [],
      }
      setConvs((prev) =>
        prev.map((c) =>
          c.id === pending.convId
            ? {
                ...c,
                title: c.turns.length === 0 ? pending.title || 'Agent 任务' : c.title,
                updatedAt: Date.now(),
                turns: [...c.turns, t],
              }
            : c
        )
      )
      setAgentPending(null)
      setInput('')
      setAtts([])
      setAdvOpen(false)
      showToast('任务已开始，进度会实时显示在对话中')
    },
    [agentPending, agentSubmitting, showToast]
  )

  const downloadAgentArtifact = useCallback(
    async (taskId: number, name: string) => {
      const ok = await downloadAgentArtifactFile(taskId, name)
      if (!ok) showToast('下载失败，文件可能不存在或已过期')
    },
    [showToast]
  )

  const syncAgentTurnResult = useCallback((taskId: number, result: string, error: string) => {
    setConvs((prev) => {
      let changed = false
      const next = prev.map((c) => {
        const idx = c.turns.findIndex((t) => t.agentTaskId === taskId)
        if (idx < 0) return c
        const t = c.turns[idx]
        const r = (result || '').slice(0, 12000)
        const e = (error || '').slice(0, 2000)
        if ((t.agentResult || '') === r && (t.agentError || '') === e) return c
        changed = true
        const turns = [...c.turns]
        turns[idx] = { ...t, agentResult: r, agentError: e }
        return { ...c, updatedAt: Date.now(), turns }
      })
      return changed ? next : prev
    })
  }, [])

  const stopAll = useCallback(() => {
    stopMap.current.forEach((fn) => {
      try {
        fn()
      } catch {
        // ignore
      }
    })
  }, [])

  const retryReply = useCallback(
    (turnId: string, replyId: string) => {
      if (!active || !tierData) return
      const turn = active.turns.find((t) => t.id === turnId)
      if (!turn) return
      const reply = turn.replies.find((r) => r.id === replyId)
      if (!reply) return
      const info = tierData.byName[reply.model]
      if (!info) {
        showToast('这个模型暂不可用，请新开一条对话')
        return
      }
      const relevantMemories = selectRelevantMemories(memoriesRef.current, turn.expandedUserText || turn.userText)
      const historyConv: Conversation = { ...active, turns: active.turns.filter((t) => t.id !== turnId) }
      void runReply(
        active.id,
        turnId,
        replyId,
        [info],
        (m) => buildMessages(historyConv, turn, m.model, relevantMemories),
        active.temperature
      )
    },
    [active, runReply, showToast, tierData]
  )

  const retryFree = useCallback(
    (turnId: string, replyId: string) => {
      if (!active || !tierData) return
      const turn = active.turns.find((t) => t.id === turnId)
      if (!turn) return
      const pool = tierData.freePool
      if (!pool.length) {
        showToast('暂时没有可用的免费模型')
        return
      }
      const relevantMemories = selectRelevantMemories(memoriesRef.current, turn.expandedUserText || turn.userText)
      const historyConv: Conversation = { ...active, turns: active.turns.filter((t) => t.id !== turnId) }
      void runReply(
        active.id,
        turnId,
        replyId,
        pool,
        (m) => buildMessages(historyConv, turn, m.model, relevantMemories),
        active.temperature
      )
    },
    [active, runReply, showToast, tierData]
  )

  const onPickFiles = useCallback(
    async (files: FileList | null) => {
      if (!files || !files.length) return
      const next = [...atts]
      setAttBusy(true)
      try {
        for (const f of [...files].slice(0, 4)) {
          if (next.length >= 4) {
            showToast('最多附带 4 个文件')
            break
          }
          try {
            const a = await readAttachment(f)
            if (!a) {
              showToast(`「${f.name}」暂不支持（支持图片、文本、PDF、Word、Excel、PPT）`)
              continue
            }
            next.push(a)
          } catch (e) {
            showToast((e as Error)?.message || `「${f.name}」解析失败`)
          }
        }
      } finally {
        setAttBusy(false)
      }
      setAtts(next)
    },
    [atts, showToast]
  )

  const confirmCompare = (models: string[]) => {
    if (!active) return
    patchConv(active.id, { mode: 'compare', compareModels: models })
    setComparePickerOpen(false)
  }

  const applyScenario = (scenario: ChatScenario, model: TierModel | null) => {
    if (!active || !model) return
    patchConv(active.id, {
      tier: scenario.tier,
      preferredModel: model.model,
      scenario: scenario.id,
      mode: 'single',
    })
    showToast(`已选择「${scenario.label}」场景：${model.model}`)
  }
  void applyScenario

  const saveCurrentPreset = () => {
    if (!active || !input.trim()) {
      showToast('先在输入框写下提示内容，再保存为预设')
      return
    }
    const name = input.trim().replaceAll(/\s+/g, ' ').slice(0, 18)
    setChatPresets((prev) => upsertChatPreset(prev, {
      name,
      prompt: input,
      model: active.preferredModel,
      tier: active.tier,
      scenario: active.scenario,
      deepThink: active.deepThink,
      webSearch: active.webSearch,
    }))
    showToast(`已保存预设「${name}」`)
  }

  const applyChatPreset = (preset: ChatPreset) => {
    if (!active) return
    setInput(preset.prompt)
    patchConv(active.id, {
      preferredModel: preset.model || active.preferredModel,
      tier: (preset.tier as typeof active.tier) || active.tier,
      scenario: preset.scenario as ChatScenario['id'] | undefined,
      deepThink: preset.deepThink ?? active.deepThink,
      webSearch: preset.webSearch ?? active.webSearch,
    })
    showToast(`已应用预设「${preset.name}」`)
  }

  const deleteChatPreset = (preset: ChatPreset) => {
    setChatPresets((prev) => removeChatPreset(prev, preset.id))
    showToast(`已删除预设「${preset.name}」`)
  }

  const hasMessages = Boolean(active && active.turns.length > 0)

  const jumpToAgentTask = useCallback(
    (taskId: number) => {
      const conv = convs.find((c) => (c.turns || []).some((t) => t.agentTaskId === taskId))
      if (!conv) {
        showToast('该任务不在当前设备的对话记录里，请在创建它的对话中查看')
        return
      }
      selectConv(conv.id)
      setSidebarOpen(false)
    },
    [convs, selectConv, showToast]
  )

  // 站内通知深链：/?view=chat&task=<id> 自动跳到包含该任务的对话。
  const rootSearch = useSearch({ from: '/' })
  const promptParamRef = useRef('')
  useEffect(() => {
    const q = typeof rootSearch.q === 'string' ? rootSearch.q.trim() : ''
    if (!q || promptParamRef.current === q) return
    promptParamRef.current = q
    setInput(q)
    try {
      const url = new URL(window.location.href)
      url.searchParams.delete('q')
      window.history.replaceState({}, '', url.pathname + url.search)
    } catch {
      // ignore
    }
  }, [rootSearch.q])
  const deepLinkTaskRef = useRef(0)
  useEffect(() => {
    const taskId = Number(rootSearch.task || 0)
    if (!taskId || loadedScope !== scope || !cloudReady) return
    if (deepLinkTaskRef.current === taskId) return
    deepLinkTaskRef.current = taskId
    jumpToAgentTask(taskId)
  }, [cloudReady, jumpToAgentTask, loadedScope, rootSearch.task, scope])

  const sidebarNode = (
    <ZCodeChatSidebar
      user={user}
      isLoggedIn={isLoggedIn}
      query={query}
      onQueryChange={setQuery}
      folders={folders}
      folderFilter={folderFilter}
      onFolderFilter={setFolderFilter}
      conversations={visibleConvs}
      activeId={activeId}
      agentQueue={agentQueue}
      queueBusyId={queueBusyId}
      agentTaskState={agentTaskState}
      menuId={menuId}
      onMenuId={setMenuId}
      onNewChat={() => {
        newChat()
        setSidebarOpen(false)
      }}
      onSelectConv={(id) => {
        selectConv(id)
        setSidebarOpen(false)
      }}
      onClose={() => setSidebarOpen(false)}
      onJumpTask={(id) => {
        jumpToAgentTask(id)
        setSidebarOpen(false)
      }}
      onStopQueueTask={(id) => void stopQueueTask(id)}
      onRename={renameConv}
      onPin={(conv) => {
        setMenuId(null)
        patchConv(conv.id, { pinned: !conv.pinned })
      }}
      onMoveFolder={moveFolder}
      onExport={(conv) => void exportConv(conv)}
      onShare={(conv) => void shareConv(conv)}
      onDelete={(id) => deleteConv(id)}
      onOpenMemory={() => memory.setOpen(true)}
      onOpenSkills={() => agentSkills.setOpen(true)}
      onOpenPrompts={() => agentPrompts.setOpen(true)}
      onOpenCommand={() => setCommandOpen(true)}
    />
  )

  const providerGateNode = active ? (
    !isLoggedIn ? (
      <div className='w-full'>
        <div className='mx-auto flex max-w-2xl flex-col items-center gap-3 rounded-2xl border border-border/80 bg-card px-5 py-6 text-center shadow-[0_8px_28px_rgba(15,23,42,0.05)]'>
          <span className='flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl bg-muted text-foreground'><LogIn className='h-5 w-5' /></span>
          <div className='min-w-0'>
            <div className='text-[14px] font-semibold text-foreground'>登录后使用 Agent</div>
            <div className='mt-1 text-[12px] leading-relaxed text-muted-foreground'>登录后可使用站内余额调用模型，也可以切换到自己的 API Key；未登录暂不可发送消息或创建任务。</div>
          </div>
          <Link to='/sign-in' className='inline-flex shrink-0 items-center gap-1.5 rounded-xl bg-foreground px-4 py-2 text-[12.5px] font-medium text-background hover:opacity-90'><LogIn className='h-3.5 w-3.5' />去登录</Link>
        </div>
      </div>
    ) : accessMode === 'provider' && !hasProvider ? (
      <div className='w-full'>
        <div className='mx-auto flex max-w-2xl flex-col items-center gap-3 rounded-2xl border border-border/80 bg-card px-4 py-4 text-center shadow-[0_8px_28px_rgba(15,23,42,0.05)] sm:flex-row sm:text-left'>
          <span className='flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-muted text-foreground'><KeyRound className='h-4.5 w-4.5' /></span>
          <div className='min-w-0 flex-1'>
            <div className='text-[13.5px] font-semibold text-foreground'>接入你自己的模型</div>
            <div className='mt-0.5 text-[11.5px] leading-relaxed text-muted-foreground'>填写中转接口地址与 API Key，识别可用模型后即可开始；费用由对应中转站结算，不占用站内余额。也可以切换到「站内余额」直接使用本站模型。</div>
          </div>
          <div className='flex shrink-0 flex-col items-center gap-2 sm:items-end'>
            <ModelAccessSwitch mode={accessMode} onChange={selectAccessMode} />
            <button type='button' onClick={() => setProviderOpen(true)} className='inline-flex shrink-0 items-center gap-1.5 rounded-xl bg-foreground px-3.5 py-2 text-[12.5px] font-medium text-background hover:opacity-90'><KeyRound className='h-3.5 w-3.5' />配置模型接入</button>
          </div>
        </div>
      </div>
    ) : accessMode === 'site' && !hasSiteModels ? (
      <div className='w-full py-5 text-center'>
        {dataError ? (
          <button type='button' onClick={loadTiers} className='text-xs text-red-500 underline'>加载站内模型失败，点击重试</button>
        ) : siteTierData ? (
          <button type='button' onClick={loadTiers} className='text-xs text-muted-foreground underline'>站内暂无可用模型，点击刷新</button>
        ) : (
          <LoadingState inline size='sm' message='站内模型加载中…' />
        )}
      </div>
    ) : null
  ) : null

  const activeConvOptions = active ? agentTaskOptionsFromConversation(active) : null
  const currentPermissionMode = active?.agentPermissionMode || 'guarded'
  const currentPermissionOption = AGENT_MODE_OPTIONS.find((m) => m.value === currentPermissionMode)
  const taskOptionLabels = active
    ? activeTaskOptionLabels({
        goalMode: activeConvOptions?.goalMode,
        allowlistCount: activeConvOptions?.networkAllowlist.length,
        permissionLabel:
          currentPermissionMode !== 'guarded'
            ? AGENT_MODE_LABEL[currentPermissionMode] || currentPermissionMode
            : '',
        accessMode,
        systemPrompt: active.systemPrompt,
      })
    : []

  const composerNode = isLoggedIn && active && accessReady && tierData ? (
    <div className='w-full'>
      {pendingQueue.length > 0 && (
        <div className='border-border bg-card mb-2 rounded-xl border px-3 py-2'>
          <div className='text-ui-sm text-foreground-subtle mb-1.5 flex items-center justify-between'>
            <span className='flex items-center gap-1.5 font-medium'>
              <ListOrdered className='size-3.5' />
              待发送队列 · {pendingQueue.length}
            </span>
            <button
              type='button'
              onClick={() => setPendingQueue([])}
              className='hover:text-foreground text-ui-xs'
            >
              清空
            </button>
          </div>
          <div className='flex flex-col gap-1'>
            {pendingQueue.map((item, i) => (
              <div key={item.id} className='bg-background flex items-center gap-2 rounded-lg px-2 py-1 text-ui-caption'>
                <span className='text-foreground-subtlest tabular-nums'>{i + 1}</span>
                <span className='text-foreground min-w-0 flex-1 truncate'>
                  {item.text || item.atts.map((a) => a.name).join('、') || '附件消息'}
                </span>
                <button
                  type='button'
                  aria-label='移除排队消息'
                  onClick={() => setPendingQueue((q) => q.filter((x) => x.id !== item.id))}
                  className='text-foreground-subtlest hover:text-foreground'
                >
                  <X className='size-3.5' />
                </button>
              </div>
            ))}
          </div>
        </div>
      )}
      {atts.length > 0 && (
        <div className='astra-v-atts'>
          {atts.map((a) => (
            <span key={a.id} className='astra-v-att'>
              {a.kind === 'image' && a.dataUrl ? (
                <img src={a.dataUrl} alt='' className='h-5 w-5 rounded object-cover' />
              ) : (
                <Paperclip className='h-3 w-3' />
              )}
              <span className='truncate'>{a.name}</span>
              <button type='button' aria-label='移除附件' onClick={() => setAtts((prev) => prev.filter((x) => x.id !== a.id))}>
                <X className='h-3 w-3' />
              </button>
            </span>
          ))}
        </div>
      )}

      {agentPending && (
        <AgentTaskSheet
          preview={agentPending.preview}
          prompt={agentPending.prompt}
          model={agentPending.model}
          loading={agentSubmitting}
          mode={active.agentPermissionMode || 'guarded'}
          attachments={agentPending.attachments}
          projectName={agentProjects.items.find((p) => p.id === agentPending.projectId)?.name}
          onCancel={() => {
            if (!agentSubmitting) setAgentPending(null)
          }}
          onConfirm={(maxCost) => void confirmAgentTask(maxCost, active.agentPermissionMode || 'guarded')}
        />
      )}

      {balanceWarning && (
        <div className='astra-v-balance-warn' role='status'>
          <span className='astra-v-balance-warn-text'>
            <Wallet className='h-3.5 w-3.5 shrink-0' />
            {balanceWarning}
          </span>
          <RouterLink href='/wallet'>去充值</RouterLink>
        </div>
      )}

      {taskOptionLabels.length > 0 && (
        <button
          type='button'
          className='astra-v-task-summary'
          onClick={() => setAdvOpen(true)}
          aria-expanded={advOpen}
          title='打开任务选项'
        >
          <Settings2 className='h-3 w-3 shrink-0' aria-hidden='true' />
          <span className='truncate'>已启用：{taskOptionLabels.join(' · ')}</span>
          <ChevronDown className='h-3 w-3 shrink-0' aria-hidden='true' />
        </button>
      )}

      <div className='astra-v-composer'>
        {slashMenuOpen && (
          <div className='astra-v-slash-menu' role='listbox' aria-label='斜杠指令'>
            <div className='astra-v-slash-head'>
              <span>斜杠命令</span>
              <span>{slashEntries.length} 条 · ↑↓ 选择，Enter 确认</span>
            </div>
            {slashSystemMatches.length > 0 && <div className='astra-v-slash-section'>对话命令 · 直接回车执行</div>}
            {slashSystemMatches.map((cmd, idx) => (
              <button
                key={`sys-${cmd.name}`}
                type='button'
                role='option'
                aria-selected={idx === slashIndex}
                className={cn('astra-v-slash-item', idx === slashIndex && 'active')}
                onMouseEnter={() => setSlashIndex(idx)}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => chooseSlashEntry(slashEntries[idx])}
              >
                <span className='astra-v-slash-cmd'>/{cmd.name}</span>
                <span className='min-w-0 flex-1'>
                  <span className='flex items-center gap-1.5'>
                    <span className='astra-v-slash-title'>{cmd.title}</span>
                    <span className='astra-v-slash-badge astra-v-slash-badge-sys'>命令</span>
                  </span>
                  <span className='astra-v-slash-desc'>{cmd.description}</span>
                </span>
              </button>
            ))}
            {slashPromptMatches.length > 0 && (
              <div className='astra-v-slash-section'>
                {slashSystemMatches.length > 0 ? '提示词指令 · 选中后继续输入内容' : '提示词指令'}
              </div>
            )}
            {slashPromptMatches.map((tpl, pi) => {
              const idx = slashSystemMatches.length + pi
              return (
                <button
                  key={`${tpl.source}-${tpl.name}`}
                  type='button'
                  role='option'
                  aria-selected={idx === slashIndex}
                  className={cn('astra-v-slash-item', idx === slashIndex && 'active')}
                  onMouseEnter={() => setSlashIndex(idx)}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => chooseSlashEntry(slashEntries[idx])}
                >
                  <span className='astra-v-slash-cmd'>/{tpl.name}</span>
                  <span className='min-w-0 flex-1'>
                    <span className='flex items-center gap-1.5'>
                      <span className='astra-v-slash-title'>{tpl.title || tpl.name}</span>
                      {tpl.source !== 'user' && <span className='astra-v-slash-badge'>内置</span>}
                    </span>
                    <span className='astra-v-slash-desc'>{tpl.description || tpl.content.slice(0, 80)}</span>
                  </span>
                </button>
              )
            })}
            <div className='astra-v-slash-foot'>
              <span>/compact 压缩  ·  /fork 分支  ·  /rewind 回退  ·  /help 全部</span>
              <button
                type='button'
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  setSlashDismissed(true)
                  agentPrompts.setOpen(true)
                }}
              >
                {isLoggedIn ? '管理指令' : '登录后管理'}
              </button>
            </div>
          </div>
        )}
        <textarea
          ref={composerInputRef}
          value={input}
          onChange={(e) => {
            setInput(e.target.value)
            setSlashDismissed(false)
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault()
              if (slashMenuOpen) {
                chooseSlashEntry(slashEntries[slashIndex] || slashEntries[0])
                return
              }
              handleSend()
              return
            }
            if (slashMenuOpen) {
              if (e.key === 'ArrowDown') {
                e.preventDefault()
                setSlashIndex((i) => (i + 1) % slashEntries.length)
              } else if (e.key === 'ArrowUp') {
                e.preventDefault()
                setSlashIndex((i) => (i - 1 + slashEntries.length) % slashEntries.length)
              } else if (e.key === 'Tab') {
                e.preventDefault()
                chooseSlashEntry(slashEntries[slashIndex] || slashEntries[0])
              } else if (e.key === 'Escape') {
                e.preventDefault()
                setSlashDismissed(true)
              }
            }
          }}
          rows={Math.min(6, Math.max(1, input.split('\n').length))}
          placeholder={
            isLoggedIn
              ? '发消息，或描述你要完成的任务…'
              : '发消息…（游客免费体验，输入 / 调出指令）'
          }
          className='astra-v-composer-input'
        />
        <div className='astra-v-composer-row'>
          <button
            type='button'
            title='上传文件 / 图片（支持图片含 SVG、PDF、Word、Excel、PPT、文本）'
            onClick={() => fileInputRef.current?.click()}
            disabled={attBusy}
            className='astra-v-plus-btn'
          >
            {attBusy ? <Loader2 className='h-[17px] w-[17px] animate-spin' /> : <Paperclip className='h-[17px] w-[17px]' />}
          </button>
          <button
            type='button'
            title='斜杠指令（/）'
            onClick={() => {
              if (input.trim()) {
                agentPrompts.setOpen(true)
                return
              }
              setInput('/')
              setSlashDismissed(false)
              window.requestAnimationFrame(() => composerInputRef.current?.focus())
            }}
            className='astra-v-plus-btn astra-v-slash-btn'
          >
            <Command className='h-[16px] w-[16px]' />
          </button>
          <input
            ref={fileInputRef}
            type='file'
            multiple
            accept={ATTACHMENT_ACCEPT}
            className='hidden'
            onChange={(e) => {
              void onPickFiles(e.target.files)
              e.target.value = ''
            }}
          />
          <div className='flex shrink-0 items-center gap-1'>
            <select
              aria-label='会话预设'
              className='h-8 max-w-[120px] rounded-full border border-white/15 bg-transparent px-2 text-xs text-zinc-300 outline-none'
              value=''
              onChange={(e) => {
                const p = chatPresets.find((x) => x.id === e.target.value)
                if (p) applyChatPreset(p)
              }}
            >
              <option value=''>预设{chatPresets.length ? ` (${chatPresets.length})` : ''}</option>
              {chatPresets.map((p) => (
                <option key={p.id} value={p.id}>{p.name}</option>
              ))}
              {chatPresets.length > 0 && <option value='__manage__' disabled>— 已保存 {chatPresets.length} 条 —</option>}
            </select>
            <button
              type='button'
              title='把当前输入与设置保存为预设'
              aria-label='保存当前为预设'
              onClick={saveCurrentPreset}
              className='h-8 rounded-full border border-white/15 px-2 text-xs text-zinc-300 hover:border-white/30'
            >
              存预设
            </button>
            {chatPresets.length > 0 && (
              <button
                type='button'
                title={`删除最近预设：${chatPresets[0].name}`}
                aria-label='删除最近预设'
                onClick={() => deleteChatPreset(chatPresets[0])}
                className='h-8 rounded-full border border-white/15 px-2 text-xs text-zinc-400 hover:border-white/30'
              >
                ×
              </button>
            )}
          </div>
          <ModelPicker
            models={tierData ? tierData.all.map((m) => m.model) : []}
            current={predictedModel?.model || ''}
            onPick={(name) => {
              if (accessMode === 'provider') {
                void selectProviderModel(name).then((r) => {
                  if (!r.ok || !r.data) {
                    showToast(r.message || '切换模型失败')
                    return
                  }
                  setProvider(r.data)
                  if (active) patchConv(active.id, { preferredModel: r.data.model, tier: 'balanced', scenario: undefined })
                })
                return
              }
              if (!active) return
              const info = tierData?.byName[name]
              patchConv(active.id, { preferredModel: name, tier: info?.tier || active.tier, scenario: undefined })
            }}
            footerLabel={accessMode === 'provider' ? '管理接入与重新识别模型' : '查看模型广场与价格'}
            onOpen={() => {
              if (accessMode === 'provider') setProviderOpen(true)
              else window.location.href = '/models'
            }}
          />
          <span className='astra-v-grow' />
          <ToggleChip
            active={active?.deepThink ?? true}
            onClick={() => active && patchConv(active.id, { deepThink: !active.deepThink })}
            icon={<Brain className='h-3.5 w-3.5' />}
            label='深度思考'
            shortLabel='深度'
          />
          <ToggleChip
            active={active?.webSearch ?? false}
            onClick={() => {
              if (!active) return
              const next = !active.webSearch
              patchConv(active.id, { webSearch: next })
              if (next) showToast('已开启联网搜索：发送时会先检索网页，再交给模型回答')
            }}
            icon={<Globe className='h-3.5 w-3.5' />}
            label='联网搜索'
            shortLabel='联网'
          />
          <ToggleChip
            active={Boolean(agentProjects.active)}
            onClick={() => agentProjects.setOpen(true)}
            icon={<Folder className='h-3.5 w-3.5' />}
            label={agentProjects.active ? `项目：${agentProjects.active.name}` : '项目'}
            shortLabel='项目'
          />
          <div className='astra-v-adv-toggle relative shrink-0'>
            <ToggleChip
              active={advOpen}
              onClick={() => setAdvOpen((v) => !v)}
              icon={<Settings2 className='h-3.5 w-3.5' />}
              label='任务选项'
              shortLabel='选项'
              haspopup
              expanded={advOpen}
            />
            {advOpen && active && (
              <>
                <div className='astra-v-adv-backdrop' onClick={() => setAdvOpen(false)} />
                <div className='astra-v-adv-pop' role='dialog' aria-label='任务选项'>
                  <div className='astra-v-adv-head'>
                    <b>任务选项</b>
                    <button type='button' className='astra-v-adv-close' aria-label='关闭任务选项' onClick={() => setAdvOpen(false)}>
                      <X className='h-3.5 w-3.5' />
                    </button>
                  </div>

                  <div className='astra-v-opt-section'>
                    <div className='astra-v-opt-label'>调用方式</div>
                    <div className='astra-v-opt-access'>
                      <ModelAccessSwitch mode={accessMode} onChange={selectAccessMode} />
                      {accessMode === 'provider' && (
                        <button
                          type='button'
                          className='astra-v-opt-link'
                          onClick={() => {
                            setAdvOpen(false)
                            setProviderOpen(true)
                          }}
                        >
                          管理接入
                        </button>
                      )}
                    </div>
                    <small className='astra-v-opt-hint'>
                      {accessMode === 'site' ? '使用站内余额，按量计费' : '使用你配置的 API Key，不扣站内余额'}
                    </small>
                  </div>

                  <div className='astra-v-opt-section'>
                    <label className='astra-v-opt-label' htmlFor='astra-v-agent-mode'>
                      执行权限
                    </label>
                    <select
                      id='astra-v-agent-mode'
                      value={currentPermissionMode}
                      onChange={(e) => patchConv(active.id, { agentPermissionMode: e.target.value })}
                      className='astra-v-opt-input'
                    >
                      {AGENT_MODE_OPTIONS.map((m) => (
                        <option key={m.value} value={m.value}>
                          {AGENT_MODE_LABEL[m.value] || m.label}
                        </option>
                      ))}
                    </select>
                    <small className='astra-v-opt-hint'>
                      {currentPermissionOption?.desc || 'Agent 任务执行时的写入与命令确认方式'}
                    </small>
                  </div>

                  <div className='astra-v-opt-section'>
                    <label className='astra-v-opt-toggle'>
                      <input
                        type='checkbox'
                        checked={Boolean(active.agentGoalMode)}
                        onChange={(e) => patchConv(active.id, { agentGoalMode: e.target.checked })}
                      />
                      <span className='astra-v-opt-toggle-text'>
                        <b>目标模式</b>
                        <small>自动验收：未通过验收不能结束，改动后需重新验证</small>
                      </span>
                    </label>
                    {active.agentGoalMode && (
                      <div className='astra-v-opt-grid'>
                        <input
                          value={active.agentGoal || ''}
                          onChange={(e) => patchConv(active.id, { agentGoal: e.target.value })}
                          placeholder='目标（留空则等同于本次任务描述）'
                          className='astra-v-opt-input'
                        />
                        <textarea
                          value={active.agentAcceptance || ''}
                          onChange={(e) => patchConv(active.id, { agentAcceptance: e.target.value })}
                          rows={2}
                          placeholder='验收标准，例如：单元测试通过；接口返回 200'
                          className='astra-v-opt-input'
                        />
                      </div>
                    )}
                  </div>

                  <div className='astra-v-opt-section'>
                    <label className='astra-v-opt-label' htmlFor='astra-v-agent-allowlist'>
                      额外网络白名单 <span>可选</span>
                    </label>
                    <input
                      id='astra-v-agent-allowlist'
                      value={active.agentAllowlist || ''}
                      onChange={(e) => patchConv(active.id, { agentAllowlist: e.target.value })}
                      placeholder='api.example.com, cdn.example.com'
                      className='astra-v-opt-input'
                    />
                    <small className='astra-v-opt-hint'>默认只允许官方依赖源；访问其他公网 API 时填写域名，逗号或空格分隔</small>
                  </div>

                  <div className='astra-v-opt-section'>
                    <div className='astra-v-opt-label'>对话设置</div>
                    <textarea
                      value={active.systemPrompt}
                      onChange={(e) => patchConv(active.id, { systemPrompt: e.target.value })}
                      rows={2}
                      placeholder='系统提示词（可留空）'
                      className='astra-v-adv-input'
                    />
                    <div className='mb-1 flex justify-between text-[11px]'>
                      <span className='font-medium'>温度</span>
                      <span className='tabular-nums opacity-70'>{active.temperature.toFixed(1)}</span>
                    </div>
                    <input
                      type='range'
                      min={0}
                      max={2}
                      step={0.1}
                      value={active.temperature}
                      onChange={(e) => patchConv(active.id, { temperature: Number(e.target.value) })}
                      className='w-full accent-[#2f66f5]'
                    />
                    <div className='mt-0.5 flex justify-between text-[10px] opacity-60'>
                      <span>更稳定</span>
                      <span>更发散</span>
                    </div>
                  </div>
                </div>
              </>
            )}
          </div>
          <button
            type='button'
            className={cn('astra-v-mobile-tools-btn', taskOptionLabels.length > 0 && 'has-options')}
            onClick={() => setMobileToolsOpen(true)}
            aria-label='打开对话工具'
            aria-haspopup='dialog'
          >
            <Settings2 className='h-[16px] w-[16px]' />
          </button>
          {streamingCount > 0 ? (
            <>
              {(input.trim() || atts.length > 0) && (
                <button
                  type='button'
                  onClick={handleSend}
                  aria-label='加入发送队列'
                  title='加入发送队列（当前回答结束后自动发送）'
                  className='text-foreground-subtle hover:bg-hover hover:text-foreground inline-flex size-8 shrink-0 items-center justify-center rounded-full transition-colors'
                >
                  <Send className='h-3.5 w-3.5' />
                </button>
              )}
              <button type='button' onClick={stopAll} aria-label='停止' className='astra-v-send'>
                <Square className='h-3.5 w-3.5' />
              </button>
            </>
          ) : (
            <button
              type='button'
              onClick={handleSend}
              disabled={!tierData || attBusy || agentPreviewing || compactBusy || (!input.trim() && atts.length === 0)}
              aria-label={agentPreviewing ? '正在评估任务' : '发送'}
              className='astra-v-send'
            >
              {agentPreviewing ? <Loader2 className='h-[16px] w-[16px] animate-spin' /> : <Send className='h-[16px] w-[16px]' />}
            </button>
          )}
        </div>
      </div>

      {accessMode === 'site' && isLoggedIn && predictedModel && !predictedModel.free && inputChars > 0 && (
        <div className='astra-v-composer-estimate'>
          <span>预计本次 <b>{fmtCost(estimatedCost)}</b></span>
          <span>· 余额 <b>¥{balanceCNY?.toFixed(2)}</b></span>
          <RouterLink href='/wallet'>充值</RouterLink>
        </div>
      )}

      {mobileToolsOpen && active && (
        <>
          <div className='astra-v-mobile-tools-backdrop' onClick={() => setMobileToolsOpen(false)} />
          <div className='astra-v-mobile-tools-sheet' role='dialog' aria-modal='true' aria-label='对话工具'>
            <div className='astra-v-mts-head'>
              <b>对话工具</b>
              <button type='button' aria-label='关闭对话工具' onClick={() => setMobileToolsOpen(false)}>
                <X className='h-4 w-4' />
              </button>
            </div>
            <div className='astra-v-mts-list'>
              <button
                type='button'
                className='astra-v-mts-row'
                aria-pressed={Boolean(active.deepThink)}
                onClick={() => patchConv(active.id, { deepThink: !active.deepThink })}
              >
                <Brain className='h-4 w-4' />
                <span><b>深度思考</b><small>让模型先推理再回答</small></span>
                <i className={active.deepThink ? 'on' : ''}>{active.deepThink ? '已开启' : '关闭'}</i>
              </button>
              <button
                type='button'
                className='astra-v-mts-row'
                aria-pressed={Boolean(active.webSearch)}
                onClick={() => {
                  const next = !active.webSearch
                  patchConv(active.id, { webSearch: next })
                  if (next) showToast('已开启联网搜索：发送时会先检索网页，再交给模型回答')
                }}
              >
                <Globe className='h-4 w-4' />
                <span><b>联网搜索</b><small>发送时先检索网页再回答</small></span>
                <i className={active.webSearch ? 'on' : ''}>{active.webSearch ? '已开启' : '关闭'}</i>
              </button>
              <button
                type='button'
                className='astra-v-mts-row'
                onClick={() => {
                  setMobileToolsOpen(false)
                  agentProjects.setOpen(true)
                }}
              >
                <Folder className='h-4 w-4' />
                <span><b>项目</b><small>给这段对话绑定工作区项目</small></span>
                <i className={agentProjects.active ? 'on' : ''}>{agentProjects.active ? agentProjects.active.name : '未选择'}</i>
              </button>
              <button
                type='button'
                className='astra-v-mts-row'
                onClick={() => {
                  setMobileToolsOpen(false)
                  if (input.trim()) {
                    agentPrompts.setOpen(true)
                    return
                  }
                  setInput('/')
                  setSlashDismissed(false)
                  window.requestAnimationFrame(() => composerInputRef.current?.focus())
                }}
              >
                <Command className='h-4 w-4' />
                <span><b>斜杠指令</b><small>压缩上下文、分支、回退或提示词模板</small></span>
                <i>打开</i>
              </button>
              <button
                type='button'
                className='astra-v-mts-row'
                onClick={() => {
                  setMobileToolsOpen(false)
                  setAdvOpen(true)
                }}
              >
                <Settings2 className='h-4 w-4' />
                <span><b>任务选项</b><small>调用方式、执行权限、目标模式与系统提示词</small></span>
                <i className={taskOptionLabels.length > 0 ? 'on' : ''}>{taskOptionLabels.length > 0 ? '已配置' : '默认'}</i>
              </button>
            </div>
          </div>
        </>
      )}

    </div>
  ) : null

  return (
    <WorkspaceShell
      active='chat'
      title={active?.title || '新对话'}
      sidebar={sidebarNode}
      drawerOpen={sidebarOpen}
      onDrawerOpenChange={setSidebarOpen}
      contentClassName='astra-v-content astra-v-content-chat'
    >
      {menuId && <div className='fixed inset-0 z-30' onClick={() => setMenuId(null)} />}

      {site?.announcement && !announceDismissed && (
        <div className='astra-v-announce'>
          <span>{site.announcement}</span>
          <button type='button' aria-label='关闭公告' onClick={() => setAnnounceDismissed(true)}>
            <X className='h-3 w-3' />
          </button>
        </div>
      )}

      <div ref={scrollRef} className='astra-v-chat-scroll astra-scrollbar-none'>
        {!hasMessages ? (
          <div className='astra-v-welcome'>
            <div className='astra-v-welcome-inner'>
              <div className='astra-v-welcome-hero'>
                <div className='astra-v-hero-mark'>
                  <AstraMark className='h-[26px] w-[26px]' />
                </div>
                <h1>{site?.welcomeTitle || '有什么可以帮你？'}</h1>
                <p>{isLoggedIn ? '直接问，或者把任务交给 Agent；代码、文件和资料处理都在同一个对话里完成。' : '登录后即可开始使用 Astra，支持站内余额与自带 API Key。'}</p>
                {isLoggedIn && predictedModel && (
                  <div className='astra-v-onboard' aria-label='模型接入'>
                    <span className='astra-v-onboard-link' title={predictedModel.model}>
                      <Check className='h-3.5 w-3.5' aria-hidden='true' />
                      {accessMode === 'site' ? '站内余额' : '自带密钥'} · {predictedModel.model}
                    </span>
                    {accessMode === 'provider' ? (
                      <button type='button' onClick={() => setProviderOpen(true)} className='astra-v-onboard-link'>
                        管理
                      </button>
                    ) : (
                      <RouterLink href='/wallet' className='astra-v-onboard-link'>
                        余额 ¥{balanceCNY?.toFixed(2) ?? '--'}
                      </RouterLink>
                    )}
                  </div>
                )}
              </div>

              <div className='astra-v-welcome-composer'>{providerGateNode || composerNode}</div>
              {dataError && (
                <button type='button' onClick={loadTiers} className='mx-auto mt-3 block text-xs text-red-500 underline'>
                  加载站内模型失败，点击重试
                </button>
              )}

              {active && isLoggedIn && (
                <div className='astra-v-suggest'>
                  <div className='astra-v-suggest-label'>试试这样</div>
                  <div className='astra-v-suggest-grid'>
                    {[
                      { icon: Zap, label: '快速问答', hint: '直接问任何问题', prompt: '帮我用三句话解释一下什么是缓存命中' },
                      { icon: Code2, label: '写代码', hint: '脚本、数据处理、排错', prompt: '写一个 Python 脚本，统计当前目录下所有文件大小并排序输出' },
                      { icon: Brain, label: '分析文件', hint: '上传 CSV / 文档生成报告', prompt: '帮我分析一份数据并生成 Markdown 报告' },
                      { icon: PenLine, label: '写作润色', hint: '文案、总结、改写', prompt: '把下面这段内容整理成清晰、自然的要点：' },
                    ].map((it) => {
                      const Icon = it.icon
                      return (
                        <button
                          key={it.label}
                          type='button'
                          onClick={() => {
                            setInput(it.prompt)
                            window.requestAnimationFrame(() => composerInputRef.current?.focus())
                          }}
                          className='astra-v-sg'
                        >
                          <span className='astra-v-sg-top'>
                            <Icon className='h-4 w-4' />
                            <b>{it.label}</b>
                          </span>
                          <small>{it.hint}</small>
                        </button>
                      )
                    })}
                  </div>
                </div>
              )}
            </div>
          </div>
        ) : (
          <div className='astra-v-thread'>
            <div className='astra-v-thread-inner'>
              {active!.forkedFromTitle && (
                <div className='astra-v-fork-banner'>
                  <GitBranch className='h-3.5 w-3.5' />
                  自「{active!.forkedFromTitle}」{active!.forkedFromTurn ? `第 ${active!.forkedFromTurn} 轮` : ''}创建的分支
                </div>
              )}
              {active && active.summary && contextCutoffIndex(active) >= 0 && (
                <ContextSummaryCard
                  conv={active}
                  busy={compactBusy}
                  onRecompact={() => recompactConv(active)}
                  onClear={() => clearSummary(active.id)}
                />
              )}
              {compactBusy && compactProgress && (
                <div className='astra-v-compact-progress'>
                  <Loader2 className='h-3.5 w-3.5 animate-spin' />
                  {compactProgress}
                </div>
              )}
              {active!.turns.map((t, idx) => (
                <TurnView
                  key={t.id}
                  turn={t}
                  conv={active!}
                  tierData={tierData}
                  isLast={idx === active!.turns.length - 1}
                  busy={streamingCount > 0}
                  onRetry={retryReply}
                  onRetryFree={isLoggedIn ? retryFree : undefined}
                  onRegenerate={retryReply}
                  onDownloadAgent={downloadAgentArtifact}
                  onAgentResult={syncAgentTurnResult}
                  onToast={showToast}
                  onForkTurn={(turnId) => active && forkFrom(active, turnId)}
                  onRewindTurn={(turnId) => active && rewindTo(active, turnId)}
                />
              ))}
            </div>
          </div>
        )}
      </div>

      {hasMessages && <div className='astra-v-composer-dock'>{providerGateNode || composerNode}</div>}

      {comparePickerOpen && tierData && active && (
        <ComparePicker
          tierData={tierData}
          initial={active.compareModels}
          isLoggedIn={isLoggedIn}
          onCancel={() => setComparePickerOpen(false)}
          onConfirm={confirmCompare}
        />
      )}

      <ProviderSettingsModal
        open={providerOpen}
        config={provider}
        onClose={() => setProviderOpen(false)}
        onToast={showToast}
        onSaved={(cfg) => {
          setProvider(cfg)
          if (accessMode === 'provider' && cfg.model && active) {
            patchConv(active.id, { preferredModel: cfg.model, tier: 'balanced', scenario: undefined })
          }
        }}
      />
      <ConfirmHost />
      <ZCodeCommandPalette
        open={commandOpen}
        onOpenChange={setCommandOpen}
        conversations={convs}
        activeId={activeId}
        isAdmin={Number(user?.role || 0) >= 10}
        onNewChat={() => { newChat(); setSidebarOpen(false) }}
        onSelectConv={(id) => { selectConv(id); setSidebarOpen(false) }}
        onOpenMemory={() => memory.setOpen(true)}
        onOpenSkills={() => agentSkills.setOpen(true)}
        onOpenPrompts={() => agentPrompts.setOpen(true)}
      />
      <MemoryPanel state={memory} />
      <AgentSkillsPanel state={agentSkills} />
      <AgentPromptsPanel state={agentPrompts} />
      {agentProjects.open && <AgentProjectModal state={agentProjects} onClose={() => agentProjects.setOpen(false)} />}
      <SystemCommandsHelp open={commandHelpOpen} onClose={() => setCommandHelpOpen(false)} promptCount={promptTemplates.length} />

      {importPrompt && (
        <div className='fixed inset-0 z-[70] flex items-center justify-center bg-black/30 p-4'>
          <div className='w-full max-w-md rounded-2xl bg-card p-5 shadow-2xl'>
            <div className='text-base font-semibold text-foreground'>导入之前的游客对话？</div>
            <p className='mt-2 text-sm leading-relaxed text-muted-foreground'>
              登录后对话会自动同步到云端。检测到本地有 {importPrompt.convs.length} 条游客对话，默认只导入当前对话，也可以全部导入或暂不导入。
            </p>
            <div className='mt-3 rounded-xl border border-border bg-muted/40 px-3 py-2 text-xs text-muted-foreground'>
              当前对话：
              <span className='font-medium text-foreground'>
                {importPrompt.convs.find((c) => c.id === importPrompt.activeId)?.title || '未命名对话'}
              </span>
            </div>
            <div className='mt-4 flex flex-col gap-2'>
              <button
                type='button'
                disabled={importBusy}
                onClick={() => void finishGuestImport('current')}
                className='rounded-xl bg-primary px-4 py-2.5 text-sm text-primary-foreground hover:bg-primary/90 disabled:opacity-40'
              >
                {importBusy ? '正在导入…' : '只导入当前对话（推荐）'}
              </button>
              <button
                type='button'
                disabled={importBusy}
                onClick={() => void finishGuestImport('all')}
                className='rounded-xl border border-border px-4 py-2.5 text-sm text-foreground hover:bg-muted/60 disabled:opacity-40'
              >
                导入全部 {importPrompt.convs.length} 条对话
              </button>
              <button
                type='button'
                disabled={importBusy}
                onClick={() => void finishGuestImport('none')}
                className='px-4 py-1.5 text-xs text-muted-foreground/70 hover:text-foreground disabled:opacity-40'
              >
                暂不导入，保留在本地
              </button>
            </div>
          </div>
        </div>
      )}

      {changelogOpen && (
        <div
          className='fixed inset-0 z-[80] flex items-center justify-center bg-black/30 p-4'
          onClick={() => setChangelogOpen(false)}
        >
          <div
            className='flex max-h-[80vh] w-full max-w-lg flex-col rounded-2xl bg-card p-5 shadow-2xl'
            onClick={(e) => e.stopPropagation()}
          >
            <div className='flex items-center justify-between gap-2'>
              <div className='text-base font-semibold text-foreground'>
                更新日志
                {site?.version ? <span className='ml-2 text-xs font-normal text-muted-foreground/70'>{site.version.startsWith('v') ? site.version : `v${site.version}`}</span> : null}
              </div>
              <button
                type='button'
                aria-label='关闭更新日志'
                onClick={() => setChangelogOpen(false)}
                className='rounded-lg p-1 text-muted-foreground/70 hover:bg-accent hover:text-foreground'
              >
                <X className='h-4 w-4' />
              </button>
            </div>
            <div className='mt-3 flex-1 overflow-y-auto whitespace-pre-wrap text-sm leading-relaxed text-foreground'>
              {site?.updateLog || '暂无更新日志'}
            </div>
          </div>
        </div>
      )}

      <Dialog
        open={!!sidebarDialog}
        onOpenChange={(open) => {
          if (!open) setSidebarDialog(null)
        }}
      >
        <DialogContent className='sm:max-w-[400px]'>
          {sidebarDialog?.kind === 'confirm' ? (
            <>
              <DialogHeader>
                <DialogTitle className='text-ui-lg font-semibold'>{sidebarDialog.title}</DialogTitle>
                <DialogDescription className='text-ui-caption text-foreground-subtle'>
                  {sidebarDialog.description}
                </DialogDescription>
              </DialogHeader>
              <DialogFooter className='mt-2'>
                <Button type='button' variant='outline' onClick={() => setSidebarDialog(null)}>
                  取消
                </Button>
                <Button
                  type='button'
                  className='bg-destructive text-white hover:bg-destructive/90'
                  onClick={() => {
                    const run = sidebarDialog.onConfirm
                    setSidebarDialog(null)
                    run()
                  }}
                >
                  {sidebarDialog.confirmLabel}
                </Button>
              </DialogFooter>
            </>
          ) : sidebarDialog?.kind === 'delete' ? (
            <>
              <DialogHeader>
                <DialogTitle className='text-ui-lg font-semibold'>删除对话</DialogTitle>
                <DialogDescription className='text-ui-caption text-foreground-subtle'>
                  删除「{sidebarDialog.conv.title || '新对话'}」后不可恢复。
                </DialogDescription>
              </DialogHeader>
              <DialogFooter className='mt-2'>
                <Button type='button' variant='outline' onClick={() => setSidebarDialog(null)}>
                  取消
                </Button>
                <Button
                  type='button'
                  className='bg-destructive text-white hover:bg-destructive/90'
                  onClick={() => confirmDeleteConv(sidebarDialog.conv.id)}
                >
                  删除
                </Button>
              </DialogFooter>
            </>
          ) : (
            <form
              onSubmit={(e) => {
                e.preventDefault()
                submitSidebarDialog()
              }}
            >
              <DialogHeader>
                <DialogTitle className='text-ui-lg font-semibold'>
                  {sidebarDialog?.kind === 'folder' ? '移动到文件夹' : '重命名对话'}
                </DialogTitle>
                <DialogDescription className='text-ui-caption text-foreground-subtle'>
                  {sidebarDialog?.kind === 'folder'
                    ? '留空表示不分类；最多 20 个字符。'
                    : '用于在最近对话列表中识别这段会话。'}
                </DialogDescription>
              </DialogHeader>
              <Input
                autoFocus
                value={dialogValue}
                onChange={(e) => setDialogValue(e.target.value)}
                maxLength={sidebarDialog?.kind === 'folder' ? 20 : 60}
                placeholder={sidebarDialog?.kind === 'folder' ? '例如：工作 / 学习（留空取消分类）' : '输入对话名称'}
                className='mt-3 h-9'
              />
              <DialogFooter className='mt-4'>
                <Button type='button' variant='outline' onClick={() => setSidebarDialog(null)}>
                  取消
                </Button>
                <Button type='submit'>{sidebarDialog?.kind === 'folder' ? '移动' : '保存'}</Button>
              </DialogFooter>
            </form>
          )}
        </DialogContent>
      </Dialog>

      {toast && (
        <div className='pointer-events-none fixed bottom-24 left-1/2 z-[60] -translate-x-1/2 rounded-full bg-foreground/90 px-4 py-1.5 text-xs text-background shadow-lg'>
          {toast}
        </div>
      )}
    </WorkspaceShell>
  )
}

void ModelQuickPicker;
void TierBar;
