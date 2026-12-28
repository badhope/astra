export type TierKey = 'saving' | 'balanced' | 'strong'

export interface Attachment {
  id: string
  kind: 'image' | 'text'
  name: string
  dataUrl?: string
  text?: string
  size?: number
}

export interface Usage {
  prompt_tokens?: number
  completion_tokens?: number
  total_tokens?: number
  prompt_tokens_details?: { cached_tokens?: number }
}

export interface Reply {
  id: string
  model: string
  group?: string
  tier?: TierKey
  content: string
  reasoning?: string
  status: 'streaming' | 'done' | 'error' | 'stopped'
  error?: string
  errorCode?: string
  errorStatus?: number
  startedAt: number
  firstTokenMs?: number
  durationMs?: number
  usage?: Usage
  costCNY?: number | null
  pct?: number | null
}

export interface Turn {
  id: string
  createdAt: number
  userText: string
  /** 使用斜杠指令后展开给模型的完整提示词；界面仍显示用户输入的原文 */
  expandedUserText?: string
  attachments: Attachment[]
  searchContext?: string
  /** Agent 模式下该轮对应的后台任务 id */
  agentTaskId?: number
  agentModel?: string
  /** Agent 任务最终结果/错误，供后续普通对话与上下文压缩使用 */
  agentResult?: string
  agentError?: string
  replies: Reply[]
}

export interface Conversation {
  id: string
  title: string
  createdAt: number
  updatedAt: number
  pinned?: boolean
  folder?: string
  mode: 'single' | 'compare'
  tier: TierKey
  preferredModel?: string
  scenario?: string
  compareModels: string[]
  deepThink: boolean
  webSearch: boolean
  /** 主聊天内的 Agent 模式：多步检索/读写文件/运行代码 */
  agentMode?: boolean
  /** Agent 执行权限：plan / guarded / edit / build */
  agentPermissionMode?: string
  /** Agent 目标模式与验收标准（随会话保存，避免切换对话后串用） */
  agentGoalMode?: boolean
  agentGoal?: string
  agentAcceptance?: string
  /** Agent 任务级额外出站域名白名单（逗号/空格分隔） */
  agentAllowlist?: string
  /** 上下文压缩摘要：覆盖到 summaryThroughTurnId 为止的历史轮次；界面仍保留原消息 */
  summary?: string
  summaryThroughTurnId?: string
  summaryAt?: number
  summaryModel?: string
  summarySavedChars?: number
  /** 分支来源信息（仅用于界面提示） */
  forkedFromTitle?: string
  forkedFromTurn?: number
  systemPrompt: string
  temperature: number
  turns: Turn[]
}