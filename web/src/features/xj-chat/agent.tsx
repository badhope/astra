import {
  Bot,
  Check,
  ChevronDown,
  Download,
  Eye,
  FileText,
  Loader2,
  Send,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  Square,
  Wrench,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'

import { getFreshAuthHeaders } from '@/lib/api'
import { Markdown } from '@/components/ui/markdown'
import { cn } from '@/lib/utils'

import type { Attachment } from './types'

export interface AgentStep {
  index: number
  model?: string
  thought: string
  action: string
  input: string
  output: string
  duration_ms: number
  prompt_tokens?: number
  completion_tokens?: number
  cached_tokens?: number
  images?: string[]
  at: number
}

export interface AgentArtifact {
  name: string
  size: number
  step?: number
}

export interface AgentAttachmentMeta {
  id?: string
  kind: 'image' | 'text' | string
  name: string
  size?: number
  /** 0 表示首次任务，1..N 表示第 N 条追加要求 */
  followup_index?: number
}

export interface AgentArtifactPreview {
  name: string
  size: number
  kind: 'text' | 'image' | 'binary'
  text?: string
  dataUrl?: string
  truncated?: boolean
  language?: string
}

export interface AgentPendingApproval {
  kind?: 'question' | 'approval' | string
  step: number
  thought: string
  action: string
  input: string
  name?: string
  question?: string
  options?: string[]
  requested_at?: number
}

export interface AgentSubtask {
  id: number
  prompt: string
  role?: string
  role_label?: string
  mode: 'read' | 'write' | string
  status: string
  result: string
  error: string
  step_count: number
  steps?: AgentStep[]
  isolated?: boolean
  background?: boolean
  workflow?: string
  phase?: string
  changed_files?: number
  files?: string[]
  conflicts?: string[]
  duration_ms?: number
  created_at: number
  finished_at?: number
}

export interface AgentProjectHooks {
  digest: string
  count: number
  events: string[]
  trusted: boolean
}

export interface AgentPlanItem {
  step: string
  status: 'pending' | 'in_progress' | 'completed' | string
}

export interface AgentTraceAction {
  calls: number
  failed: number
  duration_ms: number
}

export interface AgentTraceSummary {
  started_at?: number
  finished_at?: number
  duration_ms: number
  steps_total: number
  model_calls: number
  tool_calls: number
  failed_tool_calls: number
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  cached_tokens: number
  cache_hit_rate: number
  tool_duration_ms: number
  actions?: Record<string, AgentTraceAction>
  cost_quota: number
  cost_cny: number
}

export interface AgentTraceEvent {
  id: number
  kind: string
  payload: Record<string, unknown>
  duration_ms: number
  created_at: number
}

export interface AgentTraceData {
  task_id: number
  status: string
  summary: AgentTraceSummary
  events: AgentTraceEvent[]
  plan?: AgentPlanItem[]
}

export interface AgentArtifactVersion {
  version: string
  size: number
  sha256: string
  created_at: number
  current: boolean
}

export interface AgentArtifactDiff {
  name: string
  from_version: string
  to_version: string
  diff: string
  added: number
  deleted: number
  message?: string
}

export interface AgentCheckpointSummary {
  id: string
  step: number
  action: string
  label: string
  created_at: number
  file_count: number
  total_bytes: number
  complete: boolean
  digest?: string
}

export interface AgentCheckpointDiffFile {
  path: string
  status: 'added' | 'modified' | 'deleted' | string
  added: number
  deleted: number
  old_size: number
  new_size: number
  binary: boolean
  diff: string
}

export interface AgentCheckpointDiff {
  from: string
  to: string
  changed_files: number
  added: number
  deleted: number
  files: AgentCheckpointDiffFile[]
  truncated: boolean
}

export interface AgentSkillFile {
  path: string
  content: string
  size?: number
}

export interface AgentUserSkill {
  id: number
  name: string
  description: string
  content: string
  files?: AgentSkillFile[]
  source: 'user' | 'server' | string
  readonly?: boolean
  created_at?: number
  updated_at?: number
}

export interface AgentPromptTemplate {
  id: number
  name: string
  title: string
  description: string
  content: string
  source: 'user' | 'builtin' | string
  builtin?: boolean
  readonly?: boolean
  created_at?: number
  updated_at?: number
}

export interface AgentPromptLimits {
  max_count: number
  max_name: number
  max_title: number
  max_desc: number
  max_content: number
  user_count: number
  builtin_count: number
}

export interface AgentSkillLimits {
  max_count: number
  max_name: number
  max_description: number
  max_content: number
  max_files?: number
  max_file_content?: number
  max_files_total?: number
  user_count: number
}

export interface AgentTask {
  id: number
  title: string
  prompt: string
  model: string
  group: string
  route?: { planner: string; executor: string; reason?: string; planner_channels?: number; executor_channels?: number }
  project_id?: number
  project_name?: string
  permission_mode?: string
  goal_mode?: boolean
  goal?: string
  acceptance_criteria?: string
  network_allowlist?: string[]
  goal_status?: string
  verification?: { passed?: boolean; summary?: string; checks?: Array<{ criterion: string; passed: boolean; evidence: string }> }
  pending_approval?: AgentPendingApproval
  status: 'queued' | 'running' | 'waiting_approval' | 'done' | 'failed' | 'stopped' | string
  result: string
  error: string
  artifacts: AgentArtifact[]
  step_count: number
  cost_quota: number
  max_steps?: number
  max_cost_quota?: number
  resume_count?: number
  followups?: string[]
  attachments?: AgentAttachmentMeta[]
  granted_tools?: string[]
  can_followup?: boolean
  created_at: number
  updated_at: number
  finished_at?: number
  steps?: AgentStep[]
  subtasks?: AgentSubtask[]
  project_hooks?: AgentProjectHooks
  trusted_hooks_digest?: string
  plan?: AgentPlanItem[]
  can_resume?: boolean
  trace?: AgentTraceSummary
  comment_count?: number
}

export interface AgentStreamStatus {
  task_id: number
  status: string
  step_count?: number
  cost_quota?: number
  error?: string
  result?: string
  finished_at?: number
  updated_at?: number
  pending_approval?: AgentPendingApproval
  plan?: AgentPlanItem[]
  can_resume?: boolean
  can_followup?: boolean
  followups?: string[]
  trace?: AgentTraceSummary
}

export interface AgentLiveTool {
  index: number
  id?: string
  name?: string
  arguments?: string
}

export interface AgentLiveState {
  task_id: number
  seq: number
  step: number
  model?: string
  content: string
  reasoning: string
  tools: AgentLiveTool[]
  done?: boolean
}

export interface AgentLiveEvent {
  task_id: number
  seq: number
  type: 'model_start' | 'delta' | 'model_done'
  step?: number
  model?: string
  channel?: 'reasoning' | 'content' | 'tool'
  text?: string
  tool_index?: number
  tool_id?: string
  tool_name?: string
  duration_ms?: number
  content_chars?: number
  reasoning_chars?: number
  tool_calls?: number
}

export interface AgentStreamHandlers {
  onSnapshot?: (task: AgentTask) => void
  onStep?: (data: { task_id: number; step: AgentStep }) => void
  onArtifact?: (data: { task_id: number; artifact: AgentArtifact }) => void
  onStatus?: (data: AgentStreamStatus) => void
  onApproval?: (data: { task_id: number; approval: AgentPendingApproval }) => void
  onPlan?: (data: { task_id: number; plan: AgentPlanItem[] }) => void
  onLiveSnapshot?: (state: AgentLiveState) => void
  onLive?: (event: AgentLiveEvent) => void
  onEnd?: (data: { task_id: number; status: string }) => void
}

export interface AgentPreview {
  free: boolean
  byok?: boolean
  est_steps: number
  max_steps: number
  est_cost_cny: number
  max_cost_cny: number
  max_cap_cny: number
  tools: string[]
  balance_cny: number
  enough_balance: boolean
  note: string
}

async function authHeaders(json = false): Promise<Record<string, string>> {
  let h: Record<string, string> = {}
  try {
    h = await Promise.race([
      getFreshAuthHeaders(),
      new Promise<Record<string, string>>((_, reject) => window.setTimeout(() => reject(new Error('auth timeout')), 7000)),
    ])
  } catch {
    // ignore: request still runs and returns a clear error instead of hanging forever
  }
  return json ? { ...h, 'Content-Type': 'application/json' } : h
}

export async function agentJson<T>(path: string, init?: RequestInit): Promise<{ ok: boolean; data?: T; message?: string; status?: number }> {
  try {
    const headers = await authHeaders(Boolean(init?.body))
    const res = await fetch(path, { ...init, headers: { ...headers, ...(init?.headers || {}) } })
    let j: Record<string, unknown> = {}
    try {
      j = (await res.json()) as Record<string, unknown>
    } catch {
      // ignore
    }
    if (!res.ok || j.success === false) {
      return { ok: false, message: String(j.message || `请求失败（${res.status}）`), status: res.status }
    }
    return { ok: true, data: j.data as T, status: res.status }
  } catch {
    return { ok: false, message: '网络异常，请稍后再试' }
  }
}

function fmtCost(q: number): string {
  const cny = (q / 500000) * 7.3
  if (!cny) return '¥0'
  if (cny < 0.01) return '¥' + cny.toFixed(4)
  return '¥' + cny.toFixed(2)
}

function fmtSize(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

export const ACTION_LABEL: Record<string, string> = {
  web_search: '联网搜索',
  fetch_url: '读取网页',
  load_skill: '读取技能',
  read_skill_file: '读取技能文件',
  list_files: '查看文件',
  read_file: '读取文件',
  search_files: '搜索文件',
  read_pdf: '读取 PDF',
  read_image: '查看图片',
  browser_open: '打开网页',
  browser_snapshot: '查看页面',
  browser_click: '点击页面',
  browser_fill: '填写页面',
  browser_scroll: '滚动页面',
  browser_screenshot: '网页截图',
  browser_close: '关闭网页',
  run_python: '运行代码',
  run_command: '执行命令',
  task_output: '查看后台输出',
  task_stop: '停止后台任务',
  write_file: '生成文件',
  apply_patch: '应用补丁',
  update_plan: '更新计划',
  ask_user_question: '向你提问',
  spawn_subagent: '子 Agent',
  finish: '完成答复',
  mcp_search_tools: '搜索 MCP 工具',
  mcp_call_tool: '调用 MCP 工具',
  mcp_resource: '读取 MCP 资源',
}

export function agentActionLabel(action: string): string {
  if (ACTION_LABEL[action]) return ACTION_LABEL[action]
  if (action.startsWith('mcp__')) return `MCP · ${action.split('__').slice(2).join('__') || action}`
  return action
}

export const AGENT_MODE_OPTIONS = [
  { value: 'plan', label: '计划模式', desc: '只读分析与规划，不改文件、不执行命令' },
  { value: 'guarded', label: '变更前确认', desc: '写文件或运行命令前先征求你的同意' },
  { value: 'edit', label: '仅编辑文件', desc: '可读写文件，不执行命令或代码' },
  { value: 'build', label: '完全访问', desc: '自动读写文件并执行命令，不再逐项确认' },
] as const

export const AGENT_MODE_LABEL: Record<string, string> = {
  build: '完全访问',
  guarded: '变更前确认',
  yolo: '自动批准',
  edit: '仅编辑文件',
  plan: '计划模式',
}


function notifyAgentFinished(task: AgentTask) {
  try {
    if (typeof window === 'undefined' || !('Notification' in window)) return
    if (Notification.permission !== 'granted') return
    const title =
      task.status === 'done' ? 'Agent 任务已完成' : task.status === 'stopped' ? 'Agent 任务已停止' : 'Agent 任务失败'
    new Notification(title, {
      body: task.title || task.prompt || `任务 #${task.id}`,
      icon: '/icons/icon-192.png',
      tag: `xj-agent-${task.id}`,
    })
  } catch {
    // ignore
  }
}

export function requestAgentNotificationPermission() {
  try {
    if (typeof window !== 'undefined' && 'Notification' in window && Notification.permission === 'default') {
      void Notification.requestPermission()
    }
  } catch {
    // ignore
  }
}

let lastApprovalNotifyKey = ''
export function notifyAgentApproval(task: AgentTask) {
  try {
    if (typeof window === 'undefined' || !('Notification' in window)) return
    if (Notification.permission !== 'granted') return
    const pa = task.pending_approval
    const key = `${task.id}:${pa?.step || 0}:${pa?.action || ''}`
    if (key === lastApprovalNotifyKey) return
    lastApprovalNotifyKey = key
    const action = pa ? agentActionLabel(pa.action) : '下一步操作'
    new Notification('Agent 等待你审批', {
      body: `${task.title || task.prompt || `任务 #${task.id}`} · 想执行「${action}」`,
      icon: '/icons/icon-192.png',
      tag: `xj-agent-approval-${task.id}`,
    })
  } catch {
    // ignore
  }
}

// ---- Agent 用户技能与项目 Hooks 信任 API
export async function listAgentSkills(): Promise<{ ok: boolean; items?: AgentUserSkill[]; limits?: AgentSkillLimits; message?: string }> {
  const r = await agentJson<{ items: AgentUserSkill[]; limits: AgentSkillLimits }>('/api/xj/agent/skills')
  if (!r.ok || !r.data) return { ok: false, message: r.message || '读取技能失败' }
  return { ok: true, items: r.data.items || [], limits: r.data.limits }
}

export async function saveAgentSkill(payload: {
  name: string
  description: string
  content: string
  files?: Array<{ path: string; content: string }>
}): Promise<{ ok: boolean; skill?: AgentUserSkill; message?: string }> {
  const r = await agentJson<AgentUserSkill>('/api/xj/agent/skills', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
  if (!r.ok || !r.data) return { ok: false, message: r.message || '保存技能失败' }
  return { ok: true, skill: r.data }
}

export async function listAgentPrompts(): Promise<{ ok: boolean; items?: AgentPromptTemplate[]; limits?: AgentPromptLimits; message?: string }> {
  const r = await agentJson<{ items: AgentPromptTemplate[]; limits: AgentPromptLimits }>('/api/xj/agent/prompts')
  if (!r.ok || !r.data) return { ok: false, message: r.message || '读取指令失败' }
  return { ok: true, items: r.data.items || [], limits: r.data.limits }
}

export async function createAgentPrompt(payload: { name: string; title: string; description: string; content: string }): Promise<{ ok: boolean; template?: AgentPromptTemplate; message?: string }> {
  const r = await agentJson<{ template: AgentPromptTemplate }>('/api/xj/agent/prompts', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
  if (!r.ok || !r.data?.template) return { ok: false, message: r.message || '保存指令失败' }
  return { ok: true, template: r.data.template }
}

export async function updateAgentPrompt(id: number, payload: { name: string; title: string; description: string; content: string }): Promise<{ ok: boolean; template?: AgentPromptTemplate; message?: string }> {
  const r = await agentJson<{ template: AgentPromptTemplate }>(`/api/xj/agent/prompts/${id}`, {
    method: 'PUT',
    body: JSON.stringify(payload),
  })
  if (!r.ok || !r.data?.template) return { ok: false, message: r.message || '保存指令失败' }
  return { ok: true, template: r.data.template }
}

export async function deleteAgentPrompt(id: number): Promise<{ ok: boolean; message?: string }> {
  const r = await agentJson<unknown>(`/api/xj/agent/prompts/${id}`, { method: 'DELETE' })
  return { ok: r.ok, message: r.message }
}

export async function deleteAgentSkill(id: number): Promise<{ ok: boolean; message?: string }> {
  const r = await agentJson<unknown>(`/api/xj/agent/skills/${id}`, { method: 'DELETE' })
  return { ok: r.ok, message: r.message }
}

export async function setAgentHooksTrust(
  taskId: number,
  digest: string,
  trusted: boolean
): Promise<{ ok: boolean; task?: AgentTask; message?: string; digest?: string }> {
  const r = await agentJson<{ digest?: string }>(`/api/xj/agent/tasks/${taskId}/trust-hooks`, {
    method: 'POST',
    body: JSON.stringify({ digest, trusted }),
  })
  if (!r.ok) return { ok: false, message: r.message || '更新 Hooks 信任失败', digest: r.data?.digest }
  const fresh = await agentJson<AgentTask>(`/api/xj/agent/tasks/${taskId}`)
  return { ok: true, task: fresh.ok ? fresh.data : undefined }
}

function agentAttachmentPayload(attachments?: Attachment[]): Array<Record<string, unknown>> {
  return (attachments || []).map((a) => ({
    id: a.id,
    kind: a.kind,
    name: a.name,
    data_url: a.kind === 'image' ? a.dataUrl : undefined,
    text: a.kind === 'text' ? a.text : undefined,
    size: a.size,
  }))
}

// ---- 主聊天直接调用的 Agent API（不启动独立任务列表轮询）
export async function previewAgentTask(
  prompt: string,
  model: string,
  group: string,
  accessMode?: 'site' | 'provider'
): Promise<{ ok: boolean; preview?: AgentPreview; message?: string }> {
  const r = await agentJson<AgentPreview>('/api/xj/agent/preview', {
    method: 'POST',
    body: JSON.stringify({ prompt, model, group, ...(accessMode ? { access_mode: accessMode } : {}) }),
  })
  if (!r.ok || !r.data) return { ok: false, message: r.message || '任务评估失败' }
  return { ok: true, preview: r.data }
}

/** 订阅任务级 SSE 事件流；断线重连时服务端会重新发 snapshot。 */
export async function streamAgentTask(
  taskId: number,
  handlers: AgentStreamHandlers,
  signal?: AbortSignal
): Promise<void> {
  const headers = await authHeaders()
  const res = await fetch(`/api/xj/agent/tasks/${taskId}/stream`, { headers, signal, cache: 'no-store' })
  if (!res.ok || !res.body) {
    throw new Error(`任务事件流连接失败（${res.status}）`)
  }
  const reader = res.body.getReader()
  const decoder = new TextDecoder()
  let buf = ''
  const dispatch = (chunk: string) => {
    let event = 'message'
    const dataLines: string[] = []
    for (const line of chunk.split('\n')) {
      if (!line || line.startsWith(':')) continue
      if (line.startsWith('event:')) event = line.slice(6).trim()
      else if (line.startsWith('data:')) dataLines.push(line.slice(5).trimStart())
    }
    if (!dataLines.length) return
    let data: unknown
    try {
      data = JSON.parse(dataLines.join('\n'))
    } catch {
      return
    }
    if (!data || typeof data !== 'object') return
    switch (event) {
      case 'snapshot':
        handlers.onSnapshot?.(data as AgentTask)
        break
      case 'step':
        handlers.onStep?.(data as { task_id: number; step: AgentStep })
        break
      case 'artifact':
        handlers.onArtifact?.(data as { task_id: number; artifact: AgentArtifact })
        break
      case 'status':
        handlers.onStatus?.(data as AgentStreamStatus)
        break
      case 'approval_required':
        handlers.onApproval?.(data as { task_id: number; approval: AgentPendingApproval })
        break
      case 'plan':
        handlers.onPlan?.(data as { task_id: number; plan: AgentPlanItem[] })
        break
      case 'live_snapshot':
        handlers.onLiveSnapshot?.(data as AgentLiveState)
        break
      case 'live':
        handlers.onLive?.(data as AgentLiveEvent)
        break
      case 'end':
        handlers.onEnd?.(data as { task_id: number; status: string })
        break
      default:
        break
    }
  }
  try {
    for (;;) {
      const { value, done } = await reader.read()
      if (done) break
      buf += decoder.decode(value, { stream: true })
      buf = buf.replace(/\r\n/g, '\n')
      let cut = buf.indexOf('\n\n')
      while (cut >= 0) {
        const chunk = buf.slice(0, cut)
        buf = buf.slice(cut + 2)
        dispatch(chunk)
        cut = buf.indexOf('\n\n')
      }
    }
    buf += decoder.decode()
    buf = buf.replace(/\r\n/g, '\n')
    if (buf.trim()) dispatch(buf)
  } finally {
    try {
      reader.releaseLock()
    } catch {
      // ignore
    }
  }
}

function notifyAgentQueueChanged() {
  if (typeof window !== 'undefined') window.dispatchEvent(new Event('xj-agent-queue-changed'))
}

export async function startAgentTask(
  prompt: string,
  model: string,
  group: string,
  title: string | undefined,
  maxCost?: number,
  permissionMode = 'build',
  attachments?: Attachment[],
  projectId?: number,
  accessMode?: 'site' | 'provider',
  goalMode?: boolean,
  goal?: string,
  acceptanceCriteria?: string,
  networkAllowlist?: string[]
): Promise<{ ok: boolean; task?: AgentTask; message?: string; status?: number }> {
  const r = await agentJson<AgentTask>('/api/xj/agent/tasks', {
    method: 'POST',
    body: JSON.stringify({
      prompt,
      model,
      group,
      title,
      confirmed: true,
      max_cost: maxCost || 0,
      permission_mode: permissionMode,
      attachments: agentAttachmentPayload(attachments),
      project_id: projectId || 0,
      ...(accessMode ? { access_mode: accessMode } : {}),
      ...(goalMode ? { goal_mode: true, goal: goal || '', acceptance_criteria: acceptanceCriteria || '' } : {}),
      ...(networkAllowlist && networkAllowlist.length > 0 ? { network_allowlist: networkAllowlist } : {}),
    }),
  })
  if (!r.ok || !r.data) return { ok: false, message: r.message || '任务创建失败', status: r.status }
  notifyAgentQueueChanged()
  return { ok: true, task: r.data }
}

export async function stopAgentTask(id: number): Promise<{ ok: boolean; task?: AgentTask; message?: string }> {
  const r = await agentJson<AgentTask>(`/api/xj/agent/tasks/${id}/stop`, { method: 'POST' })
  if (!r.ok || !r.data) return { ok: false, message: r.message || '停止失败' }
  notifyAgentQueueChanged()
  return { ok: true, task: r.data }
}

export async function resolveAgentApproval(
  id: number,
  decision: 'approve' | 'deny',
  remember = false
): Promise<{ ok: boolean; task?: AgentTask; message?: string }> {
  const r = await agentJson<AgentTask>(`/api/xj/agent/tasks/${id}/approval`, {
    method: 'POST',
    body: JSON.stringify({ decision, remember }),
  })
  if (!r.ok || !r.data) return { ok: false, message: r.message || '审批失败' }
  notifyAgentQueueChanged()
  return { ok: true, task: r.data }
}

export async function answerAgentTask(id: number, answer: string): Promise<{ ok: boolean; task?: AgentTask; message?: string }> {
  const r = await agentJson<AgentTask>(`/api/xj/agent/tasks/${id}/answer`, {
    method: 'POST',
    body: JSON.stringify({ answer }),
  })
  if (!r.ok || !r.data) return { ok: false, message: r.message || '提交回答失败' }
  notifyAgentQueueChanged()
  return { ok: true, task: r.data }
}

export async function steerAgentTask(id: number, prompt: string): Promise<{ ok: boolean; task?: AgentTask; message?: string }> {
  const r = await agentJson<AgentTask>(`/api/xj/agent/tasks/${id}/steer`, {
    method: 'POST',
    body: JSON.stringify({ prompt }),
  })
  if (!r.ok || !r.data) return { ok: false, message: r.message || '提交中途要求失败' }
  return { ok: true, task: r.data }
}

export async function resumeAgentTask(
  id: number,
  extraSteps = 10
): Promise<{ ok: boolean; task?: AgentTask; message?: string; status?: number }> {
  const r = await agentJson<AgentTask>(`/api/xj/agent/tasks/${id}/resume`, {
    method: 'POST',
    body: JSON.stringify({ extra_steps: extraSteps }),
  })
  if (!r.ok || !r.data) return { ok: false, message: r.message || '续跑失败', status: r.status }
  notifyAgentQueueChanged()
  return { ok: true, task: r.data }
}

export async function followupAgentTask(
  id: number,
  prompt: string,
  extraSteps = 10,
  permissionMode?: string,
  attachments?: Attachment[]
): Promise<{ ok: boolean; task?: AgentTask; message?: string; status?: number }> {
  const body: Record<string, unknown> = { prompt, extra_steps: extraSteps }
  if (permissionMode) body.permission_mode = permissionMode
  if (attachments && attachments.length) body.attachments = agentAttachmentPayload(attachments)
  const r = await agentJson<AgentTask>(`/api/xj/agent/tasks/${id}/followup`, {
    method: 'POST',
    body: JSON.stringify(body),
  })
  if (!r.ok || !r.data) return { ok: false, message: r.message || '提交追加要求失败', status: r.status }
  notifyAgentQueueChanged()
  return { ok: true, task: r.data }
}

export async function getAgentTaskTrace(id: number): Promise<{ ok: boolean; data?: AgentTraceData; message?: string }> {
  const r = await agentJson<AgentTraceData>(`/api/xj/agent/tasks/${id}/trace`)
  if (!r.ok || !r.data) return { ok: false, message: r.message || '运行详情加载失败' }
  return { ok: true, data: r.data }
}

export async function listAgentArtifactVersions(
  taskId: number,
  name: string
): Promise<{ ok: boolean; versions?: AgentArtifactVersion[]; message?: string }> {
  const r = await agentJson<{ name: string; versions: AgentArtifactVersion[] }>(
    `/api/xj/agent/tasks/${taskId}/artifacts/${encodeURIComponent(name)}/versions`
  )
  if (!r.ok || !r.data) return { ok: false, message: r.message || '历史版本加载失败' }
  return { ok: true, versions: r.data.versions || [] }
}

export async function getAgentArtifactDiff(
  taskId: number,
  name: string,
  version?: string
): Promise<{ ok: boolean; data?: AgentArtifactDiff; message?: string }> {
  const qs = version ? `?version=${encodeURIComponent(version)}` : ''
  const r = await agentJson<AgentArtifactDiff>(
    `/api/xj/agent/tasks/${taskId}/artifacts/${encodeURIComponent(name)}/diff${qs}`
  )
  if (!r.ok || !r.data) return { ok: false, message: r.message || '差异加载失败' }
  return { ok: true, data: r.data }
}

export async function restoreAgentArtifact(
  taskId: number,
  name: string,
  version: string
): Promise<{ ok: boolean; artifact?: AgentArtifact; message?: string }> {
  const r = await agentJson<{ artifact: AgentArtifact; restored_from: string }>(
    `/api/xj/agent/tasks/${taskId}/artifacts/${encodeURIComponent(name)}/restore`,
    { method: 'POST', body: JSON.stringify({ version }) }
  )
  if (!r.ok || !r.data) return { ok: false, message: r.message || '恢复失败' }
  return { ok: true, artifact: r.data.artifact }
}

export async function listAgentCheckpoints(
  taskId: number
): Promise<{ ok: boolean; checkpoints?: AgentCheckpointSummary[]; message?: string }> {
  const r = await agentJson<{ task_id: number; checkpoints: AgentCheckpointSummary[] }>(
    `/api/xj/agent/tasks/${taskId}/checkpoints`
  )
  if (!r.ok || !r.data) return { ok: false, message: r.message || '工作区检查点加载失败' }
  return { ok: true, checkpoints: r.data.checkpoints || [] }
}

export async function getAgentCheckpointDiff(
  taskId: number,
  checkpointId: string,
  against = 'current'
): Promise<{ ok: boolean; data?: AgentCheckpointDiff; message?: string }> {
  const qs = against ? `?against=${encodeURIComponent(against)}` : ''
  const r = await agentJson<AgentCheckpointDiff>(
    `/api/xj/agent/tasks/${taskId}/checkpoints/${encodeURIComponent(checkpointId)}/diff${qs}`
  )
  if (!r.ok || !r.data) return { ok: false, message: r.message || '工作区差异加载失败' }
  return { ok: true, data: r.data }
}

export async function restoreAgentCheckpoint(
  taskId: number,
  checkpointId: string
): Promise<{ ok: boolean; message?: string; restoredFiles?: number }> {
  const r = await agentJson<{ checkpoint: AgentCheckpointSummary; restored_files: number; message?: string }>(
    `/api/xj/agent/tasks/${taskId}/checkpoints/${encodeURIComponent(checkpointId)}/restore`,
    { method: 'POST', body: JSON.stringify({}) }
  )
  if (!r.ok || !r.data) return { ok: false, message: r.message || '回退失败' }
  return { ok: true, message: r.data.message, restoredFiles: r.data.restored_files }
}

export async function downloadAgentArtifactFile(taskId: number, name: string): Promise<boolean> {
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

const AGENT_IMAGE_EXTENSIONS = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'avif', 'ico'])
const AGENT_BINARY_EXTENSIONS = new Set(['pdf', 'zip', 'tar', 'gz', '7z', 'rar', 'xlsx', 'xls', 'docx', 'doc', 'pptx', 'ppt', 'mp3', 'wav', 'ogg', 'mp4', 'mov', 'woff', 'woff2', 'ttf', 'otf', 'exe', 'bin'])

/** 读取产物内容用于工作区内预览；文本截断保护，图片转本地 blob URL，其他类型只返回元信息。 */
export async function fetchAgentArtifactPreview(
  taskId: number,
  name: string
): Promise<{ ok: boolean; preview?: AgentArtifactPreview; message?: string }> {
  try {
    const headers = await authHeaders()
    const res = await fetch(`/api/xj/agent/tasks/${taskId}/artifacts/${encodeURIComponent(name)}`, { headers })
    if (!res.ok) return { ok: false, message: res.status === 404 ? '文件不存在或已过期' : `读取文件失败（${res.status}）` }
    const blob = await res.blob()
    const ext = (name.split('.').pop() || '').toLowerCase()
    if (AGENT_IMAGE_EXTENSIONS.has(ext)) {
      if (blob.size > 12 * 1024 * 1024) return { ok: false, message: '图片超过 12MB，请下载后查看' }
      return { ok: true, preview: { name, size: blob.size, kind: 'image', dataUrl: URL.createObjectURL(blob) } }
    }
    if (AGENT_BINARY_EXTENSIONS.has(ext)) {
      return { ok: true, preview: { name, size: blob.size, kind: 'binary' } }
    }
    const head = new Uint8Array(await blob.slice(0, 4096).arrayBuffer())
    for (let i = 0; i < head.length; i += 1) {
      if (head[i] === 0) return { ok: true, preview: { name, size: blob.size, kind: 'binary' } }
    }
    const limit = 400_000
    const truncated = blob.size > limit
    const text = await blob.slice(0, limit).text()
    return { ok: true, preview: { name, size: blob.size, kind: 'text', text, truncated, language: ext } }
  } catch {
    return { ok: false, message: '读取文件失败，请稍后重试' }
  }
}

export function useAgentTasks(isLoggedIn: boolean, showToast: (m: string) => void) {
  const [open, setOpen] = useState(false)
  const [tasks, setTasks] = useState<AgentTask[]>([])
  const [activeId, setActiveId] = useState<number | null>(null)
  const [detail, setDetail] = useState<AgentTask | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [detailConn, setDetailConn] = useState<'idle' | 'connecting' | 'live' | 'reconnecting'>('idle')
  const [creating, setCreating] = useState(false)

  const prevStatusRef = useRef<Map<number, string>>(new Map())
  const firstLoadRef = useRef(true)
  const activeIdRef = useRef<number | null>(null)
  const detailStatusRef = useRef<string>('')
  activeIdRef.current = activeId
  detailStatusRef.current = detail?.status || ''

  const fetchDetail = useCallback(async (id: number) => {
    const r = await agentJson<AgentTask>(`/api/xj/agent/tasks/${id}`)
    if (r.ok && r.data) {
      setDetail((prev) => (activeIdRef.current === id ? r.data! : prev))
    }
    setDetailLoading(false)
  }, [])

  const refreshList = useCallback(async () => {
    if (!isLoggedIn) return
    const r = await agentJson<{ tasks: AgentTask[] }>('/api/xj/agent/tasks')
    if (!r.ok || !r.data) return
    const list = r.data.tasks || []
    const prev = prevStatusRef.current
    if (!firstLoadRef.current) {
      for (const t of list) {
        const old = prev.get(t.id)
        if (t.status === 'waiting_approval' && old !== 'waiting_approval') {
          showToast(`Agent 等待你审批：${t.title || '任务'}`)
          notifyAgentApproval(t)
        }
        const wasActive = old === 'running' || old === 'queued' || old === 'waiting_approval'
        const isActive = t.status === 'running' || t.status === 'queued' || t.status === 'waiting_approval'
        if (wasActive && !isActive) {
          if (t.status === 'done') showToast(`Agent 任务已完成：${t.title}`)
          else if (t.status === 'stopped') showToast(`Agent 任务已停止：${t.title}`)
          else if (t.status === 'failed') showToast(`Agent 任务失败：${t.title}`)
          notifyAgentFinished(t)
        }
      }
    }
    firstLoadRef.current = false
    prevStatusRef.current = new Map(list.map((t) => [t.id, t.status]))
    setTasks(list)
    const aid = activeIdRef.current
    if (aid) {
      const cur = list.find((t) => t.id === aid)
      const activeDetail = detailStatusRef.current === 'running' || detailStatusRef.current === 'queued' || detailStatusRef.current === 'waiting_approval'
      if (cur && (cur.status === 'running' || cur.status === 'queued' || cur.status === 'waiting_approval' || activeDetail)) {
        void fetchDetail(aid)
      }
    }
  }, [fetchDetail, isLoggedIn, showToast])

  // 列表低频兜底刷新；任务详情由任务级 SSE 实时驱动（断线自动重连并重新拿 snapshot）。
  useEffect(() => {
    if (!isLoggedIn) {
      setOpen(false)
      setTasks([])
      setActiveId(null)
      setDetail(null)
      setDetailConn('idle')
      prevStatusRef.current = new Map()
      firstLoadRef.current = true
      return
    }
    void refreshList()
    const timer = window.setInterval(() => {
      void refreshList()
    }, 8000)
    return () => window.clearInterval(timer)
  }, [isLoggedIn, refreshList])

  useEffect(() => {
    if (!isLoggedIn || !activeId) {
      setDetailConn('idle')
      return
    }
    let alive = true
    let ended = false
    let timer: number | null = null
    let controller: AbortController | null = null
    const targetId = activeId
    const connect = async () => {
      if (!alive) return
      controller = new AbortController()
      setDetailConn('connecting')
      try {
        await streamAgentTask(
          targetId,
          {
            onSnapshot: (data) => {
              if (!alive) return
              setDetailConn('live')
              setDetail(data)
              setDetailLoading(false)
            },
            onStep: (data) => {
              if (!alive) return
              setDetailConn('live')
              setDetail((prev) => {
                if (!prev || prev.id !== targetId) return prev
                const steps = prev.steps || []
                if (steps.some((s) => s.index === data.step.index)) return prev
                return { ...prev, steps: [...steps, data.step], step_count: Math.max(prev.step_count || 0, data.step.index) }
              })
            },
            onArtifact: (data) => {
              if (!alive) return
              setDetailConn('live')
              setDetail((prev) => {
                if (!prev || prev.id !== targetId) return prev
                const list = prev.artifacts || []
                const exists = list.some((a) => a.name === data.artifact.name)
                return {
                  ...prev,
                  artifacts: exists ? list.map((a) => (a.name === data.artifact.name ? data.artifact : a)) : [...list, data.artifact],
                }
              })
            },
            onStatus: (st) => {
              if (!alive) return
              setDetailConn('live')
              if (st.status === 'waiting_approval' && st.pending_approval) {
                notifyAgentApproval({ id: targetId, title: detail?.title || '', prompt: detail?.prompt || '', status: 'waiting_approval', pending_approval: st.pending_approval } as AgentTask)
              }
              setDetail((prev) => {
                if (!prev || prev.id !== targetId) return prev
                return {
                  ...prev,
                  status: st.status,
                  step_count: st.step_count ?? prev.step_count,
                  cost_quota: st.cost_quota ?? prev.cost_quota,
                  error: st.error ?? prev.error,
                  result: st.result ?? prev.result,
                  finished_at: st.finished_at ?? prev.finished_at,
                  updated_at: st.updated_at ?? prev.updated_at,
                  plan: st.plan ?? prev.plan,
                  can_resume: st.can_resume ?? prev.can_resume,
                  trace: st.trace ?? prev.trace,
                  pending_approval: st.status === 'waiting_approval' ? st.pending_approval ?? prev.pending_approval : undefined,
                }
              })
            },
            onApproval: (data) => {
              if (!alive) return
              setDetailConn('live')
              setDetail((prev) =>
                prev && prev.id === targetId
                  ? { ...prev, status: 'waiting_approval', pending_approval: data.approval }
                  : prev
              )
              notifyAgentApproval({ id: targetId, title: detail?.title || '', prompt: detail?.prompt || '', status: 'waiting_approval', pending_approval: data.approval } as AgentTask)
            },
            onPlan: (data) => {
              if (!alive) return
              setDetailConn('live')
              setDetail((prev) => (prev && prev.id === targetId ? { ...prev, plan: data.plan || [] } : prev))
            },
            onEnd: (data) => {
              ended = true
              if (!alive) return
              setDetailConn('idle')
              setDetail((prev) =>
                prev && prev.id === targetId
                  ? { ...prev, status: data.status, pending_approval: undefined }
                  : prev
              )
              void refreshList()
            },
          },
          controller.signal
        )
        if (!alive) return
        if (!ended) {
          setDetailConn('reconnecting')
          timer = window.setTimeout(() => {
            void fetchDetail(targetId)
            void connect()
          }, 1500)
        }
      } catch {
        if (!alive) return
        setDetailConn('reconnecting')
        timer = window.setTimeout(() => {
          void fetchDetail(targetId)
          void connect()
        }, 1800)
      }
    }
    void connect()
    return () => {
      alive = false
      controller?.abort()
      if (timer) window.clearTimeout(timer)
    }
  }, [activeId, fetchDetail, isLoggedIn, refreshList])

  const openTask = useCallback(
    (id: number) => {
      setActiveId(id)
      setDetail(null)
      setDetailLoading(true)
      const fromList = tasks.find((t) => t.id === id)
      if (fromList) setDetail(fromList)
      void fetchDetail(id)
    },
    [fetchDetail, tasks]
  )

  const backToList = useCallback(() => {
    setActiveId(null)
    setDetail(null)
    setDetailConn('idle')
    void refreshList()
  }, [refreshList])

  const previewTask = useCallback(
    async (prompt: string, model: string, group: string): Promise<{ ok: boolean; preview?: AgentPreview; message?: string }> => {
      const r = await agentJson<AgentPreview>('/api/xj/agent/preview', {
        method: 'POST',
        body: JSON.stringify({ prompt, model, group }),
      })
      if (!r.ok || !r.data) return { ok: false, message: r.message || '任务评估失败' }
      return { ok: true, preview: r.data }
    },
    []
  )

  const startTask = useCallback(
    async (prompt: string, model: string, group: string, title: string | undefined, maxCost?: number, permissionMode = 'build', projectId?: number): Promise<{ ok: boolean; task?: AgentTask; message?: string }> => {
      setCreating(true)
      const r = await agentJson<AgentTask>('/api/xj/agent/tasks', {
        method: 'POST',
        body: JSON.stringify({
          prompt,
          model,
          group,
          title,
          confirmed: true,
          max_cost: maxCost || 0,
          permission_mode: permissionMode,
          project_id: projectId || 0,
        }),
      })
      setCreating(false)
      if (!r.ok || !r.data) {
        if (r.status === 409) setOpen(true)
        return { ok: false, message: r.message || '任务创建失败' }
      }
      const task = r.data
      try {
        if (typeof window !== 'undefined' && 'Notification' in window && Notification.permission === 'default') {
          void Notification.requestPermission()
        }
      } catch {
        // ignore
      }
      setTasks((prev) => [task, ...prev.filter((t) => t.id !== task.id)])
      prevStatusRef.current.set(task.id, task.status)
      firstLoadRef.current = false
      setOpen(true)
      setActiveId(task.id)
      setDetail(task)
      void fetchDetail(task.id)
      return { ok: true, task }
    },
    [fetchDetail]
  )

  const stopTask = useCallback(
    async (id: number) => {
      const r = await agentJson<AgentTask>(`/api/xj/agent/tasks/${id}/stop`, { method: 'POST' })
      if (r.ok && r.data) {
        setDetail((prev) => (prev && prev.id === id ? { ...prev, ...r.data! } : prev))
        void refreshList()
      } else {
        showToast(r.message || '停止失败')
      }
    },
    [refreshList, showToast]
  )

  const downloadArtifact = useCallback(
    async (taskId: number, name: string) => {
      try {
        const headers = await authHeaders()
        const res = await fetch(`/api/xj/agent/tasks/${taskId}/artifacts/${encodeURIComponent(name)}`, { headers })
        if (!res.ok) {
          showToast('下载失败，文件可能已不存在')
          return
        }
        const blob = await res.blob()
        const url = URL.createObjectURL(blob)
        const a = document.createElement('a')
        a.href = url
        a.download = name
        a.click()
        window.setTimeout(() => URL.revokeObjectURL(url), 3000)
      } catch {
        showToast('下载失败，请稍后再试')
      }
    },
    [showToast]
  )

  return {
    open,
    setOpen,
    tasks,
    activeId,
    detail,
    detailLoading,
    detailConn,
    creating,
    openTask,
    backToList,
    previewTask,
    startTask,
    stopTask,
    downloadArtifact,
    refreshList,
  }
}

function StatusBadge({ status }: { status: string }) {
  const map: Record<string, { label: string; cls: string }> = {
    queued: { label: '排队中', cls: 'bg-amber-50 text-amber-600' },
    running: { label: '运行中', cls: 'bg-blue-50 text-blue-600' },
    waiting_approval: { label: '等待审批', cls: 'bg-amber-50 text-amber-700' },
    done: { label: '已完成', cls: 'bg-emerald-50 text-emerald-600' },
    stopped: { label: '已停止', cls: 'bg-muted text-muted-foreground' },
    failed: { label: '失败', cls: 'bg-red-50 text-red-600' },
  }
  const m = map[status] || { label: status, cls: 'bg-muted text-muted-foreground' }
  return <span className={cn('shrink-0 rounded-full px-1.5 py-0.5 text-[10px]', m.cls)}>{m.label}</span>
}

export function AgentApprovalBox({
  task,
  onUpdated,
  onToast,
  className,
}: {
  task: AgentTask
  onUpdated: (t: AgentTask) => void
  onToast: (m: string) => void
  className?: string
}) {
  const pa = task.pending_approval
  const [busy, setBusy] = useState<'approve' | 'always' | 'deny' | ''>('')
  const [answerText, setAnswerText] = useState('')
  const [answerBusy, setAnswerBusy] = useState(false)
  if (!pa || task.status !== 'waiting_approval') return null
  if (pa.kind === 'question') {
    const submitAnswer = async () => {
      const answer = answerText.trim()
      if (!answer || answerBusy) return
      setAnswerBusy(true)
      const r = await answerAgentTask(task.id, answer)
      setAnswerBusy(false)
      if (r.ok && r.task) {
        setAnswerText('')
        onUpdated(r.task)
        onToast('已回答，任务继续执行')
      } else {
        onToast(r.message || '提交回答失败，请重试')
      }
    }
    const options = Array.isArray(pa.options) ? pa.options.filter((o) => String(o || '').trim()) : []
    return (
      <div className={cn('rounded-xl border border-sky-200 bg-sky-50/75 px-3 py-2.5 text-xs', className)}>
        <div className='flex items-start gap-2'>
          <span className='mt-0.5 inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-sky-600 text-white'>
            <span className='text-[12px] font-semibold'>?</span>
          </span>
          <div className='min-w-0 flex-1'>
            <div className='flex flex-wrap items-center gap-x-2 gap-y-1'>
              <span className='font-medium text-sky-950'>Agent 需要你确认一个信息</span>
              <span className='inline-flex items-center gap-1 rounded-md bg-white/80 px-2 py-0.5 text-[11px] font-medium text-sky-900'>
                {agentActionLabel(pa.action)}
              </span>
            </div>
            <div className='mt-1.5 whitespace-pre-wrap break-words text-[12.5px] font-medium leading-relaxed text-sky-950'>
              {pa.question || '请补充必要的信息'}
            </div>
            {pa.thought && (
              <div className='mt-1 text-[11px] leading-relaxed text-sky-800/75'>{pa.thought}</div>
            )}
          </div>
        </div>
        {options.length > 0 && (
          <div className='mt-2 flex flex-wrap gap-1.5'>
            {options.map((opt) => (
              <button
                key={opt}
                type='button'
                onClick={() => setAnswerText(opt)}
                disabled={answerBusy}
                className={cn(
                  'rounded-lg border px-2.5 py-1 text-[11.5px] font-medium transition-colors disabled:opacity-50',
                  answerText === opt
                    ? 'border-sky-600 bg-sky-600 text-white'
                    : 'border-sky-300 bg-white/80 text-sky-900 hover:bg-white'
                )}
              >
                {opt}
              </button>
            ))}
          </div>
        )}
        <div className='mt-2 flex flex-col gap-2 sm:flex-row sm:items-end'>
          <textarea
            value={answerText}
            onChange={(e) => setAnswerText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                e.preventDefault()
                void submitAnswer()
              }
            }}
            rows={2}
            maxLength={4000}
            placeholder={options.length > 0 ? '选择上面的选项，或直接输入你的回答…' : '输入你的回答，Agent 收到后会继续执行…'}
            className='min-h-[42px] flex-1 resize-y rounded-lg border border-sky-300 bg-white px-2.5 py-1.5 text-[12px] leading-relaxed text-sky-950 outline-none placeholder:text-sky-800/40 focus:border-sky-500'
          />
          <button
            type='button'
            disabled={!answerText.trim() || answerBusy}
            onClick={() => void submitAnswer()}
            className='inline-flex shrink-0 items-center justify-center gap-1.5 rounded-lg bg-sky-600 px-3 py-2 text-[11.5px] font-medium text-white hover:bg-sky-700 disabled:opacity-45'
          >
            {answerBusy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <Send className='h-3.5 w-3.5' />}
            提交回答，继续执行
          </button>
        </div>
        <div className='mt-1 text-[10px] leading-relaxed text-sky-800/70'>提交后任务会从暂停处继续，并把你的回答交给 Agent 参考。Enter 发送 · Shift+Enter 换行</div>
      </div>
    )
  }
  const decide = async (decision: 'approve' | 'deny', remember = false) => {
    if (busy) return
    setBusy(remember ? 'always' : decision)
    const r = await resolveAgentApproval(task.id, decision, remember)
    setBusy('')
    if (r.ok && r.task) {
      onUpdated(r.task)
      onToast(
        decision === 'approve'
          ? remember
            ? `已允许，本任务后续使用「${agentActionLabel(pa.action)}」不再逐次询问`
            : '已批准，任务继续执行'
          : '已拒绝，模型会调整方案'
      )
    } else {
      onToast(r.message || '提交审批失败，请重试')
    }
  }
  let inputView = pa.input || ''
  let inputLabel = '查看将要执行的内容'
  if (pa.input) {
    try {
      const parsed = JSON.parse(pa.input)
      if (pa.action === 'write_file' && typeof parsed?.content === 'string') {
        inputView = parsed.content
        inputLabel = '文件内容预览'
      } else if (pa.action === 'run_command' && typeof parsed?.command === 'string') {
        inputView = parsed.command
        inputLabel = '将执行的命令'
      } else if (pa.action === 'run_python' && typeof parsed?.code === 'string') {
        inputView = parsed.code
        inputLabel = '将运行的代码'
      } else if (pa.action === 'apply_patch' && typeof parsed?.patch === 'string') {
        inputView = parsed.patch
        inputLabel = '将应用的补丁'
      }
    } catch { /* keep raw */ }
  }
  const inputOpen = pa.action === 'write_file' || pa.action === 'run_command' || pa.action === 'run_python' || pa.action === 'apply_patch'
  const targetFiles: string[] = []
  if (pa.action === 'apply_patch') {
    try {
      const raw = pa.input || ''
      let patchText = raw
      try {
        const parsed = JSON.parse(raw)
        if (typeof parsed?.patch === 'string') patchText = parsed.patch
      } catch { /* raw patch */ }
      const re = /\*\*\* (?:Add|Update|Delete) File: ([^\n]+)/g
      let m: RegExpExecArray | null
      while ((m = re.exec(patchText)) !== null) {
        const name = m[1].trim()
        if (name && !targetFiles.includes(name)) targetFiles.push(name)
      }
    } catch { /* ignore */ }
  } else if (pa.action === 'write_file' && pa.input) {
    try {
      const parsed = JSON.parse(pa.input)
      const name = String(parsed?.path || parsed?.file_path || pa.name || '').trim()
      if (name && name !== String(pa.name || '').trim()) targetFiles.push(name)
    } catch { /* ignore */ }
  }
  return (
    <div className={cn('rounded-xl border border-amber-200 bg-amber-50/70 px-3 py-2.5 text-xs', className)}>
      <div className='flex items-start gap-2'>
        <ShieldAlert className='mt-0.5 h-4 w-4 shrink-0 text-amber-600' />
        <div className='min-w-0 flex-1'>
          <div className='flex flex-wrap items-center gap-x-2 gap-y-1'>
            <span className='font-medium text-amber-900'>需要你确认</span>
            <span className='inline-flex items-center gap-1 rounded-md bg-amber-100/90 px-2 py-0.5 text-[11px] font-medium text-amber-900'>
              {agentActionLabel(pa.action)}
              {pa.name ? <span className='font-normal opacity-80'>· {pa.name}</span> : null}
            </span>
          </div>
          {targetFiles.length > 0 && (
            <div className='mt-1.5 flex flex-wrap items-center gap-1.5 text-[11px] text-amber-900'>
              <span className='opacity-75'>{pa.action === 'apply_patch' ? '将写入文件' : '目标文件'}：</span>
              {targetFiles.map((f) => (
                <code key={f} className='rounded-md bg-amber-100/90 px-1.5 py-0.5 text-[10.5px] font-medium text-amber-950'>{f}</code>
              ))}
            </div>
          )}
          {pa.thought && (
            <details className='mt-1'>
              <summary className='cursor-pointer text-[11px] text-amber-800/75 hover:text-amber-950'>查看 Agent 说明</summary>
              <div className='mt-1 text-[11px] leading-relaxed text-amber-800'>{pa.thought}</div>
            </details>
          )}
          {pa.input && (
            <details className='mt-1.5' open={inputOpen}>
              <summary className='cursor-pointer text-[11px] text-amber-800/75 hover:text-amber-950'>{inputLabel}</summary>
              <pre className='mt-1 max-h-40 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-white/75 p-2 text-[11px] leading-relaxed text-amber-950'>{inputView}</pre>
            </details>
          )}
        </div>
      </div>
      <div className='mt-2.5 flex flex-wrap items-center gap-2'>
        <button
          type='button'
          disabled={Boolean(busy)}
          onClick={() => void decide('approve')}
          className='inline-flex flex-1 items-center justify-center gap-1 whitespace-nowrap rounded-lg bg-emerald-600 px-2.5 py-1.5 text-[11px] font-medium text-white hover:bg-emerald-700 disabled:opacity-50 sm:flex-none'
        >
          {busy === 'approve' ? <Loader2 className='h-3 w-3 animate-spin' /> : <ShieldCheck className='h-3 w-3' />}
          允许一次
        </button>
        <button
          type='button'
          disabled={Boolean(busy)}
          title={`本任务内后续使用「${agentActionLabel(pa.action)}」时不再询问，仍可在新的任务中重新设置`}
          onClick={() => void decide('approve', true)}
          className='inline-flex flex-1 items-center justify-center gap-1 whitespace-nowrap rounded-lg border border-emerald-600/50 bg-white px-2.5 py-1.5 text-[11px] font-medium text-emerald-800 hover:bg-emerald-50 disabled:opacity-50 sm:flex-none'
        >
          {busy === 'always' ? <Loader2 className='h-3 w-3 animate-spin' /> : <Check className='h-3 w-3' />}
          始终允许
        </button>
        <button
          type='button'
          disabled={Boolean(busy)}
          onClick={() => void decide('deny')}
          className='inline-flex flex-1 items-center justify-center gap-1 whitespace-nowrap rounded-lg border border-amber-300 bg-white/70 px-2.5 py-1.5 text-[11px] font-medium text-amber-900 hover:bg-white disabled:opacity-50 sm:flex-none'
        >
          {busy === 'deny' ? <Loader2 className='h-3 w-3 animate-spin' /> : <X className='h-3 w-3' />}
          拒绝
        </button>
        <span className='w-full text-[10px] leading-relaxed text-amber-800/70'>“始终允许”表示本任务后续同类工具不再询问；拒绝后模型会调整方案，这一步不会执行。</span>
      </div>
    </div>
  )
}

export function AgentHooksTrustBox({
  task,
  onUpdated,
  onToast,
  className,
}: {
  task: AgentTask
  onUpdated: (t: AgentTask) => void
  onToast: (m: string) => void
  className?: string
}) {
  const hooks = task.project_hooks
  const [busy, setBusy] = useState(false)
  if (!hooks || !hooks.count) return null
  const toggle = async () => {
    if (busy) return
    setBusy(true)
    const next = !hooks.trusted
    const r = await setAgentHooksTrust(task.id, hooks.digest, next)
    setBusy(false)
    if (!r.ok) {
      onToast(r.message || '更新 Hooks 信任失败')
      if (r.digest) void agentJson<AgentTask>(`/api/xj/agent/tasks/${task.id}`).then((fr) => {
        if (fr.ok && fr.data) onUpdated(fr.data)
      })
      return
    }
    if (r.task) onUpdated(r.task)
    else onUpdated({ ...task, project_hooks: { ...hooks, trusted: next } })
    onToast(next ? '已信任当前项目 Hooks，后续工具执行会运行这些检查' : '已撤销项目 Hooks 信任')
  }
  return (
    <div className={cn('mb-3 flex flex-wrap items-center gap-2 rounded-xl border border-sky-200/70 bg-sky-50/70 px-3 py-2 text-[11px] text-sky-900', className)}>
      <ShieldCheck className='h-3.5 w-3.5 shrink-0 text-sky-600' />
      <span className='min-w-0 flex-1 leading-relaxed'>
        项目自带 {hooks.count} 条 Hooks（{hooks.events.join('、') || '事件'}），
        {hooks.trusted ? '已信任，将在对应事件触发时执行。' : '尚未信任，当前不会执行。'}
        <span className='ml-1 font-mono text-[10px] opacity-60'>{hooks.digest.slice(0, 10)}</span>
      </span>
      <button
        type='button'
        disabled={busy}
        onClick={() => void toggle()}
        className='inline-flex shrink-0 items-center gap-1 rounded-lg border border-sky-300 bg-white/80 px-2 py-1 text-[11px] font-medium text-sky-800 hover:bg-white disabled:opacity-50'
      >
        {busy ? <Loader2 className='h-3 w-3 animate-spin' /> : <ShieldCheck className='h-3 w-3' />}
        {hooks.trusted ? '撤销信任' : '信任并启用'}
      </button>
    </div>
  )
}

const AGENT_SUBTASK_ROLE_LABEL: Record<string, string> = {
  general: '通用',
  researcher: '研究',
  reviewer: '审查',
  coder: '实现',
  tester: '测试',
}

function fmtSubtaskDuration(ms?: number): string {
  if (!ms || ms <= 0) return ''
  if (ms < 1000) return `${ms}ms`
  const sec = ms / 1000
  return sec < 60 ? `${sec.toFixed(sec < 10 ? 1 : 0)}s` : `${Math.floor(sec / 60)}m${Math.round(sec % 60)}s`
}

function fmtSubtaskStatus(status: string): string {
  switch (status) {
    case 'done':
      return '已完成'
    case 'failed':
      return '失败'
    case 'stopped':
      return '已停止'
    case 'queued':
      return '排队中'
    default:
      return '进行中'
  }
}

export function AgentSubtasksList({ subtasks }: { subtasks: AgentSubtask[] }) {
  if (!subtasks.length) return null
  const bgActive = subtasks.filter((s) => s.background && (s.status === 'queued' || s.status === 'running')).length
  return (
    <div className='mb-4 space-y-1.5'>
      <div className='flex flex-wrap items-center gap-2 text-[11px] font-medium text-muted-foreground'>
        <span>子 Agent 子任务（{subtasks.length}）</span>
        {bgActive > 0 && <span className='rounded-full bg-amber-50 px-1.5 py-0.5 text-[10px] text-amber-700'>后台运行中 {bgActive}</span>}
      </div>
      {subtasks.map((sub) => {
        const roleLabel = sub.role_label || AGENT_SUBTASK_ROLE_LABEL[sub.role || 'general'] || '通用'
        const dur = fmtSubtaskDuration(sub.duration_ms)
        const statusClass = sub.status === 'done' ? 'text-emerald-600' : sub.status === 'failed' ? 'text-red-500' : sub.status === 'stopped' ? 'text-muted-foreground' : 'text-amber-600'
        return (
          <details key={sub.id} className='rounded-xl border border-border px-3 py-2 text-xs'>
            <summary className='flex cursor-pointer flex-wrap items-center gap-2'>
              <span className='rounded-full bg-muted px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground'>{roleLabel}</span>
              {sub.background && (
                <span className='rounded-full bg-violet-50 px-1.5 py-0.5 text-[10px] text-violet-700'>后台</span>
              )}
              {sub.workflow && (
                <span className='rounded-full bg-indigo-50 px-1.5 py-0.5 text-[10px] text-indigo-700'>工作流 · {sub.workflow}{sub.phase ? ` · ${sub.phase}` : ''}</span>
              )}
              {sub.isolated && (
                <span className='rounded-full bg-sky-50 px-1.5 py-0.5 text-[10px] text-sky-700'>隔离工作区</span>
              )}
              <span className='min-w-0 flex-1 truncate text-foreground'>{sub.prompt}</span>
              {typeof sub.changed_files === 'number' && sub.changed_files > 0 && (
                <span className='text-[10px] text-sky-700'>合并 {sub.changed_files} 个文件</span>
              )}
              {sub.conflicts && sub.conflicts.length > 0 && (
                <span className='text-[10px] text-amber-600'>冲突 {sub.conflicts.length}</span>
              )}
              <span className={cn('text-[10px]', statusClass)}>
                {fmtSubtaskStatus(sub.status)}
                {sub.step_count ? ` · ${sub.step_count} 步` : ''}
                {dur ? ` · ${dur}` : ''}
              </span>
            </summary>
            {sub.result && <div className='mt-1.5 whitespace-pre-wrap break-words text-[11px] leading-relaxed text-muted-foreground'>{sub.result}</div>}
            {sub.error && <div className='mt-1.5 text-[11px] text-red-500'>{sub.error}</div>}
            {sub.files && sub.files.length > 0 && (
              <div className='mt-2 flex flex-wrap items-center gap-1 text-[10px] text-muted-foreground'>
                <span>已合并：</span>
                {sub.files.map((f) => (
                  <code key={f} className='rounded bg-muted px-1 py-0.5 text-[10px] text-foreground/80'>{f}</code>
                ))}
              </div>
            )}
            {sub.conflicts && sub.conflicts.length > 0 && (
              <div className='mt-1.5 rounded-lg bg-amber-50 px-2 py-1.5 text-[10px] leading-relaxed text-amber-800'>
                以下文件在主工作区同时被修改，未覆盖主版本，子 Agent 版本已另存为 <code>.conflict</code> 副本：
                {sub.conflicts.join('、')}
              </div>
            )}
            {sub.steps && sub.steps.length > 0 && (
              <div className='mt-2 space-y-1 border-t border-border/60 pt-2'>
                {sub.steps.map((st) => (
                  <div key={st.index} className='flex gap-2 text-[10px] leading-relaxed text-muted-foreground'>
                    <span className='shrink-0 tabular-nums'>#{st.index}</span>
                    <span className='shrink-0 rounded bg-muted px-1 text-foreground/70'>{agentActionLabel(st.action)}</span>
                    <span className='min-w-0 flex-1 truncate'>{st.thought || st.output || ''}</span>
                  </div>
                ))}
              </div>
            )}
          </details>
        )
      })}
    </div>
  )
}

export function AgentDetail({
  task,
  onStop,
  onDownload,
  onApprovalUpdated,
  onToast,
}: {
  task: AgentTask
  onStop: (id: number) => void
  onDownload: (id: number, name: string) => void
  onApprovalUpdated?: (task: AgentTask) => void
  onToast?: (msg: string) => void
}) {
  const steps = task.steps || []
  const queued = task.status === 'queued'
  const running = task.status === 'running'
  const waiting = task.status === 'waiting_approval'
  const active = running || queued || waiting
  return (
    <div className='px-4 pb-8 pt-4'>
      <div className='mb-1 flex items-start gap-2'>
        <h2 className='min-w-0 flex-1 text-[15px] font-semibold leading-snug text-foreground'>{task.title}</h2>
        <StatusBadge status={task.status} />
      </div>
      <div className='mb-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-muted-foreground/70'>
        <span>模型 {task.model}</span>
        {task.route && task.route.executor && task.route.executor !== task.route.planner && (
          <span title={[
            task.route.reason,
            task.route.planner_channels ? `规划 ${task.route.planner_channels} 个可用渠道` : '',
            task.route.executor_channels ? `执行 ${task.route.executor_channels} 个可用渠道` : '',
          ].filter(Boolean).join(' · ')}>规划 {task.route.planner} · 执行 {task.route.executor}</span>
        )}
        <span>{task.step_count} 步</span>
        {task.group === 'provider' ? <span>使用你的 API Key 计费</span> : <><span>花费 {fmtCost(task.cost_quota)}</span>{typeof task.max_cost_quota === 'number' && task.max_cost_quota > 0 && <span>上限 {fmtCost(task.max_cost_quota)}</span>}</>}
        {typeof task.max_steps === 'number' && task.max_steps > 0 && <span>最多 {task.max_steps} 步</span>}
        {task.permission_mode && <span>权限 {AGENT_MODE_LABEL[task.permission_mode] || task.permission_mode}</span>}
        {task.goal_mode && (
          <span className={task.goal_status === 'passed' ? 'text-emerald-600' : task.goal_status === 'failed' ? 'text-red-600' : 'text-amber-600'}>
            Goal {task.goal_status === 'passed' ? '验收通过' : task.goal_status === 'failed' ? '验收未通过' : '待验收'}
          </span>
        )}
        {typeof task.resume_count === 'number' && task.resume_count > 0 && <span>已自动续跑 {task.resume_count} 次</span>}
        {active && (
          <button
            type='button'
            onClick={() => onStop(task.id)}
            className='inline-flex items-center gap-1 rounded-lg border border-border px-2 py-0.5 text-[11px] text-muted-foreground hover:bg-muted/60 hover:text-red-600'
          >
            <Square className='h-2.5 w-2.5' />
            {queued ? '取消排队' : '停止任务'}
          </button>
        )}
      </div>
      <div className='mb-4 rounded-xl bg-muted/40 px-3 py-2 text-xs leading-relaxed text-muted-foreground'>{task.prompt}</div>

      <AgentApprovalBox
        task={task}
        onUpdated={(t) => onApprovalUpdated?.(t)}
        onToast={(m) => onToast?.(m)}
        className='mb-4'
      />
      <AgentHooksTrustBox
        task={task}
        onUpdated={(t) => onApprovalUpdated?.(t)}
        onToast={(m) => onToast?.(m)}
        className='mb-4'
      />
      {task.subtasks && task.subtasks.length > 0 && <AgentSubtasksList subtasks={task.subtasks} />}

      {(queued || running) && (
        <div className='mb-4 flex items-center gap-2 rounded-xl border border-blue-100 bg-blue-50/60 px-3 py-2 text-xs text-blue-700'>
          <Loader2 className='h-3.5 w-3.5 animate-spin' />
          {queued
            ? '任务已进入执行队列，轮到时自动开始；可以关掉页面，回来看结果。'
            : `Agent 正在后台执行${steps.length ? `（已完成 ${steps.length} 步，下面实时更新）` : '（准备第一步）'}，可以关掉页面，回来看结果。`}
        </div>
      )}

      {steps.length > 0 && (
        <div className='mb-5'>
          <div className='mb-2 text-xs font-medium text-muted-foreground'>执行过程</div>
          <div className='space-y-2'>
            {steps.map((s) => (
              <div key={s.index} className='rounded-xl border border-border px-3 py-2'>
                <div className='flex items-center gap-2 text-xs'>
                  <span className='inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-primary text-[10px] font-medium text-primary-foreground'>
                    {s.index}
                  </span>
                  <Wrench className='h-3 w-3 text-muted-foreground/70' />
                  <span className='font-medium text-foreground'>{agentActionLabel(s.action)}</span>
                  {s.model && s.model !== task.model ? <span className='rounded bg-muted px-1 text-[10px] text-muted-foreground/80'>{s.model}</span> : null}
                  {s.duration_ms ? <span className='text-[10px] text-muted-foreground/70'>{(s.duration_ms / 1000).toFixed(1)}s</span> : null}
                  {s.prompt_tokens ? (
                    <span className='text-[10px] text-muted-foreground/70'>
                      {s.prompt_tokens} tok
                      {s.cached_tokens ? ` · 缓存 ${Math.round((s.cached_tokens / Math.max(1, s.prompt_tokens)) * 100)}%` : ''}
                    </span>
                  ) : null}
                </div>
                {s.thought && <div className='mt-1.5 text-xs leading-relaxed text-muted-foreground'>{s.thought}</div>}
                {s.input && s.action !== 'finish' && (
                  <details className='mt-1.5'>
                    <summary className='cursor-pointer text-[11px] text-muted-foreground/70 hover:text-foreground'>查看输入</summary>
                    <pre className='mt-1 max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-muted/40 p-2 text-[11px] text-muted-foreground'>
                      {s.input}
                    </pre>
                  </details>
                )}
                {s.output && (
                  <details className='mt-1'>
                    <summary className='cursor-pointer text-[11px] text-muted-foreground/70 hover:text-foreground'>查看结果</summary>
                    <pre className='mt-1 max-h-56 overflow-auto whitespace-pre-wrap break-all rounded-lg bg-muted/40 p-2 text-[11px] text-muted-foreground'>
                      {s.output}
                    </pre>
                  </details>
                )}
              </div>
            ))}
          </div>
        </div>
      )}

      {task.artifacts && task.artifacts.length > 0 && (
        <div className='mb-5'>
          <div className='mb-2 text-xs font-medium text-muted-foreground'>生成的文件</div>
          <div className='space-y-1.5'>
            {task.artifacts.map((a) => (
              <button
                key={a.name}
                type='button'
                onClick={() => onDownload(task.id, a.name)}
                className='flex w-full items-center gap-2 rounded-xl border border-border px-3 py-2 text-left hover:border-primary/40 hover:bg-muted/60'
              >
                <Download className='h-3.5 w-3.5 shrink-0 text-muted-foreground' />
                <span className='min-w-0 flex-1 truncate text-xs text-foreground'>{a.name}</span>
                <span className='shrink-0 text-[10px] text-muted-foreground/70'>{fmtSize(a.size)}</span>
              </button>
            ))}
          </div>
        </div>
      )}

      {task.status === 'done' && task.result && (
        <div>
          <div className='mb-2 text-xs font-medium text-muted-foreground'>最终结果</div>
          <div className='prose prose-sm max-w-none text-[13px] leading-relaxed'>
            <Markdown breaks className='max-w-none'>
              {task.result || ''}
            </Markdown>
          </div>
        </div>
      )}
      {task.status === 'failed' && task.error && (
        <div className='rounded-xl border border-red-100 bg-red-50/70 px-3 py-2 text-xs leading-relaxed text-red-600'>
          任务失败：{task.error}
        </div>
      )}
      {task.status === 'stopped' && <div className='text-xs text-muted-foreground/70'>任务已手动停止。</div>}
    </div>
  )
}

export function AgentPermissionPicker({
  value,
  onChange,
}: {
  value: string
  onChange: (mode: string) => void
}) {
  const [open, setOpen] = useState(false)
  const current = AGENT_MODE_OPTIONS.find((m) => m.value === value) || AGENT_MODE_OPTIONS[1]
  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open])
  return (
    <div className='relative shrink-0'>
      {open && <div className='fixed inset-0 z-40' onClick={() => setOpen(false)} />}
      <button
        type='button'
        onClick={() => setOpen((v) => !v)}
        className={cn(
          'xjv-agent-perm-btn relative z-50 inline-flex h-8 items-center gap-1.5 rounded-full border px-2.5 text-[12px] font-medium transition-colors',
          value === 'build'
            ? 'border-amber-300 bg-amber-50 text-amber-800'
            : 'border-border bg-background text-muted-foreground hover:text-foreground'
        )}
        title='执行权限模式'
      >
        <SlidersHorizontal className='h-3.5 w-3.5' />
        <span className='xjv-agent-perm-label'>{current.label}</span>
        <ChevronDown className='xjv-agent-perm-chev h-3 w-3 opacity-60' />
      </button>
      {open && (
        <div className='absolute bottom-full right-0 z-50 mb-2 w-[260px] rounded-2xl border border-border bg-card p-1.5 shadow-xl'>
          <div className='px-2 pb-1 pt-1.5 text-[10.5px] font-medium text-muted-foreground'>执行权限</div>
          {AGENT_MODE_OPTIONS.map((m) => (
            <button
              key={m.value}
              type='button'
              onClick={() => {
                onChange(m.value)
                setOpen(false)
              }}
              className={cn(
                'flex w-full items-start gap-2 rounded-xl px-2 py-2 text-left transition-colors hover:bg-muted/60',
                m.value === current.value && 'bg-muted/70'
              )}
            >
              <span className='mt-[1px] flex h-4 w-4 shrink-0 items-center justify-center'>
                {m.value === current.value ? <Check className='h-3.5 w-3.5 text-foreground' /> : null}
              </span>
              <span className='min-w-0 flex-1'>
                <span className='block text-[12px] font-medium text-foreground'>{m.label}</span>
                <span className='mt-0.5 block text-[11px] leading-snug text-muted-foreground'>{m.desc}</span>
              </span>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}

/** 输入区内的轻量任务确认条（不再弹全屏对话框）。 */
export function AgentTaskSheet({
  preview,
  prompt,
  model,
  loading,
  mode,
  attachments,
  projectName,
  onCancel,
  onConfirm,
}: {
  preview: AgentPreview
  prompt: string
  model: string
  loading?: boolean
  mode: string
  attachments?: Attachment[]
  projectName?: string
  onCancel: () => void
  onConfirm: (maxCost: number) => void
}) {
  const byok = Boolean(preview.byok)
  const defaultCap = preview.free || byok ? 0 : preview.max_cost_cny || 5
  const [cap, setCap] = useState<number>(defaultCap)
  useEffect(() => {
    setCap(defaultCap)
  }, [defaultCap, model])

  const maxCap = Math.max(1, preview.max_cap_cny || 20)
  const disabled = Boolean(loading) || (!byok && !preview.free && !preview.enough_balance)
  const estOverCap = !byok && !preview.free && cap > 0 && preview.est_cost_cny > cap

  return (
    <div className='xjv-agent-sheet mb-2 rounded-2xl border border-border/80 bg-card px-3.5 py-3 shadow-[0_8px_28px_rgba(15,23,42,0.07)]'>
      <div className='flex items-center gap-2'>
        <span className='inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-foreground text-background'>
          <Bot className='h-3.5 w-3.5' />
        </span>
        <div className='min-w-0 flex-1'>
          <div className='flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[12.5px]'>
            <b className='font-semibold text-foreground'>准备交给 Agent</b>
            <span className='text-[11px] text-muted-foreground'>· {AGENT_MODE_LABEL[mode] || '变更前确认'}</span>
          </div>
          <div className='mt-0.5 truncate text-[11px] text-muted-foreground'>
            {model} · 约 {preview.est_steps} 步{projectName ? ` · 项目 ${projectName}` : ''}{byok ? ' · 使用你的 API Key' : preview.free ? ' · 免费' : ` · 预估 ¥${preview.est_cost_cny.toFixed(2)}`}
          </div>
        </div>
        <button
          type='button'
          aria-label='取消任务'
          onClick={onCancel}
          disabled={Boolean(loading)}
          className='rounded-lg p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-40'
        >
          <X className='h-3.5 w-3.5' />
        </button>
      </div>

      <div className='mt-2 rounded-xl bg-muted/45 px-2.5 py-2 text-[11.5px] leading-relaxed text-muted-foreground'>
        {prompt.length > 160 ? prompt.slice(0, 160) + '…' : prompt}
        {attachments && attachments.length > 0 && (
          <div className='mt-1 flex flex-wrap gap-1.5'>
            {attachments.map((a) => (
              <span key={a.id} className='inline-flex max-w-full items-center gap-1 rounded-md bg-background/80 px-1.5 py-0.5 text-[10.5px] text-foreground/80'>
                {a.kind === 'image' ? <Eye className='h-3 w-3 shrink-0' /> : <FileText className='h-3 w-3 shrink-0' />}
                <span className='truncate'>{a.name}</span>
              </span>
            ))}
          </div>
        )}
      </div>

      {byok ? (
        <div className='mt-2.5 text-[11px] text-muted-foreground'>使用你配置的中转 API Key 执行，费用由对应中转站结算，不占用站内余额；最多 {preview.max_steps} 步。</div>
      ) : !preview.free ? (
        <div className='mt-2.5 flex flex-wrap items-center gap-2'>
          <span className='text-[11px] text-muted-foreground'>单任务上限</span>
          {[3, 5, 10, 20].filter((v) => v <= maxCap).map((v) => (
            <button
              key={v}
              type='button'
              onClick={() => setCap(v)}
              className={cn(
                'rounded-full border px-2 py-0.5 text-[11px] transition-colors',
                cap === v ? 'border-foreground bg-foreground text-background' : 'border-border text-muted-foreground hover:bg-muted/60'
              )}
            >
              ¥{v}
            </button>
          ))}
          <span className='ml-auto text-[11px] font-medium text-foreground'>余额 ¥{preview.balance_cny.toFixed(2)}</span>
        </div>
      ) : (
        <div className='mt-2.5 text-[11px] text-emerald-700'>免费模型任务，不扣余额；最多 {preview.max_steps} 步。</div>
      )}
      {estOverCap && (
        <div className='mt-1.5 text-[11px] text-amber-700'>预估费用高于上限，任务可能在上限处提前停止。</div>
      )}
      {!byok && !preview.free && !preview.enough_balance && (
        <div className='mt-1.5 text-[11px] text-red-600'>余额不足（当前约 ¥{preview.balance_cny.toFixed(2)}），请先充值或换免费模型。</div>
      )}

      <div className='mt-3 flex items-center justify-end gap-2'>
        <button
          type='button'
          onClick={onCancel}
          disabled={Boolean(loading)}
          className='rounded-xl px-3 py-1.5 text-[12px] text-muted-foreground hover:bg-muted/60 disabled:opacity-40'
        >
          取消
        </button>
        <button
          type='button'
          disabled={disabled}
          onClick={() => {
            requestAgentNotificationPermission()
            onConfirm(preview.byok || preview.free ? 0 : cap)
          }}
          className='inline-flex items-center gap-1.5 rounded-xl bg-foreground px-3.5 py-1.5 text-[12px] font-medium text-background hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-30'
        >
          {loading && <Loader2 className='h-3.5 w-3.5 animate-spin' />}
          开始任务
        </button>
      </div>
    </div>
  )
}
