export type CacheProbeEntry = {
  hit?: number
  pct?: number
  sec?: number
  prompt?: number
  cached?: number
}

export type CacheProbePayload = {
  updated?: string
  models?: Record<string, CacheProbeEntry>
}

export async function fetchCacheProbe(): Promise<Record<string, CacheProbeEntry> | null> {
  try {
    const res = await fetch('/brand/cache-probe.json?t=' + Date.now(), {
      cache: 'no-store',
    })
    if (!res.ok) return null
    const data = (await res.json()) as CacheProbePayload
    return data?.models || null
  } catch {
    return null
  }
}

export function resolveCacheHit(
  model: string,
  probe?: Record<string, CacheProbeEntry> | null,
  fallback?: number | null
): { pct: number; source: 'probe' | 'logs' } | null {
  // Real customer billing logs always win; the fixed-prefix probe is only a fallback.
  if (fallback != null && Number.isFinite(Number(fallback))) {
    return {
      pct: Math.max(0, Math.min(100, Math.round(Number(fallback) * 100))),
      source: 'logs',
    }
  }
  const p = probe?.[model]
  if (p) {
    const hit = p.hit != null ? Number(p.hit) : p.pct != null ? Number(p.pct) / 100 : NaN
    if (Number.isFinite(hit)) {
      return { pct: Math.max(0, Math.min(100, Math.round(hit * 100))), source: 'probe' }
    }
  }
  return null
}

export function cacheToneClass(pct: number): string {
  if (pct >= 70) return 'bg-emerald-50 text-emerald-700 ring-emerald-600/10'
  if (pct >= 40) return 'bg-amber-50 text-amber-700 ring-amber-600/10'
  return 'bg-slate-100 text-slate-500 ring-slate-200'
}
