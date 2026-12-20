import { BookOpen, Loader2, Pencil, Plus, Trash2, X } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'

import { cn } from '@/lib/utils'

import {
  deleteAgentSkill,
  listAgentSkills,
  saveAgentSkill,
  type AgentSkillLimits,
  type AgentUserSkill,
} from './agent'

export function useAgentSkills(isLoggedIn: boolean, showToast: (m: string) => void) {
  const [skills, setSkills] = useState<AgentUserSkill[]>([])
  const [limits, setLimits] = useState<AgentSkillLimits | null>(null)
  const [open, setOpen] = useState(false)
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)

  const refresh = useCallback(async () => {
    if (!isLoggedIn) {
      setSkills([])
      return
    }
    setLoading(true)
    const r = await listAgentSkills()
    setLoading(false)
    if (r.ok) {
      setSkills(r.items || [])
      if (r.limits) setLimits(r.limits)
    } else if (r.message) {
      showToast(r.message)
    }
  }, [isLoggedIn, showToast])

  useEffect(() => {
    if (!isLoggedIn) {
      setSkills([])
      setOpen(false)
      return
    }
    void refresh()
  }, [isLoggedIn, refresh])

  const save = useCallback(
    async (payload: { name: string; description: string; content: string; files?: Array<{ path: string; content: string }> }): Promise<boolean> => {
      setSaving(true)
      const r = await saveAgentSkill(payload)
      setSaving(false)
      if (!r.ok || !r.skill) {
        showToast(r.message || '保存技能失败')
        return false
      }
      setSkills((prev) => {
        const rest = prev.filter((s) => !(s.source === 'user' && s.name.toLowerCase() === r.skill!.name.toLowerCase()))
        return [r.skill!, ...rest]
      })
      showToast('技能已保存')
      void refresh()
      return true
    },
    [refresh, showToast]
  )

  const remove = useCallback(
    async (id: number) => {
      const r = await deleteAgentSkill(id)
      if (!r.ok) {
        showToast(r.message || '删除技能失败')
        return
      }
      setSkills((prev) => prev.filter((s) => s.id !== id))
      showToast('技能已删除')
      void refresh()
    },
    [refresh, showToast]
  )

  return { skills, limits, open, setOpen, loading, saving, refresh, save, remove }
}

export type AgentSkillsState = ReturnType<typeof useAgentSkills>

interface SkillFileDraft {
  path: string
  content: string
}
const EMPTY_DRAFT: { name: string; description: string; content: string; files: SkillFileDraft[] } = {
  name: '',
  description: '',
  content: '',
  files: [],
}

export function AgentSkillsPanel({ state }: { state: AgentSkillsState }) {
  const { open, setOpen, skills, limits, loading, saving, save, remove } = state
  const [draft, setDraft] = useState(EMPTY_DRAFT)
  const [editingId, setEditingId] = useState<number | null>(null)
  const [formOpen, setFormOpen] = useState(false)
  const [viewId, setViewId] = useState<number | null>(null)
  if (!open) return null

  const userSkills = skills.filter((s) => s.source === 'user')
  const serverSkills = skills.filter((s) => s.source !== 'user')
  const resetForm = () => {
    setDraft(EMPTY_DRAFT)
    setEditingId(null)
    setFormOpen(false)
  }
  const startCreate = () => {
    if (limits && userSkills.length >= limits.max_count) return
    setDraft(EMPTY_DRAFT)
    setEditingId(null)
    setFormOpen(true)
  }
  const startEdit = (sk: AgentUserSkill) => {
    setDraft({
      name: sk.name,
      description: sk.description,
      content: sk.content,
      files: (sk.files || []).map((f) => ({ path: f.path, content: f.content || '' })),
    })
    setEditingId(sk.id)
    setFormOpen(true)
  }
  const submit = async () => {
    const name = draft.name.trim()
    const content = draft.content.trim()
    if (!name || !content) return
    const files = draft.files.map((f) => ({ path: f.path.trim(), content: f.content.trim() })).filter((f) => f.path || f.content)
    if (files.some((f) => !f.path || !f.content)) return
    const ok = await save({ name, description: draft.description.trim(), content, files })
    if (ok) resetForm()
  }
  const addFile = () => {
    const maxFiles = limits?.max_files || 12
    if (draft.files.length >= maxFiles) return
    setDraft((d) => ({ ...d, files: [...d.files, { path: '', content: '' }] }))
  }
  const updateFile = (idx: number, patch: Partial<SkillFileDraft>) => {
    setDraft((d) => ({ ...d, files: d.files.map((f, i) => (i === idx ? { ...f, ...patch } : f)) }))
  }
  const removeFile = (idx: number) => {
    setDraft((d) => ({ ...d, files: d.files.filter((_, i) => i !== idx) }))
  }
  const filesTotal = draft.files.reduce((n, f) => n + f.content.length, 0)

  return (
    <>
      <div className='fixed inset-0 z-40 bg-black/20 md:bg-black/10' onClick={() => setOpen(false)} />
      <aside className='fixed inset-y-0 right-0 z-50 flex w-full max-w-[440px] flex-col border-l border-border bg-card shadow-2xl'>
        <div className='flex h-12 shrink-0 items-center gap-2 border-b border-border px-4'>
          <div className='flex items-center gap-2 text-sm font-semibold text-foreground'>
            <BookOpen className='h-4 w-4' />
            Agent 技能
          </div>
          <span className='text-[11px] text-muted-foreground/70'>
            我的 {userSkills.length}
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
            技能是给 Agent 的任务操作手册，支持附带参考文件（清单、模板、代码片段）。Agent 调用 <code className='rounded bg-muted px-1 py-0.5 text-[11px]'>load_skill</code> 读取正文与文件清单，再通过 <code className='rounded bg-muted px-1 py-0.5 text-[11px]'>read_skill_file</code> 按需读取单个文件。同名技能会覆盖更新。
          </p>

          {formOpen && (
            <div className='mb-4 rounded-2xl border border-border bg-muted/20 p-3'>
              <div className='mb-2 flex items-center justify-between text-xs font-medium text-foreground'>
                <span>{editingId ? '编辑技能' : '新建技能'}</span>
                <button type='button' onClick={resetForm} className='text-muted-foreground hover:text-foreground'>
                  取消
                </button>
              </div>
              <input
                value={draft.name}
                onChange={(e) => setDraft((d) => ({ ...d, name: e.target.value }))}
                placeholder='技能名称，例如：周报生成'
                maxLength={limits?.max_name || 60}
                disabled={editingId !== null}
                className='w-full rounded-xl border border-border bg-card px-3 py-2 text-xs text-foreground outline-none placeholder:text-muted-foreground/50 focus:border-primary disabled:opacity-60'
              />
              <input
                value={draft.description}
                onChange={(e) => setDraft((d) => ({ ...d, description: e.target.value }))}
                placeholder='一句话说明什么时候用这个技能（可选）'
                maxLength={limits?.max_description || 200}
                className='mt-2 w-full rounded-xl border border-border bg-card px-3 py-2 text-xs text-foreground outline-none placeholder:text-muted-foreground/50 focus:border-primary'
              />
              <textarea
                value={draft.content}
                onChange={(e) => setDraft((d) => ({ ...d, content: e.target.value }))}
                placeholder='写清步骤、检查项、输出格式和注意事项，Agent 会按这里执行…'
                rows={8}
                maxLength={limits?.max_content || 12000}
                className='mt-2 w-full resize-y rounded-xl border border-border bg-card px-3 py-2 text-xs leading-relaxed text-foreground outline-none placeholder:text-muted-foreground/50 focus:border-primary'
              />
              <div className='mt-3 rounded-xl border border-border bg-card/60 p-2.5'>
                <div className='mb-1.5 flex items-center justify-between'>
                  <span className='text-[11px] font-medium text-foreground'>
                    参考文件（可选 {draft.files.length}/{limits?.max_files || 12}）
                  </span>
                  <button
                    type='button'
                    onClick={addFile}
                    disabled={draft.files.length >= (limits?.max_files || 12)}
                    className='inline-flex items-center gap-1 rounded-lg border border-border px-2 py-0.5 text-[10.5px] text-foreground hover:bg-muted disabled:opacity-40'
                  >
                    <Plus className='h-3 w-3' />
                    添加文件
                  </button>
                </div>
                {draft.files.length === 0 ? (
                  <div className='text-[10.5px] leading-relaxed text-muted-foreground/80'>
                    例如 references/checklist.md、templates/reply.md、scripts/check.py。路径用技能包内相对路径，仅支持文本类扩展名。
                  </div>
                ) : (
                  <div className='space-y-2'>
                    {draft.files.map((f, idx) => (
                      <div key={idx} className='rounded-lg border border-border bg-card p-2'>
                        <div className='flex items-center gap-1.5'>
                          <input
                            value={f.path}
                            onChange={(e) => updateFile(idx, { path: e.target.value })}
                            placeholder='references/checklist.md'
                            className='min-w-0 flex-1 rounded-lg border border-border bg-card px-2 py-1 font-mono text-[10.5px] text-foreground outline-none placeholder:text-muted-foreground/50 focus:border-primary'
                          />
                          <button
                            type='button'
                            aria-label='移除参考文件'
                            onClick={() => removeFile(idx)}
                            className='rounded-lg p-1 text-muted-foreground hover:bg-red-50 hover:text-red-600'
                          >
                            <Trash2 className='h-3 w-3' />
                          </button>
                        </div>
                        <textarea
                          value={f.content}
                          onChange={(e) => updateFile(idx, { content: e.target.value })}
                          rows={4}
                          maxLength={limits?.max_file_content || 8000}
                          placeholder='参考文件内容，Agent 需要时才会读取'
                          className='mt-1.5 w-full resize-y rounded-lg border border-border bg-card px-2 py-1.5 text-[11px] leading-relaxed text-foreground outline-none placeholder:text-muted-foreground/50 focus:border-primary'
                        />
                        <div className='mt-1 text-right text-[10px] text-muted-foreground/70'>
                          {f.content.length} / {limits?.max_file_content || 8000}
                        </div>
                      </div>
                    ))}
                    <div className='text-right text-[10px] text-muted-foreground/70'>
                      合计 {filesTotal} / {limits?.max_files_total || 30000}
                    </div>
                  </div>
                )}
              </div>
              <div className='mt-2 flex items-center justify-between gap-2'>
                <span className='text-[10px] text-muted-foreground/70'>
                  {draft.content.length} / {limits?.max_content || 12000}
                </span>
                <button
                  type='button'
                  disabled={saving || !draft.name.trim() || !draft.content.trim()}
                  onClick={() => void submit()}
                  className='inline-flex items-center gap-1.5 rounded-xl bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-40'
                >
                  {saving && <Loader2 className='h-3 w-3 animate-spin' />}
                  保存技能
                </button>
              </div>
            </div>
          )}

          <div className='mb-2 flex items-center justify-between'>
            <div className='text-xs font-medium text-foreground'>我的技能</div>
            <button
              type='button'
              onClick={startCreate}
              disabled={Boolean(limits && userSkills.length >= limits.max_count)}
              className='inline-flex items-center gap-1 rounded-lg border border-border px-2 py-1 text-[11px] text-foreground hover:bg-muted disabled:cursor-not-allowed disabled:opacity-40'
            >
              <Plus className='h-3 w-3' />
              新建技能
            </button>
          </div>
          {userSkills.length === 0 ? (
            <div className='mb-4 rounded-2xl border border-dashed border-border px-3 py-5 text-center text-xs leading-relaxed text-muted-foreground'>
              还没有自定义技能。可以把常用的写作规范、数据处理步骤或检查清单写成一个技能，之后每次 Agent 任务都能复用。
            </div>
          ) : (
            <div className='mb-4 space-y-2'>
              {userSkills.map((sk) => (
                <div key={sk.id} className='rounded-2xl border border-border bg-card p-3'>
                  <div className='flex items-start gap-2'>
                    <div className='min-w-0 flex-1'>
                      <div className='flex flex-wrap items-center gap-1.5'>
                        <span className='truncate text-xs font-medium text-foreground'>{sk.name}</span>
                        {sk.files && sk.files.length > 0 && (
                          <span className='rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>
                            {sk.files.length} 个参考文件
                          </span>
                        )}
                      </div>
                      <div className='mt-0.5 line-clamp-2 text-[11px] leading-relaxed text-muted-foreground'>
                        {sk.description || sk.content.slice(0, 100)}
                      </div>
                    </div>
                    <div className='flex shrink-0 items-center gap-1'>
                      <button
                        type='button'
                        onClick={() => setViewId(viewId === sk.id ? null : sk.id)}
                        className='rounded-lg px-1.5 py-1 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground'
                      >
                        {viewId === sk.id ? '收起' : '查看'}
                      </button>
                      <button
                        type='button'
                        aria-label='编辑技能'
                        onClick={() => startEdit(sk)}
                        className='rounded-lg p-1 text-muted-foreground hover:bg-muted hover:text-foreground'
                      >
                        <Pencil className='h-3.5 w-3.5' />
                      </button>
                      <button
                        type='button'
                        aria-label='删除技能'
                        onClick={() => void remove(sk.id)}
                        className='rounded-lg p-1 text-muted-foreground hover:bg-red-50 hover:text-red-600'
                      >
                        <Trash2 className='h-3.5 w-3.5' />
                      </button>
                    </div>
                  </div>
                  {viewId === sk.id && (
                    <div className='mt-2 space-y-1.5'>
                      <pre className='max-h-56 overflow-auto whitespace-pre-wrap break-words rounded-xl bg-muted/40 p-2.5 text-[11px] leading-relaxed text-muted-foreground'>
                        {sk.content}
                      </pre>
                      {(sk.files || []).map((f) => (
                        <details key={f.path} className='rounded-xl bg-muted/30 px-2.5 py-1.5 text-[11px] text-muted-foreground'>
                          <summary className='cursor-pointer select-none font-mono'>{f.path}</summary>
                          <pre className='mt-1.5 max-h-48 overflow-auto whitespace-pre-wrap break-words font-sans leading-relaxed'>
                            {f.content}
                          </pre>
                        </details>
                      ))}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}

          <div className='mb-2 text-xs font-medium text-foreground'>服务器内置技能（只读）</div>
          {serverSkills.length === 0 ? (
            <div className='rounded-2xl border border-dashed border-border px-3 py-4 text-center text-xs text-muted-foreground'>
              暂无服务器内置技能。
            </div>
          ) : (
            <div className='space-y-2'>
              {serverSkills.map((sk) => (
                <div key={`server-${sk.name}`} className='rounded-2xl border border-border bg-muted/10 p-3'>
                  <div className='flex items-start gap-2'>
                    <div className='min-w-0 flex-1'>
                      <div className='flex items-center gap-1.5'>
                        <span className='truncate text-xs font-medium text-foreground'>{sk.name}</span>
                        <span className={cn('rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground')}>内置</span>
                      </div>
                      <div className='mt-0.5 line-clamp-2 text-[11px] leading-relaxed text-muted-foreground'>{sk.description}</div>
                    </div>
                    <button
                      type='button'
                      onClick={() => setViewId(viewId === -(serverSkills.indexOf(sk) + 1) ? null : -(serverSkills.indexOf(sk) + 1))}
                      className='shrink-0 rounded-lg px-1.5 py-1 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground'
                    >
                      {viewId === -(serverSkills.indexOf(sk) + 1) ? '收起' : '查看'}
                    </button>
                  </div>
                  {viewId === -(serverSkills.indexOf(sk) + 1) && (
                    <pre className='mt-2 max-h-56 overflow-auto whitespace-pre-wrap break-words rounded-xl bg-muted/40 p-2.5 text-[11px] leading-relaxed text-muted-foreground'>
                      {sk.content}
                    </pre>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      </aside>
    </>
  )
}
