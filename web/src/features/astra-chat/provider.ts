import { getFreshAuthHeaders } from '@/lib/api'

import type { TierData, TierModel } from './tiers'

export interface ProviderConfig {
  base_url: string
  model: string
  models: string[]
  has_key: boolean
  key_hint: string
  ok?: boolean
}

export const EMPTY_PROVIDER: ProviderConfig = {
  base_url: '',
  model: '',
  models: [],
  has_key: false,
  key_hint: '',
}

async function providerJson<T>(path: string, init?: RequestInit): Promise<{ ok: boolean; data?: T; message?: string; status?: number }> {
  let headers: Record<string, string> = { 'Content-Type': 'application/json' }
  try {
    const ah = await Promise.race([
      getFreshAuthHeaders(),
      new Promise<Record<string, string>>((_, reject) => window.setTimeout(() => reject(new Error('auth timeout')), 7000)),
    ])
    headers = { ...ah, ...headers }
  } catch {
    // fallthrough: backend returns a clear 401
  }
  try {
    const res = await fetch(path, { ...init, headers: { ...headers, ...init?.headers } })
    let json: { success?: boolean; data?: T; message?: string } | null = null
    try {
      json = await res.json()
    } catch {
      json = null
    }
    if (!res.ok || !json || json.success === false) {
      return { ok: false, data: json?.data, message: json?.message || `请求失败（${res.status}）`, status: res.status }
    }
    return { ok: true, data: json.data, status: res.status }
  } catch (e) {
    return { ok: false, message: (e as Error)?.message || '网络请求失败' }
  }
}

export function getProviderConfig() {
  return providerJson<ProviderConfig>('/api/astra/agent/provider')
}

export function saveProviderConfig(base_url: string, api_key: string, model?: string) {
  return providerJson<ProviderConfig>('/api/astra/agent/provider', {
    method: 'PUT',
    body: JSON.stringify({ base_url, api_key, model: model || '' }),
  })
}

export function selectProviderModel(model: string) {
  return providerJson<ProviderConfig>('/api/astra/agent/provider/model', {
    method: 'POST',
    body: JSON.stringify({ model }),
  })
}

export function clearProviderConfig() {
  return providerJson<ProviderConfig>('/api/astra/agent/provider', { method: 'DELETE' })
}

export function providerReady(p: ProviderConfig | null | undefined): boolean {
  return Boolean(p && p.has_key && p.model && p.models && p.models.length > 0)
}

/**
 * Agent 使用用户自己的中转，不再读取站内定价/分组/余额。
 * 这里把已识别的模型列表映射成聊天 UI 需要的最小模型结构，价格字段全部置空，避免任何站内计费展示。
 */
export function providerToTierData(p: ProviderConfig | null | undefined): TierData | null {
  if (!p || !p.models || p.models.length === 0) return null
  const names = p.models.includes(p.model) ? p.models : [p.model, ...p.models].filter(Boolean)
  const all: TierModel[] = names.map((name) => ({
    model: name,
    group: 'provider',
    groupRatio: 1,
    tier: 'balanced',
    pct: null,
    officialInputCNY: null,
    inputCNY: 0,
    outputCNY: 0,
    free: false,
    description: '',
    ok: true,
    tps: null,
    cachePct: null,
  }))
  const byName: Record<string, TierModel> = {}
  for (const m of all) byName[m.model] = m
  return {
    all,
    byName,
    freePool: [],
    buckets: { saving: all, balanced: all, strong: all },
    loadedAt: Date.now(),
  }
}
