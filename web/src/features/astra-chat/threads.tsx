import { ChevronDown, ChevronUp, Command, GitBranch, Minimize2, RotateCcw, Terminal, Trash2, X } from 'lucide-react'
import { useState } from 'react'

import type { Conversation, Turn } from './types'

export interface SystemCommand {
  name: string
  title: string
  description: string
  usage: string
  example: string
}

/** 对话级系统命令：在发送前拦截，不消耗模型额度（/compact 的模型摘要除外）。 */
export const SYSTEM_COMMANDS: SystemCommand[] = [
  {
    name: 'compact',
    title: '压缩上下文',
    description: '把较早的对话压成一份结构化摘要，界面保留原消息，后续回答只带摘要与最近几轮',
    usage: '/compact [保留最近轮数]',
    example: '/compact 4',
  },
  {
    name: 'fork',
    title: '创建分支',
    description: '复制当前对话为一个新分支，在原对话继续尝试另一条思路',
    usage: '/fork',
    example: '/fork',
  },
  {
    name: 'rewind',
    title: '回退一步',
    description: '删除最后一条提问及其回答，回到发送前的位置',
    usage: '/rewind',
    example: '/rewind',
  },
  {
    name: 'new',
    title: '新建对话',
    description: '开启一条空白对话',
    usage: '/new',
    example: '/new',
  },
  {
    name: 'export',
    title: '导出 Markdown',
    description: '把当前对话导出为 Markdown 文件',
    usage: '/export',
    example: '/export',
  },
  {
    name: 'help',
    title: '命令帮助',
    description: '查看所有对话命令与斜杠指令用法',
    usage: '/help',
    example: '/help',
  },
]

const SYSTEM_COMMAND_RE = /^\/([a-z][a-z0-9_-]*)(?:\s+([\s\S]*))?$/

export function parseSystemCommand(text: string): { command: SystemCommand; args: string } | null {
  const m = SYSTEM_COMMAND_RE.exec(text.trim())
  if (!m) return null
  const name = m[1].toLowerCase()
  const command = SYSTEM_COMMANDS.find((c) => c.name === name)
  if (!command) return null
  return { command, args: (m[2] || '').trim() }
}

export function filterSystemCommands(query: string): SystemCommand[] {
  const q = query.trim().toLowerCase()
  if (!q) return SYSTEM_COMMANDS
  const starts: SystemCommand[] = []
  const rest: SystemCommand[] = []
  for (const c of SYSTEM_COMMANDS) {
    if (c.name.startsWith(q)) starts.push(c)
    else if (c.name.includes(q) || c.title.includes(q) || c.description.includes(q)) rest.push(c)
  }
  return [...starts, ...rest]
}

function isCJK(code: number): boolean {
  return (
    (code >= 0x2e80 && code <= 0x9fff) ||
    (code >= 0xf900 && code <= 0xfaff) ||
    (code >= 0xff00 && code <= 0xffef) ||
    (code >= 0x3000 && code <= 0x303f)
  )
}

/** 粗略估算 token 数：中文按 1 字 ≈ 1 token，其余字符按 4 字符 ≈ 1 token。仅用于展示压缩前后规模。 */
export function estimateTokens(text: string): number {
  let cjk = 0
  let other = 0
  for (const ch of text) {
    if (isCJK(ch.codePointAt(0) || 0)) cjk += 1
    else other += 1
  }
  return Math.ceil(cjk + other / 4)
}

export function formatTokenCount(n: number): string {
  if (n >= 1000000) return `${(n / 1000000).toFixed(1).replace(/\.0$/, '')  }M`
  if (n >= 1000) return `${(n / 1000).toFixed(1).replace(/\.0$/, '')  }k`
  return String(Math.max(0, Math.round(n)))
}

function turnText(t: Turn): string {
  let s = (t.userText || '') + (t.expandedUserText || '')
  for (const a of t.attachments || []) s += a.text || ''
  s += t.agentResult || ''
  const rep = bestReply(t)
  if (rep) s += rep.content || ''
  return s
}

function bestReply(t: Turn) {
  if (!t.replies || !t.replies.length) return null
  const done = t.replies.filter((r) => r.status === 'done' && r.content)
  if (done.length) return done[0]
  return t.replies.find((r) => r.content) || null
}

export function contextCutoffIndex(conv: Conversation): number {
  if (!conv.summary || !conv.summaryThroughTurnId) return -1
  return conv.turns.findIndex((t) => t.id === conv.summaryThroughTurnId)
}

/** 压缩覆盖 [0..throughIndex] 轮后，大约减少的字符数与 token 数。 */
export function summarySavings(
  conv: Conversation,
  throughIndex: number,
  summary: string
): { coveredTurns: number; savedChars: number; savedTokens: number } {
  if (throughIndex < 0) return { coveredTurns: 0, savedChars: 0, savedTokens: 0 }
  let before = 0
  let beforeTokens = 0
  for (let i = 0; i <= throughIndex && i < conv.turns.length; i++) {
    const text = turnText(conv.turns[i])
    before += text.length
    beforeTokens += estimateTokens(text)
  }
  const savedChars = Math.max(0, before - summary.length)
  return {
    coveredTurns: Math.min(throughIndex + 1, conv.turns.length),
    savedChars,
    savedTokens: Math.max(0, beforeTokens - estimateTokens(summary)),
  }
}

function compactLine(text: string, max: number): string {
  const s = text.replaceAll(/\s+/g, ' ').trim()
  return s.length > max ? `${s.slice(0, max - 1)  }…` : s
}

function assistantDigest(t: Turn, max = 180): string {
  const agentResult = (t.agentResult || '').trim()
  if (agentResult) return compactLine(agentResult, max)
  const rep = bestReply(t)
  if (rep?.content) return compactLine(rep.content, max)
  if (t.agentError) return compactLine(`任务未完成：${t.agentError}`, max)
  if (t.agentTaskId) return `[Agent 任务 #${t.agentTaskId}${t.agentModel ? ` · ${  t.agentModel}` : ''}]`
  return ''
}

/** 把要压缩的轮次拼成模型可读的转录文本，限制总长度避免压缩请求本身过长。 */
export function buildCompactTranscript(conv: Conversation, throughIndex: number): string {
  const end = Math.min(throughIndex, conv.turns.length - 1)
  if (end < 0) return ''
  const MAX = 16000
  const buildBlocks = (qLimit: number, aLimit: number, oneLine: boolean): string[] => {
    const blocks: string[] = []
    for (let i = 0; i <= end; i++) {
      const t = conv.turns[i]
      const user = (t.expandedUserText || t.userText || '').trim()
      const q = compactLine(user || `（附带了 ${t.attachments.length} 个文件）`, qLimit)
      const digest = assistantDigest(t, aLimit)
      if (oneLine) {
        const parts = [`${i + 1}. ${q}`]
        if (digest) parts.push(digest)
        blocks.push(parts.join(' → '))
      } else {
        const lines: string[] = [`【第 ${i + 1} 轮 · 用户】`, q]
        if (t.attachments.length) {
          lines.push(`（附件：${t.attachments.map((a) => a.name).join('、').slice(0, 160)}）`)
        }
        if (digest) {
          lines.push(`【第 ${i + 1} 轮 · 回答（${bestReply(t)?.model || (t.agentTaskId ? 'Agent' : '助手')}）】`, digest)
        }
        blocks.push(lines.join('\n'))
      }
    }
    return blocks
  }
  let blocks = buildBlocks(1200, 180, false)
  let out = blocks.join('\n\n')
  if (out.length <= MAX) return out
  // 不丢弃中间轮次：逐步缩短每轮预算，按时间顺序保留全部已压缩轮次。
  let qLimit = 900
  let aLimit = 150
  for (let iter = 0; iter < 6 && out.length > MAX; iter++) {
    const ratio = Math.max(0.05, MAX / out.length)
    qLimit = Math.max(20, Math.floor(qLimit * ratio))
    aLimit = Math.max(14, Math.floor(aLimit * ratio))
    blocks = buildBlocks(qLimit, aLimit, false)
    out = blocks.join('\n\n')
  }
  if (out.length > MAX) {
    qLimit = Math.max(10, qLimit)
    aLimit = Math.max(8, aLimit)
    out = buildBlocks(qLimit, aLimit, true).join('\n')
  }
  if (out.length > MAX) {
    const n = Math.max(1, end + 1)
    const per = Math.max(22, Math.floor((MAX - n) / n))
    const lines: string[] = []
    for (let i = 0; i <= end; i++) {
      const t = conv.turns[i]
      const q = compactLine((t.expandedUserText || t.userText || '').replaceAll(/\s+/g, ' ').trim() || '（无文字）', Math.max(8, Math.floor(per * 0.55)))
      const a = assistantDigest(t, Math.max(6, Math.floor(per * 0.4)))
      lines.push(`${i + 1}. ${q}${a ? ` → ${  a}` : ''}`)
    }
    out = lines.join('\n')
    if (out.length > MAX) {
      // 极端超长对话：优先保留最近轮次（尾部），只裁剪最早轮次，并明确提示省略数量。
      const lastCount = Math.min(lines.length, Math.max(1, Math.floor((end + 1) * 0.5)))
      let firstCount = Math.min(Math.max(1, Math.floor((end + 1) * 0.3)), lines.length - lastCount)
      const noteFor = (n: number) => `（中间 ${Math.max(0, lines.length - n - lastCount)} 轮因压缩输入长度限制未逐轮列出）`
      while (
        firstCount > 0 &&
        [...lines.slice(0, firstCount), noteFor(firstCount), ...lines.slice(-lastCount)].join('\n').length > MAX
      ) {
        firstCount--
      }
      const note = noteFor(firstCount)
      const tailText = lines.slice(-lastCount).join('\n')
      const headText = firstCount > 0 ? lines.slice(0, firstCount).join('\n') : ''
      out = headText ? [headText, note, tailText].join('\n') : [note, tailText].join('\n')
      if (out.length > MAX) {
        // 极端情况下仍以最近轮次（尾部）为优先，保留完整尾部并截去最早部分。
        const budgetForTail = Math.max(0, MAX - note.length - 1)
        const keptTail = tailText.slice(Math.max(0, tailText.length - budgetForTail))
        out = [note, keptTail].join('\n').slice(0, MAX)
      }
    }
  }
  return out
}

export function compactMessages(conv: Conversation, throughIndex: number): Array<{ role: string; content: string }> {
  return [
    {
      role: 'system',
      content:
        '你是对话上下文压缩助手。把较早的对话整理成供后续模型继续对话使用的交接摘要。只保留对后续回答真正有用的事实、结论、约束和未完成事项，不编造未出现的信息，不写寒暄。使用简洁中文，按以下小标题输出（没有内容可写“无”）：\n1. 对话主题与目标\n2. 已确认的结论与事实\n3. 关键数据、代码、文件名或引用\n4. 未完成事项与下一步\n5. 用户偏好与约束\n总长度控制在 800 字以内。',
    },
    {
      role: 'user',
      content: `对话标题：${conv.title}\n\n以下是需要压缩的较早对话：\n${buildCompactTranscript(conv, throughIndex)}`,
    },
  ]
}

/** 模型不可用时的本地提取式摘要：不耗额度，保证压缩功能始终可用。 */
export function localCompactSummary(conv: Conversation, throughIndex: number): string {
  const end = Math.min(throughIndex, conv.turns.length - 1)
  const questions: string[] = []
  const points: string[] = []
  for (let i = 0; i <= end; i++) {
    const t = conv.turns[i]
    const q = compactLine(t.expandedUserText || t.userText || '', 90)
    if (q) questions.push(`${i + 1}. ${q}`)
    const a = assistantDigest(t, 130)
    if (a) points.push(`- ${compactLine(a, 130)}`)
  }
  const shownQuestions = questions.length > 14
    ? [...questions.slice(0, 4), `…（中间省略 ${questions.length - 14} 条较早提问）`, ...questions.slice(-10)]
    : questions
  const shownPoints = points.length > 12
    ? [...points.slice(0, 4), `- …（中间省略 ${points.length - 12} 条要点）`, ...points.slice(-8)]
    : points
  const lines = [
    `对话主题与目标：${compactLine(conv.title || '对话', 80)}（已压缩前 ${end + 1} 轮）`,
    '',
    '已讨论的问题：',
    ...(shownQuestions.length ? shownQuestions : ['- 无']),
    '',
    '已形成的回答要点：',
    ...(shownPoints.length ? shownPoints : ['- 无']),
    '',
    '未完成事项与下一步：请在此基础上继续回答；需要细节时可请用户补充或回看原对话。',
  ]
  return lines.join('\n').slice(0, 4000)
}

function cloneTurns(turns: Turn[]): Turn[] {
  return JSON.parse(JSON.stringify(turns)) as Turn[]
}

function newThreadId(): string {
  return crypto.randomUUID()
}

function clearSummaryFields(c: Conversation): Conversation {
  const next = { ...c }
  delete next.summary
  delete next.summaryThroughTurnId
  delete next.summaryAt
  delete next.summaryModel
  delete next.summarySavedChars
  return next
}

/** 从指定轮次（含）或整条对话创建分支；会清理不再覆盖的摘要。 */
export function forkConversation(conv: Conversation, fromTurnId?: string, titleOverride?: string): Conversation {
  let kept = conv.turns
  let turnIndex = conv.turns.length
  if (fromTurnId) {
    const idx = conv.turns.findIndex((t) => t.id === fromTurnId)
    if (idx >= 0) {
      kept = conv.turns.slice(0, idx + 1)
      turnIndex = kept.length
    }
  }
  const now = Date.now()
  const baseTitle = (conv.title || '对话').replace(/（分支）$/, '')
  const branch: Conversation = {
    ...conv,
    id: newThreadId(),
    title: (titleOverride || `${baseTitle}（分支）`).slice(0, 80),
    createdAt: now,
    updatedAt: now,
    pinned: false,
    turns: cloneTurns(kept),
    forkedFromTitle: conv.title,
    forkedFromTurn: turnIndex,
  }
  if (branch.summaryThroughTurnId && !branch.turns.some((t) => t.id === branch.summaryThroughTurnId)) {
    return clearSummaryFields(branch)
  }
  return branch
}

/** 回退到指定轮次（保留这一轮，删除其后所有轮次）；若摘要覆盖被删轮次则一并清除。 */
export function rewindConversation(conv: Conversation, toTurnId: string): Conversation {
  const idx = conv.turns.findIndex((t) => t.id === toTurnId)
  if (idx < 0) return conv
  const kept = conv.turns.slice(0, idx + 1)
  const next: Conversation = { ...conv, turns: cloneTurns(kept), updatedAt: Date.now() }
  if (next.summaryThroughTurnId && !kept.some((t) => t.id === next.summaryThroughTurnId)) {
    return clearSummaryFields(next)
  }
  return next
}

export function rewindLastTurn(conv: Conversation): Conversation {
  if (!conv.turns.length) return conv
  const previous = conv.turns.at(-2)
  if (conv.turns.length === 1 || !previous) return clearSummaryFields({ ...conv, turns: [], updatedAt: Date.now() })
  return rewindConversation(conv, previous.id)
}

export function ContextSummaryCard({
  conv,
  busy,
  onRecompact,
  onClear,
}: {
  conv: Conversation
  busy?: boolean
  onRecompact: () => void
  onClear: () => void
}) {
  const [open, setOpen] = useState(false)
  const idx = contextCutoffIndex(conv)
  if (idx < 0 || !conv.summary) return null
  const stats = summarySavings(conv, idx, conv.summary)
  return (
    <div className='astra-v-compact-card'>
      <div className='astra-v-compact-head'>
        <div className='min-w-0 flex-1'>
          <div className='astra-v-compact-title'>
            <Minimize2 className='h-3.5 w-3.5' />
            上下文已压缩
            <span className='astra-v-compact-meta'>
              覆盖 {stats.coveredTurns} 轮 · 约节省 {formatTokenCount(stats.savedTokens)} tokens
              {conv.summaryModel ? ` · ${conv.summaryModel}` : ''}
            </span>
          </div>
          <div className='astra-v-compact-sub'>界面保留全部原消息；后续回答只带摘要与后面的轮次，需要细节时会先向你确认。</div>
        </div>
        <div className='astra-v-compact-actions'>
          <button type='button' onClick={() => setOpen((v) => !v)} title={open ? '收起摘要' : '查看摘要'}>
            {open ? <ChevronUp className='h-3.5 w-3.5' /> : <ChevronDown className='h-3.5 w-3.5' />}
            {open ? '收起' : '查看'}
          </button>
          <button type='button' disabled={busy} onClick={onRecompact} title='重新生成压缩摘要'>
            {busy ? '压缩中…' : '重新压缩'}
          </button>
          <button type='button' disabled={busy} onClick={onClear} title='清除摘要，恢复发送全部历史消息'>
            <Trash2 className='h-3.5 w-3.5' />
            清除
          </button>
        </div>
      </div>
      {open && <pre className='astra-v-compact-body'>{conv.summary}</pre>}
    </div>
  )
}

export function SystemCommandsHelp({
  open,
  onClose,
  promptCount,
}: {
  open: boolean
  onClose: () => void
  promptCount: number
}) {
  if (!open) return null
  return (
    <div className='fixed inset-0 z-50 flex items-end justify-center bg-black/30 p-0 sm:items-center sm:p-4' onClick={onClose}>
      <div
        className='flex max-h-[86vh] w-full max-w-[560px] flex-col overflow-hidden rounded-t-3xl border border-border bg-card shadow-2xl sm:rounded-3xl'
        onClick={(e) => e.stopPropagation()}
      >
        <div className='flex h-12 shrink-0 items-center gap-2 border-b border-border px-4'>
          <Command className='h-4 w-4' />
          <span className='text-sm font-semibold text-foreground'>斜杠命令帮助</span>
          <button
            type='button'
            aria-label='关闭'
            onClick={onClose}
            className='ml-auto rounded-lg p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground'
          >
            <X className='h-4 w-4' />
          </button>
        </div>
        <div className='min-h-0 flex-1 overflow-y-auto px-4 py-4'>
          <p className='mb-3 text-xs leading-relaxed text-muted-foreground'>
            在输入框键入 <code className='rounded bg-muted px-1'>/</code> 会同时列出对话命令和提示词指令。对话命令直接回车执行；提示词指令会展开成完整提示词，后面可以跟补充内容。
          </p>
          <div className='mb-2 flex items-center gap-1.5 text-xs font-medium text-foreground'>
            <Terminal className='h-3.5 w-3.5 text-muted-foreground' />
            对话命令
          </div>
          <div className='mb-4 space-y-2'>
            {SYSTEM_COMMANDS.map((c) => (
              <div key={c.name} className='rounded-2xl border border-border bg-muted/10 p-3'>
                <div className='flex flex-wrap items-center gap-1.5'>
                  <span className='rounded-md bg-muted px-1.5 py-0.5 font-mono text-[11px] font-semibold text-primary'>/{c.name}</span>
                  <span className='text-xs font-medium text-foreground'>{c.title}</span>
                  <span className='font-mono text-[10.5px] text-muted-foreground/70'>{c.usage}</span>
                </div>
                <div className='mt-1 text-[11px] leading-relaxed text-muted-foreground'>{c.description}</div>
              </div>
            ))}
          </div>
          <div className='mb-2 flex items-center gap-1.5 text-xs font-medium text-foreground'>
            <GitBranch className='h-3.5 w-3.5 text-muted-foreground' />
            提示词指令（{promptCount} 条）
          </div>
          <p className='text-[11px] leading-relaxed text-muted-foreground'>
            例如 <code className='rounded bg-muted px-1'>/review 这段代码</code>、<code className='rounded bg-muted px-1'>/plan 上线前检查</code>。登录后可以在「指令」面板新建和管理自己的提示词模板。
          </p>
          <div className='mt-4 flex items-center gap-2 rounded-2xl bg-muted/30 p-3 text-[11px] leading-relaxed text-muted-foreground'>
            <RotateCcw className='h-4 w-4 shrink-0' />
            对话中的每一条提问下方也有「分支」与「回退到此处」按钮：分支会复制到该轮为止的对话，回退会删除该轮之后的对话，操作前都会二次确认（分支除外）。
          </div>
        </div>
      </div>
    </div>
  )
}
