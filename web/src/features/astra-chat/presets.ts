// LibreChat 式用户预设：保存一组输入提示、模型、档位与对话开关到本地，可随时恢复。
export type ChatPreset = {
  id: string
  name: string
  prompt: string
  model?: string
  tier?: string
  scenario?: string
  deepThink?: boolean
  webSearch?: boolean
  updatedAt: number
}

const STORAGE_KEY = 'astra-chat-presets-v1'

export function loadChatPresets(): ChatPreset[] {
  if (typeof localStorage === 'undefined') return []
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed.filter((p): p is ChatPreset => p && typeof p.id === 'string' && typeof p.name === 'string' && typeof p.prompt === 'string')
  } catch {
    return []
  }
}

export function saveChatPresets(presets: ChatPreset[]) {
  if (typeof localStorage === 'undefined') return
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(presets.slice(0, 50)))
  } catch {
    // 本地存储已满或被禁用时静默失败，不影响对话。
  }
}

export function upsertChatPreset(presets: ChatPreset[], preset: Omit<ChatPreset, 'id' | 'updatedAt'> & { id?: string }): ChatPreset[] {
  const now = Date.now()
  const id = preset.id || `p-${now}`
  const nextItem: ChatPreset = { ...preset, id, updatedAt: now }
  const idx = presets.findIndex((p) => p.id === id)
  const next = idx >= 0 ? presets.map((p, i) => (i === idx ? nextItem : p)) : [nextItem, ...presets]
  const trimmed = next.slice(0, 50)
  saveChatPresets(trimmed)
  return trimmed
}

export function removeChatPreset(presets: ChatPreset[], id: string): ChatPreset[] {
  const next = presets.filter((p) => p.id !== id)
  saveChatPresets(next)
  return next
}
