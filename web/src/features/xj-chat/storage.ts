import type { Conversation, TierKey } from './types'

const KEY = 'xj_chat_v1'

function convKey(scope: string) {
  return `${KEY}:convs:${scope}`
}


/** 刷新或切设备时，上一轮没写完的 streaming 状态不能一直挂着。 */
export function normalizeConversations(list: Conversation[]): Conversation[] {
  return list.map((c) => {
    const withDefaults: Conversation = {
      ...c,
      agentMode: Boolean(c.agentMode),
      agentPermissionMode:
        typeof c.agentPermissionMode === 'string' && c.agentPermissionMode
          ? c.agentPermissionMode
          : 'guarded',
      agentGoalMode: Boolean(c.agentGoalMode),
      agentGoal: typeof c.agentGoal === 'string' ? c.agentGoal : '',
      agentAcceptance: typeof c.agentAcceptance === 'string' ? c.agentAcceptance : '',
      agentAllowlist: typeof c.agentAllowlist === 'string' ? c.agentAllowlist : '',
    }
    if (!withDefaults.turns?.some((t) => t.replies?.some((r) => r.status === 'streaming'))) return withDefaults
    return {
      ...withDefaults,
      turns: c.turns.map((t) => ({
        ...t,
        replies: t.replies.map((r) =>
          r.status === 'streaming'
            ? r.content
              ? { ...r, status: 'done' as const, durationMs: r.durationMs ?? Date.now() - r.startedAt }
              : { ...r, status: 'error' as const, error: '生成中断，点击重试', errorCode: 'stream_interrupted' }
            : r
        ),
      })),
    }
  })
}

export function loadConversations(scope: string): Conversation[] {
  try {
    const raw = localStorage.getItem(convKey(scope))
    if (!raw) return []
    const arr = JSON.parse(raw)
    if (!Array.isArray(arr)) return []
    const cutoff = Date.now() - 30 * 24 * 3600 * 1000
    return normalizeConversations(
      arr.filter(
        (c) =>
          c &&
          typeof c.id === 'string' &&
          Array.isArray(c.turns) &&
          (!c.updatedAt || c.updatedAt >= cutoff)
      )
    )
  } catch {
    return []
  }
}

export function saveConversations(scope: string, convs: Conversation[]) {
  try {
    localStorage.setItem(convKey(scope), JSON.stringify(convs))
  } catch {
    // 本地存储满了（常见于带图片的对话）：只保留最近 30 条再试
    try {
      localStorage.setItem(convKey(scope), JSON.stringify(convs.slice(0, 30)))
    } catch {
      // ignore
    }
  }
}

export function loadActive(scope: string): string | null {
  try {
    return localStorage.getItem(`${KEY}:active:${scope}`)
  } catch {
    return null
  }
}

export function saveActive(scope: string, id: string | null) {
  try {
    if (id) localStorage.setItem(`${KEY}:active:${scope}`, id)
  } catch {
    // ignore
  }
}

export function loadDefaultTier(): TierKey {
  try {
    const t = localStorage.getItem(`${KEY}:tier`)
    if (t === 'saving' || t === 'balanced' || t === 'strong') return t
  } catch {
    // ignore
  }
  return 'saving'
}

export function saveDefaultTier(t: TierKey) {
  try {
    localStorage.setItem(`${KEY}:tier`, t)
  } catch {
    // ignore
  }
}

export function loadGuestImportSeen(scope: string): Set<string> {
  try {
    const raw = localStorage.getItem(`${KEY}:guest_import_seen:${scope}`)
    if (!raw) return new Set()
    const arr = JSON.parse(raw)
    return new Set(Array.isArray(arr) ? arr.filter((x) => typeof x === 'string') : [])
  } catch {
    return new Set()
  }
}

export function saveGuestImportSeen(scope: string, ids: Iterable<string>) {
  try {
    localStorage.setItem(`${KEY}:guest_import_seen:${scope}`, JSON.stringify(Array.from(new Set(ids))))
  } catch {
    // ignore
  }
}
