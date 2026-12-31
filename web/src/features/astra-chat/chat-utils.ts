import { contextCutoffIndex } from './threads'
import { loadActive, loadConversations, loadDefaultTier } from './storage'
import type { Attachment, Conversation, Reply, TierKey, Turn } from './types'

const QUOTA_PER_UNIT = 500000
const USD_RATE = 7.3

export type AgentAccessMode = 'site' | 'provider'

export function readAccessMode(scopeKey: string): AgentAccessMode {
  try {
    return window.localStorage.getItem(`astra_agent_access_mode_${scopeKey}`) === 'provider' ? 'provider' : 'site'
  } catch {
    return 'site'
  }
}

export function uid(): string {
  return crypto.randomUUID()
}

export function quotaToCNY(q?: number | null): number {
  if (!q) return 0
  return (q / QUOTA_PER_UNIT) * USD_RATE
}

export function fmtCost(v?: number | null): string {
  if (v == null || !Number.isFinite(v)) return ''
  if (v <= 0) return '¥0'
  if (v < 0.01) return `¥${  v.toFixed(4)}`
  return `¥${  v.toFixed(2)}`
}

export function fmtDuration(ms?: number): string {
  if (ms == null) return ''
  if (ms < 1000) return `${Math.round(ms)  }ms`
  return `${(ms / 1000).toFixed(1)  }s`
}

export function fmtInt(v?: number | null): string {
  if (v == null || !Number.isFinite(Number(v))) return ''
  return Math.round(Number(v)).toLocaleString('zh-CN')
}

export function fmtTps(v?: number | null): string {
  if (v == null || !Number.isFinite(v) || v <= 0) return ''
  return v >= 100 ? `${Math.round(v)} tok/s` : `${v.toFixed(1)} tok/s`
}

export function deriveAgentTitle(text: string): string {
  const clean = text
    .replaceAll(/\s+/g, ' ')
    .replace(/^(?:请你?|麻烦你?|能不能|可以)?\s*(?:帮我|帮忙|给我)?\s*/, '')
    .trim()
  if (!clean) return 'Agent 任务'
  const first = clean.split(/[。！？!?；;\n]/)[0].trim()
  if (first.length <= 32) return first
  const comma = first.search(/[，,]/)
  if (comma >= 8 && comma <= 30) return first.slice(0, comma)
  return `${first.slice(0, 32)  }…`
}

/** 主聊天不再单设「Agent 模式」开关；涉及文件、代码、批量处理等可执行任务时自动按 Agent 任务处理。 */
export function looksLikeAgentTask(text: string, attachments: Attachment[]): boolean {
  const t = text.trim()
  if (!t) return false
  // 纯附件问答仍走普通对话；如果文字本身是文件/代码任务再交给 Agent
  if (attachments.length > 0 && !/(文件|目录|文件夹|代码|脚本|项目|表格|文档)/.test(t)) return false
  return [
    /(当前|这个|项目|工作区|本地).{0,8}(目录|文件|文件夹|工作区)/,
    /(工作区|项目|当前目录|本地).{0,12}(创建|新建|写入|生成|保存|修改|编辑|删除|读取|列出|整理|处理)/,
    /(创建|新建|写入|生成|保存|修改|编辑|删除|重命名|读取|列出|整理|处理).{0,24}\.[a-z0-9]{2,5}\b/i,
    /(创建|新建|生成|写入|保存|修改|编辑|删除|重命名|移动|复制|读取|列出|查看|打开).{0,16}(文件|目录|文件夹|脚本|代码|项目|程序|网页|网站|应用|表格|文档)/,
    /(批量|自动化|整理成|导出成?|转换格式|爬取|抓取)/,
    /(运行|执行|安装|部署|调试|修复).{0,8}(命令|脚本|代码|程序|测试|项目|错误|报错|bug)/i,
    /(帮我|请|你来).{0,12}(写|做|生成|整理|制作|开发|搭建|实现).{0,20}(工具|脚本|程序|网页|网站|应用|项目|插件|接口|页面|功能|小工具|表格|文档|ppt|pdf|excel|csv|报告)/i,
  ].some((re) => re.test(t))
}

type ReplyMetrics = {
  firstTokenMs: number | null
  totalMs: number | null
  tps: number | null
  promptTokens: number | null
  completionTokens: number | null
  cachedTokens: number | null
  cacheRate: number | null
  cost: number | null
}

export function getReplyMetrics(reply: Reply): ReplyMetrics {
  const usage = reply.usage
  const promptTokens = usage?.prompt_tokens ?? null
  const completionTokens = usage?.completion_tokens ?? null
  const cachedTokens = usage?.prompt_tokens_details?.cached_tokens ?? null
  const cacheRate =
    promptTokens != null && promptTokens > 0 && cachedTokens != null
      ? Math.max(0, Math.min(100, Math.round((cachedTokens / promptTokens) * 100)))
      : null
  let tps: number | null = null
  if (completionTokens != null && completionTokens > 0 && reply.durationMs != null && reply.durationMs > 0) {
    const generationMs =
      reply.firstTokenMs != null
        ? Math.max(reply.durationMs - reply.firstTokenMs, 100)
        : reply.durationMs
    if (generationMs > 0) tps = completionTokens / (generationMs / 1000)
  }
  return {
    firstTokenMs: reply.firstTokenMs ?? null,
    totalMs: reply.durationMs ?? null,
    tps,
    promptTokens,
    completionTokens,
    cachedTokens,
    cacheRate,
    cost: reply.costCNY ?? null,
  }
}

export function createConversation(tier: TierKey): Conversation {
  const now = Date.now()
  return {
    id: uid(),
    title: '新对话',
    createdAt: now,
    updatedAt: now,
    mode: 'single',
    tier,
    compareModels: [],
    deepThink: true,
    webSearch: false,
    agentMode: false,
    agentPermissionMode: 'guarded',
    agentGoalMode: false,
    agentGoal: '',
    agentAcceptance: '',
    agentAllowlist: '',
    systemPrompt: '',
    temperature: 0.7,
    turns: [],
  }
}

export type ChatMsg = { role: string; content: unknown }

function buildUserContent(text: string, attachments: Attachment[]): unknown {
  let all = text
  const images: Attachment[] = []
  for (const a of attachments) {
    if (a.kind === 'image' && a.dataUrl) images.push(a)
    else if (a.kind === 'text' && a.text) all += `\n\n【文件：${a.name}】\n${a.text}`
  }
  if (images.length) {
    const parts: Array<Record<string, unknown>> = [{ type: 'text', text: all.trim() || '请看图片' }]
    for (const im of images) parts.push({ type: 'image_url', image_url: { url: im.dataUrl } })
    return parts
  }
  return all
}

function messageWeight(m: ChatMsg): number {
  return typeof m.content === 'string' ? m.content.length : 1500
}

function trimMessages(msgs: ChatMsg[]): ChatMsg[] {
  let total = msgs.reduce((n, m) => n + messageWeight(m), 0)
  const out = [...msgs]
  // 保留开头的系统消息（角色设定、长期记忆、压缩摘要、联网资料），只裁历史轮次。
  // 按完整问答组删除，避免留下没有问题的孤立 assistant 消息。
  let i = 0
  while (i < out.length && out[i].role === 'system') i++
  while (total > 60000 && out.length - i > 2 && i < out.length - 1) {
    let count = 1
    if (out[i].role === 'user' && i + 1 < out.length - 1 && out[i + 1].role === 'assistant') count = 2
    if (i + count > out.length - 1) count = Math.max(1, out.length - 1 - i)
    const removed = out.splice(i, count)
    total -= removed.reduce((n, m) => n + messageWeight(m), 0)
  }
  return out
}

interface WebSearchItem {
  title: string
  url: string
  snippet: string
}

/** 联网搜索：调站内 /api/astra/search（Bing 检索），把结果整理成给模型的资料段落 */
export async function webSearchContext(q: string): Promise<string> {
  try {
    const res = await fetch(`/api/astra/search?count=6&q=${  encodeURIComponent(q)}`)
    if (!res.ok) return ''
    const j = (await res.json()) as { data?: { results?: WebSearchItem[] } }
    const list = j?.data?.results || []
    if (!list.length) return ''
    const lines = list.map(
      (r, i) => `[${i + 1}] ${r.title}\n${r.url}\n${(r.snippet || '').slice(0, 300)}`
    )
    return `以下是刚联网检索到的网页结果（${new Date().toLocaleString('zh-CN')}，来源 Bing）：\n${lines.join('\n\n')}\n\n回答要求：优先依据以上资料作答；用到了哪条资料，就在对应句末附上它的网址；资料不足或与问题无关时如实说明，不要编造。`
  } catch {
    return ''
  }
}

export function buildMessages(conv: Conversation, newTurn: Turn, forModel: string, memories?: string[]): ChatMsg[] {
  const msgs: ChatMsg[] = []
  if (conv.systemPrompt.trim()) msgs.push({ role: 'system', content: conv.systemPrompt.trim() })
  if (memories && memories.length) {
    msgs.push({
      role: 'system',
      content: `以下是用户保存的长期记忆，回答时请自然参考（不要逐条复述）：\n${  memories.map((x) => `- ${  x}`).join('\n')}`,
    })
  }
  if (newTurn.searchContext) msgs.push({ role: 'system', content: newTurn.searchContext })
  const cutoff = contextCutoffIndex(conv)
  if (conv.summary && cutoff >= 0) {
    msgs.push({
      role: 'system',
      content:
        `以下是此前对话的压缩摘要（覆盖到当前聊天记录的前 ${cutoff + 1} 轮，原始消息仍保留在界面中；请把摘要作为背景继续回答，需要细节时可以向用户确认）：\n${conv.summary}`,
    })
  }
  for (let i = 0; i < conv.turns.length; i++) {
    if (cutoff >= 0 && i <= cutoff) continue
    const t = conv.turns[i]
    msgs.push({ role: 'user', content: buildUserContent(t.expandedUserText || t.userText, t.attachments) })
    const rep =
      t.replies.find((r) => r.model === forModel && r.status === 'done' && r.content) ||
      t.replies.find((r) => r.status === 'done' && r.content)
    if (rep) {
      msgs.push({ role: 'assistant', content: rep.content })
    } else if (t.agentTaskId) {
      const ar = (t.agentResult || '').trim()
      const ae = (t.agentError || '').trim()
      if (ar) msgs.push({ role: 'assistant', content: `此前 Agent 任务 #${t.agentTaskId} 的最终结果：\n${ar}` })
      else if (ae) msgs.push({ role: 'assistant', content: `此前 Agent 任务 #${t.agentTaskId} 未完成：${ae}` })
    }
  }
  msgs.push({ role: 'user', content: buildUserContent(newTurn.expandedUserText || newTurn.userText, newTurn.attachments) })
  return trimMessages(msgs)
}

export function initScope(scope: string): { convs: Conversation[]; activeId: string } {
  const loaded = loadConversations(scope)
  const convs = loaded.length ? loaded : [createConversation(loadDefaultTier())]
  const saved = loadActive(scope)
  const activeId = saved && convs.some((c) => c.id === saved) ? saved : convs[0].id
  return { convs, activeId }
}
