import { getFreshAuthHeaders } from '@/lib/api'

export async function authHeaders(json = false): Promise<Record<string, string>> {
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
