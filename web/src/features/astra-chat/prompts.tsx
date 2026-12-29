import { confirmAction } from '@/components/ui/confirm-host'
import { Command, Loader2, Pencil, Plus, Sparkles, Trash2, X } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'

import {
  createAgentPrompt,
  deleteAgentPrompt,
  listAgentPrompts,
  updateAgentPrompt,
  type AgentPromptLimits,
  type AgentPromptTemplate,
} from './agent'

/** 游客或接口失败时的内置指令兜底，与后端内置指令保持一致。 */
export const BUILTIN_PROMPT_TEMPLATES: AgentPromptTemplate[] = [
  {
    id: 0,
    name: 'review',
    title: '代码审查',
    description: '按严重程度审查代码或方案，给出文件位置与修改建议',
    content:
      '请审查下面的代码或方案，按严重程度（高/中/低）列出问题。每条写清：位置（文件:行或模块）、影响、触发条件、修改建议；没有发现问题的部分也简要说明检查范围。只指出真实存在的问题，不要泛泛而谈。\n\n待审查内容：\n{{args}}',
    source: 'builtin',
    builtin: true,
    readonly: true,
  },
  {
    id: 0,
    name: 'explain',
    title: '代码解释',
    description: '逐段解释代码作用、数据流与潜在坑',
    content:
      '请解释下面代码的作用与执行流程：先给一句话概括，再按关键步骤说明数据流与状态变化，最后指出边界条件、潜在坑和可读性改进建议。\n\n代码：\n{{args}}',
    source: 'builtin',
    builtin: true,
    readonly: true,
  },
  {
    id: 0,
    name: 'test',
    title: '补测试',
    description: '为功能或代码设计可运行测试，覆盖边界与错误输入',
    content:
      '请为下面的功能或代码设计可运行的测试用例，覆盖正常路径、边界条件和错误输入；说明每个用例验证什么，如果信息不足请先列出需要补充的假设，不要编造不存在的接口。\n\n目标：\n{{args}}',
    source: 'builtin',
    builtin: true,
    readonly: true,
  },
  {
    id: 0,
    name: 'polish',
    title: '润色文字',
    description: '保持原意，去掉模板化腔调，增强画面感与节奏',
    content:
      '请润色下面的文字：保持事实、观点和确定程度不变，语言自然、有画面感与节奏，去掉空话、套话和模板化 AI 腔，直接给出润色后的版本，不要附加解释。\n\n原文：\n{{args}}',
    source: 'builtin',
    builtin: true,
    readonly: true,
  },
  {
    id: 0,
    name: 'plan',
    title: '拆解计划',
    description: '把目标拆成可执行步骤，标出产出、依赖、验收与风险',
    content:
      '请把下面的目标拆成可执行的步骤清单：每一步写清要做什么、产出物、依赖和验收标准，并指出主要风险与需要提前确认的信息。\n\n目标：\n{{args}}',
    source: 'builtin',
    builtin: true,
    readonly: true,
  },
]

const SLASH_COMMAND_RE = /^\/([a-zA-Z0-9][a-zA-Z0-9_-]{0,29})(?:\s+([\s\S]*))?$/
const SLASH_QUERY_RE = /^\/([a-zA-Z0-9_-]*)$/
const ARG_PLACEHOLDER_RE = /\{\{\s*args\s*\}\}|\$ARGUMENTS/

/** 输入框只输入了 `/xxx` 时返回过滤词，用于弹出指令菜单。 */
export function slashQueryOf(text: string): string | null {
  const m = SLASH_QUERY_RE.exec(text.trimStart())
  return m ? m[1].toLowerCase() : null
}

export function findSlashTemplate(
  text: string,
  templates: AgentPromptTemplate[]
): { template: AgentPromptTemplate; args: string } | null {
  const m = SLASH_COMMAND_RE.exec(text.trimStart())
  if (!m) return null
  const name = m[1].toLowerCase()
  const template = templates.find((t) => t.name.toLowerCase() === name)
  if (!template) return null
  return { template, args: (m[2] || '').trim() }
}

export function expandPromptTemplate(template: AgentPromptTemplate, args: string): string {
  const raw = template.content || ''
  const hasPlaceholder = ARG_PLACEHOLDER_RE.test(raw)
  let out = raw.replace(ARG_PLACEHOLDER_RE, args).trim()
  if (args && !hasPlaceholder) out = `${out}\n\n补充要求：\n${args}`
  return out
}

/** 如果输入以 `/指令名` 开头且命中模板，返回展开后的提示词；否则返回 null。 */
export function expandSlashInput(text: string, templates: AgentPromptTemplate[]): string | null {
  const found = findSlashTemplate(text, templates)
  if (!found) return null
  return expandPromptTemplate(found.template, found.args)
}

export function filterSlashTemplates(query: string, templates: AgentPromptTemplate[]): AgentPromptTemplate[] {
  const q = query.trim().toLowerCase()
  if (!q) return templates
  const starts: AgentPromptTemplate[] = []
  const rest: AgentPromptTemplate[] = []
  for (const t of templates) {
    const name = t.name.toLowerCase()
    if (name.startsWith(q)) starts.push(t)
    else if (name.includes(q) || t.title.toLowerCase().includes(q) || t.description.toLowerCase().includes(q)) rest.push(t)
  }
  return [...starts, ...rest]
}

export function useAgentPrompts(isLoggedIn: boolean, showToast: (m: string) => void) {
  const [items, setItems] = useState<AgentPromptTemplate[]>(BUILTIN_PROMPT_TEMPLATES)
  const [limits, setLimits] = useState<AgentPromptLimits | null>(null)
  const [open, setOpen] = useState(false)
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)

  const refresh = useCallback(async () => {
    if (!isLoggedIn) {
      setItems(BUILTIN_PROMPT_TEMPLATES)
      setLimits(null)
      return
    }
    setLoading(true)
    const r = await listAgentPrompts()
    setLoading(false)
    if (r.ok && r.items && r.items.length) {
      setItems(r.items)
      if (r.limits) setLimits(r.limits)
    } else {
      setItems(BUILTIN_PROMPT_TEMPLATES)
      if (!r.ok && r.message) showToast(r.message)
    }
  }, [isLoggedIn, showToast])

  useEffect(() => {
    if (!isLoggedIn) {
      setItems(BUILTIN_PROMPT_TEMPLATES)
      setLimits(null)
      setOpen(false)
      return
    }
    void refresh()
  }, [isLoggedIn, refresh])

  const save = useCallback(
    async (
      payload: { name: string; title: string; description: string; content: string },
      id?: number
    ): Promise<boolean> => {
      setSaving(true)
      const r = id ? await updateAgentPrompt(id, payload) : await createAgentPrompt(payload)
      setSaving(false)
      if (!r.ok || !r.template) {
        showToast(r.message || '保存指令失败')
        return false
      }
      setItems((prev) => {
        const rest = prev.filter((t) => t.id !== r.template!.id && !(t.source === 'user' && t.name.toLowerCase() === r.template!.name.toLowerCase()))
        return [r.template!, ...rest]
      })
      showToast(id ? '指令已更新' : '指令已创建')
      void refresh()
      return true
    },
    [refresh, showToast]
  )

  const remove = useCallback(
    async (id: number): Promise<boolean> => {
      const r = await deleteAgentPrompt(id)
      if (!r.ok) {
        showToast(r.message || '删除指令失败')
        return false
      }
      setItems((prev) => prev.filter((t) => t.id !== id))
      showToast('指令已删除')
      void refresh()
      return true
    },
    [refresh, showToast]
  )

  return { items, limits, open, setOpen, loading, saving, refresh, save, remove }
}

export type AgentPromptsState = ReturnType<typeof useAgentPrompts>

const EMPTY_DRAFT = { name: '', title: '', description: '', content: '' }

export function AgentPromptsPanel({ state }: { state: AgentPromptsState }) {
  const { open, setOpen, items, limits, loading, saving, save, remove } = state
  const [draft, setDraft] = useState(EMPTY_DRAFT)
  const [editingId, setEditingId] = useState<number | null>(null)
  const [formOpen, setFormOpen] = useState(false)
  const [viewId, setViewId] = useState<string | null>(null)
  useEffect(() => {
    if (!open) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, setOpen])
  if (!open) return null

  const userTemplates = items.filter((t) => t.source === 'user')
  const builtins = items.filter((t) => t.source !== 'user')
  const resetForm = () => {
    setDraft(EMPTY_DRAFT)
    setEditingId(null)
    setFormOpen(false)
  }
  const startCreate = () => {
    if (limits && userTemplates.length >= limits.max_count) return
    setDraft(EMPTY_DRAFT)
    setEditingId(null)
    setFormOpen(true)
  }
  const startEdit = (tpl: AgentPromptTemplate) => {
    setDraft({ name: tpl.name, title: tpl.title, description: tpl.description, content: tpl.content })
    setEditingId(tpl.id)
    setFormOpen(true)
  }
  const submit = async () => {
    const name = draft.name.trim().toLowerCase()
    const content = draft.content.trim()
    if (!name || !content) return
    const ok = await save(
      { name, title: draft.title.trim(), description: draft.description.trim(), content },
      editingId ?? undefined
    )
    if (ok) resetForm()
  }
  const askRemove = (tpl: AgentPromptTemplate) => {
    void confirmAction({
      title: '删除自定义指令',
      description: `删除自定义指令 /${tpl.name}？删除后无法恢复。`,
      confirmLabel: '删除',
    }).then((ok) => {
      if (ok) void remove(tpl.id)
    })
  }

  return (
    <>
      <div className='fixed inset-0 z-40 bg-black/20 md:bg-black/10' onClick={() => setOpen(false)} />
      <aside role='dialog' aria-modal='true' aria-label='斜杠指令' className='fixed inset-y-0 right-0 z-50 flex w-full max-w-[460px] flex-col border-l border-border bg-card shadow-2xl'>
        <div className='flex h-12 shrink-0 items-center gap-2 border-b border-border px-4'>
          <div className='flex items-center gap-2 text-sm font-semibold text-foreground'>
            <Command className='h-4 w-4' />
            斜杠指令
          </div>
          <span className='text-[11px] text-muted-foreground/70'>
            我的 {userTemplates.length}
            {limits ? ` / ${limits.max_count}` : ''}
          </span>
          <div className='ml-auto flex items-center gap-1'>
            <button
              type='button'
              onClick={() => void state.refresh()}
              className='rounded-lg px-2 py-1 text-xs text-muted-foreground hover:bg-muted hover:text-foreground'
            >
              {loading ? '刷新中…' : '刷新'}
            </button>
            <button
              type='button'
              aria-label='关闭'
              onClick={() => setOpen(false)}
              className='rounded-lg p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground'
            >
              <X className='h-4 w-4' />
            </button>
          </div>
        </div>

        <div className='min-h-0 flex-1 overflow-y-auto px-4 py-4'>
          <p className='mb-3 text-xs leading-relaxed text-muted-foreground'>
            在输入框以 <code className='rounded bg-muted px-1 py-0.5 text-[11px]'>/</code> 开头即可调出指令。模板里的{' '}
            <code className='rounded bg-muted px-1 py-0.5 text-[11px]'>{'{{args}}'}</code>{' '}
            会替换成指令名后面的文字，普通对话和 Agent 模式都能用。
          </p>

          {formOpen && (
            <div className='mb-4 rounded-2xl border border-border bg-muted/20 p-3'>
              <div className='mb-2 flex items-center justify-between text-xs font-medium text-foreground'>
                <span>{editingId ? '编辑指令' : '新建指令'}</span>
                <button type='button' onClick={resetForm} className='text-muted-foreground hover:text-foreground'>
                  取消
                </button>
              </div>
              <div className='flex items-center gap-1 rounded-xl border border-border bg-card px-3 focus-within:border-primary'>
                <span className='text-xs font-medium text-muted-foreground'>/</span>
                <input
                  value={draft.name}
                  onChange={(e) => setDraft((d) => ({ ...d, name: e.target.value.toLowerCase().replaceAll(/[^a-z0-9_-]/g, '') }))}
                  placeholder='指令名，例如 weekly'
                  maxLength={limits?.max_name || 30}
                  className='w-full bg-transparent py-2 text-xs text-foreground outline-none placeholder:text-muted-foreground/50'
                />
              </div>
              <div className='mt-1 px-1 text-[10px] text-muted-foreground/70'>2–30 位小写字母、数字、下划线或连字符，以字母或数字开头</div>
              <input
                value={draft.title}
                onChange={(e) => setDraft((d) => ({ ...d, title: e.target.value }))}
                placeholder='显示名称，例如：周报整理（可选）'
                maxLength={limits?.max_title || 40}
                className='mt-2 w-full rounded-xl border border-border bg-card px-3 py-2 text-xs text-foreground outline-none placeholder:text-muted-foreground/50 focus:border-primary'
              />
              <input
                value={draft.description}
                onChange={(e) => setDraft((d) => ({ ...d, description: e.target.value }))}
                placeholder='一句话说明这条指令做什么（展示在菜单里）'
                maxLength={limits?.max_desc || 200}
                className='mt-2 w-full rounded-xl border border-border bg-card px-3 py-2 text-xs text-foreground outline-none placeholder:text-muted-foreground/50 focus:border-primary'
              />
              <textarea
                value={draft.content}
                onChange={(e) => setDraft((d) => ({ ...d, content: e.target.value }))}
                placeholder={'模板内容，用 {{args}} 表示指令名后面的文字，例如：\n请把下面内容整理成周报，突出成果、数据和待办：\n{{args}}'}
                rows={8}
                maxLength={limits?.max_content || 8000}
                className='mt-2 w-full resize-y rounded-xl border border-border bg-card px-3 py-2 text-xs leading-relaxed text-foreground outline-none placeholder:text-muted-foreground/50 focus:border-primary'
              />
              <div className='mt-2 flex items-center justify-between gap-2'>
                <span className='text-[10px] text-muted-foreground/70'>
                  {draft.content.length} / {limits?.max_content || 8000}
                </span>
                <button
                  type='button'
                  disabled={saving || draft.name.trim().length < 2 || !draft.content.trim()}
                  onClick={() => void submit()}
                  className='inline-flex items-center gap-1.5 rounded-xl bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-40'
                >
                  {saving && <Loader2 className='h-3 w-3 animate-spin' />}
                  保存指令
                </button>
              </div>
            </div>
          )}

          <div className='mb-2 flex items-center justify-between'>
            <div className='text-xs font-medium text-foreground'>我的指令</div>
            <button
              type='button'
              onClick={startCreate}
              disabled={Boolean(limits && userTemplates.length >= limits.max_count)}
              title={limits && userTemplates.length >= limits.max_count ? `最多创建 ${limits.max_count} 条自定义指令` : ''}
              className='inline-flex min-h-8 items-center gap-1 rounded-lg border border-border px-2.5 py-1.5 text-[11px] text-foreground hover:bg-muted disabled:cursor-not-allowed disabled:opacity-40'
            >
              <Plus className='h-3 w-3' />
              新建指令
            </button>
          </div>
          {userTemplates.length === 0 ? (
            <div className='mb-4 rounded-2xl border border-dashed border-border px-3 py-5 text-center text-xs leading-relaxed text-muted-foreground'>
              还没有自定义指令。可以把常用的提问方式、写作规范或分析流程写成指令，之后输入 <code className='rounded bg-muted px-1'>/指令名 内容</code> 就能复用。
            </div>
          ) : (
            <div className='mb-4 space-y-2'>
              {userTemplates.map((tpl) => (
                <div key={tpl.id} className='rounded-2xl border border-border bg-card p-3'>
                  <div className='flex items-start gap-2'>
                    <div className='min-w-0 flex-1'>
                      <div className='flex flex-wrap items-center gap-1.5'>
                        <span className='rounded-md bg-muted px-1.5 py-0.5 font-mono text-[11px] font-semibold text-primary'>/{tpl.name}</span>
                        <span className='truncate text-xs font-medium text-foreground'>{tpl.title || tpl.name}</span>
                      </div>
                      <div className='mt-1 line-clamp-2 text-[11px] leading-relaxed text-muted-foreground'>
                        {tpl.description || tpl.content.slice(0, 100)}
                      </div>
                    </div>
                    <div className='flex shrink-0 items-center gap-1'>
                      <button
                        type='button'
                        onClick={() => setViewId(viewId === `user-${tpl.id}` ? null : `user-${tpl.id}`)}
                        className='rounded-lg px-1.5 py-1 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground'
                      >
                        {viewId === `user-${tpl.id}` ? '收起' : '查看'}
                      </button>
                      <button
                        type='button'
                        aria-label='编辑指令'
                        onClick={() => startEdit(tpl)}
                        className='rounded-lg p-1 text-muted-foreground hover:bg-muted hover:text-foreground'
                      >
                        <Pencil className='h-3.5 w-3.5' />
                      </button>
                      <button
                        type='button'
                        aria-label='删除指令'
                        onClick={() => askRemove(tpl)}
                        className='rounded-lg p-1 text-muted-foreground hover:bg-red-50 hover:text-red-600'
                      >
                        <Trash2 className='h-3.5 w-3.5' />
                      </button>
                    </div>
                  </div>
                  {viewId === `user-${tpl.id}` && (
                    <pre className='mt-2 max-h-56 overflow-auto whitespace-pre-wrap break-words rounded-xl bg-muted/40 p-2.5 text-[11px] leading-relaxed text-muted-foreground'>
                      {tpl.content}
                    </pre>
                  )}
                </div>
              ))}
            </div>
          )}

          <div className='mb-2 flex items-center gap-1.5 text-xs font-medium text-foreground'>
            <Sparkles className='h-3.5 w-3.5 text-muted-foreground' />
            内置指令（只读）
          </div>
          <div className='space-y-2'>
            {builtins.map((tpl) => (
              <div key={`builtin-${tpl.name}`} className='rounded-2xl border border-border bg-muted/10 p-3'>
                <div className='flex items-start gap-2'>
                  <div className='min-w-0 flex-1'>
                    <div className='flex flex-wrap items-center gap-1.5'>
                      <span className='rounded-md bg-muted px-1.5 py-0.5 font-mono text-[11px] font-semibold text-primary'>/{tpl.name}</span>
                      <span className='truncate text-xs font-medium text-foreground'>{tpl.title}</span>
                      <span className='rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>内置</span>
                    </div>
                    <div className='mt-1 line-clamp-2 text-[11px] leading-relaxed text-muted-foreground'>{tpl.description}</div>
                  </div>
                  <button
                    type='button'
                    onClick={() => setViewId(viewId === `builtin-${tpl.name}` ? null : `builtin-${tpl.name}`)}
                    className='shrink-0 rounded-lg px-1.5 py-1 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground'
                  >
                    {viewId === `builtin-${tpl.name}` ? '收起' : '查看'}
                  </button>
                </div>
                {viewId === `builtin-${tpl.name}` && (
                  <pre className='mt-2 max-h-56 overflow-auto whitespace-pre-wrap break-words rounded-xl bg-muted/40 p-2.5 text-[11px] leading-relaxed text-muted-foreground'>
                    {tpl.content}
                  </pre>
                )}
              </div>
            ))}
          </div>
        </div>
      </aside>
    </>
  )
}
