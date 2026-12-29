import { getFreshAuthHeaders } from '@/lib/api'

import type { Conversation } from './types'

async function readJson(res: Response): Promise<{ success?: boolean; message?: string; data?: unknown }> {
  try {
    return (await res.json()) as { success?: boolean; message?: string; data?: unknown }
  } catch {
    return {}
  }
}

function normalizeConversation(raw: unknown): Conversation | null {
  if (!raw || typeof raw !== 'object') return null
  const c = raw as Partial<Conversation> & Record<string, unknown>
  if (typeof c.id !== 'string' || !c.id || !Array.isArray(c.turns)) return null
  const now = Date.now()
  return {
    ...(c as Conversation),
    id: c.id,
    title: typeof c.title === 'string' ? c.title : '新对话',
    createdAt: typeof c.createdAt === 'number' ? c.createdAt : now,
    updatedAt: typeof c.updatedAt === 'number' ? c.updatedAt : now,
    mode: c.mode === 'compare' ? 'compare' : 'single',
    tier: c.tier === 'balanced' || c.tier === 'strong' ? c.tier : 'saving',
    compareModels: Array.isArray(c.compareModels) ? c.compareModels.filter((x) => typeof x === 'string') : [],
    deepThink: c.deepThink !== false,
    webSearch: Boolean(c.webSearch),
    systemPrompt: typeof c.systemPrompt === 'string' ? c.systemPrompt : '',
    temperature: typeof c.temperature === 'number' ? c.temperature : 0.7,
    turns: c.turns,
  }
}

export async function fetchRemoteConversations(): Promise<Conversation[] | null> {
  try {
    const headers = await getFreshAuthHeaders()
    const res = await fetch('/api/astra/conversations', { headers })
    if (!res.ok) return null
    const j = await readJson(res)
    const data = j.data as { conversations?: unknown[] } | undefined
    if (!j.success || !data || !Array.isArray(data.conversations)) return null
    return data.conversations
      .map(normalizeConversation)
      .filter((c): c is Conversation => Boolean(c))
  } catch {
    return null
  }
}

export async function saveRemoteConversation(conv: Conversation): Promise<boolean> {
  try {
    const headers = await getFreshAuthHeaders()
    const res = await fetch(`/api/astra/conversations/${  encodeURIComponent(conv.id)}`, {
      method: 'PUT',
      headers: { ...headers, 'Content-Type': 'application/json' },
      body: JSON.stringify(conv),
    })
    if (!res.ok) return false
    const j = await readJson(res)
    return Boolean(j.success)
  } catch {
    return false
  }
}

export async function deleteRemoteConversation(id: string): Promise<boolean> {
  try {
    const headers = await getFreshAuthHeaders()
    const res = await fetch(`/api/astra/conversations/${  encodeURIComponent(id)}`, {
      method: 'DELETE',
      headers,
    })
    if (!res.ok) return false
    const j = await readJson(res)
    return Boolean(j.success)
  } catch {
    return false
  }
}

export async function importRemoteConversations(list: Conversation[]): Promise<boolean> {
  if (!list.length) return true
  try {
    let batch: Conversation[] = []
    let bytes = 0
    const flush = async (): Promise<boolean> => {
      if (!batch.length) return true
      const headers = await getFreshAuthHeaders()
      const res = await fetch('/api/astra/conversations-import', {
        method: 'POST',
        headers: { ...headers, 'Content-Type': 'application/json' },
        body: JSON.stringify({ conversations: batch }),
      })
      if (!res.ok) return false
      const j = await readJson(res)
      batch = []
      bytes = 0
      return Boolean(j.success)
    }
    for (const conv of list) {
      const size = JSON.stringify(conv).length
      if (batch.length && (batch.length >= 50 || bytes + size > 20 * 1024 * 1024)) {
        if (!(await flush())) return false
      }
      batch.push(conv)
      bytes += size
    }
    return await flush()
  } catch {
    return false
  }
}