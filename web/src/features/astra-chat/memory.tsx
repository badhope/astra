import { Brain, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'

import { getFreshAuthHeaders } from '@/lib/api'
import { cn } from '@/lib/utils'

export interface UserMemory {
  id: number
  content: string
  created_at: number
}

async function memJson<T>(path: string, init?: RequestInit): Promise<{ ok: boolean; data?: T; message?: string }> {
  try {
    let h: Record<string, string> = {}
    try {
      h = await getFreshAuthHeaders()
    } catch {
      // ignore
    }
    const headers = init?.body ? { ...h, 'Content-Type': 'application/json' } : h
    const res = await fetch(path, { ...init, headers: { ...headers, ...init?.headers } })
    let j: Record<string, unknown> = {}
    try {
      j = (await res.json()) as Record<string, unknown>
    } catch {
      // ignore
    }
    if (!res.ok || j.success === false) {
      return { ok: false, message: String(j.message || `请求失败（${res.status}）`) }
    }
    return { ok: true, data: j.data as T }
  } catch {
    return { ok: false, message: '网络异常，请稍后再试' }
  }
}

export function useMemories(isLoggedIn: boolean, showToast: (m: string) => void) {
  const [memories, setMemories] = useState<UserMemory[]>([])
  const [open, setOpen] = useState(false)
  const [saving, setSaving] = useState(false)

  const refresh = useCallback(async () => {
    if (!isLoggedIn) {
      setMemories([])
      return
    }
    const r = await memJson<{ memories: UserMemory[] }>('/api/astra/memory')
    if (r.ok && r.data) setMemories(r.data.memories || [])
  }, [isLoggedIn])

  useEffect(() => {
    if (!isLoggedIn) {
      setMemories([])
      setOpen(false)
      return
    }
    void refresh()
  }, [isLoggedIn, refresh])

  const addMemory = useCallback(
    async (content: string): Promise<boolean> => {
      const text = content.trim()
      if (!text) return false
      setSaving(true)
      const r = await memJson<UserMemory>('/api/astra/memory', {
        method: 'POST',
        body: JSON.stringify({ content: text }),
      })
      setSaving(false)
      if (!r.ok || !r.data) {
        showToast(r.message || '保存记忆失败')
        return false
      }
      setMemories((prev) => [r.data!, ...prev.filter((m) => m.id !== r.data!.id)])
      return true
    },
    [showToast]
  )

  const deleteMemory = useCallback(
    async (id: number) => {
      const r = await memJson<unknown>(`/api/astra/memory/${id}`, { method: 'DELETE' })
      if (!r.ok) {
        showToast(r.message || '删除失败')
        return
      }
      setMemories((prev) => prev.filter((m) => m.id !== id))
    },
    [showToast]
  )

  return { memories, open, setOpen, saving, addMemory, deleteMemory, refresh }
}

export type MemoriesState = ReturnType<typeof useMemories>

export function MemoryPanel({ state }: { state: MemoriesState }) {
  const { open, setOpen, memories, addMemory, deleteMemory, saving } = state
  const [draft, setDraft] = useState('')
  if (!open) return null

  const submit = async () => {
    const text = draft.trim()
    if (!text) return
    const ok = await addMemory(text)
    if (ok) setDraft('')
  }

  return (
    <>
      <div className='fixed inset-0 z-40 bg-black/20 md:bg-black/10' onClick={() => setOpen(false)} />
      <aside className='fixed inset-y-0 right-0 z-50 flex w-full max-w-[420px] flex-col border-l border-border bg-card shadow-2xl'>
        <div className='flex h-12 shrink-0 items-center gap-2 border-b border-border px-4'>
          <div className='flex items-center gap-2 text-sm font-semibold text-foreground'>
            <Brain className='h-4 w-4' />
            长期记忆
          </div>
          <button
            type='button'
            onClick={() => setOpen(false)}
            className='ml-auto rounded-lg px-2 py-1 text-xs text-muted-foreground hover:bg-accent'
          >
            关闭
          </button>
        </div>
        <div className='flex-1 overflow-y-auto px-4 py-4'>
          <p className='mb-3 text-xs leading-relaxed text-muted-foreground'>
            这里保存的内容，你在所有对话里都会自动带上，模型回答时会参考；也可以直接在对话里说「记住：我喜欢简洁的回答」自动保存。
          </p>
          <div className='mb-4 rounded-xl border border-border p-2'>
            <textarea
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              rows={2}
              placeholder='比如：我是前端开发者，回答尽量给代码示例'
              className='w-full resize-none bg-transparent px-1 py-1 text-xs leading-relaxed outline-none placeholder:text-muted-foreground/70'
            />
            <div className='flex justify-end'>
              <button
                type='button'
                disabled={saving || !draft.trim()}
                onClick={() => void submit()}
                className='rounded-lg bg-primary px-3 py-1.5 text-xs text-primary-foreground hover:bg-primary/90 disabled:opacity-30'
              >
                {saving ? '保存中…' : '保存记忆'}
              </button>
            </div>
          </div>
          {memories.length === 0 ? (
            <div className='py-10 text-center text-xs text-muted-foreground/70'>还没有长期记忆</div>
          ) : (
            <div className='space-y-2'>
              {memories.map((m) => (
                <div
                  key={m.id}
                  className={cn('flex items-start gap-2 rounded-xl border border-border px-3 py-2')}
                >
                  <div className='min-w-0 flex-1 text-xs leading-relaxed text-foreground'>{m.content}</div>
                  <button
                    type='button'
                    onClick={() => void deleteMemory(m.id)}
                    title='删除这条记忆'
                    className='shrink-0 rounded p-1 text-muted-foreground/70 hover:bg-accent hover:text-red-500'
                  >
                    <Trash2 className='h-3.5 w-3.5' />
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>
      </aside>
    </>
  )
}
