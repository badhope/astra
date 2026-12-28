export const CACHE_LOW_THRESHOLD = 0.85

export type CacheProbeEntry = {
  hit?: number | null
  pct?: number | null
  sec?: number
  prompt?: number
  cached?: number
  /** Historical or measured cache hit is known to be below the healthy threshold. */
  low?: boolean
  /** Short explanation shown next to the low-cache warning. */
  note?: string
}

export type CacheProbePayload = {
  updated?: string
  low_warning_threshold?: number
  models?: Record<string, CacheProbeEntry>
}

export type CacheHit = {
  /** Rounded percentage, or null when the line is flagged low without a fresh numeric sample. */
  pct: number | null
  source: 'probe' | 'logs'
  low: boolean
  note?: string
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
): CacheHit | null {
  // Real customer billing logs always win; the fixed-prefix probe is only a fallback.
  if (fallback != null && Number.isFinite(Number(fallback))) {
    const raw = Math.max(0, Math.min(1, Number(fallback)))
    const pct = Math.round(raw * 100)
    return {
      pct,
      source: 'logs',
      low: raw < CACHE_LOW_THRESHOLD,
    }
  }
  const p = probe?.[model]
  if (p) {
    let raw = Number.NaN
    if (p.hit != null) raw = Number(p.hit)
    else if (p.pct != null) raw = Number(p.pct) / 100
    if (Number.isFinite(raw)) {
      const clamped = Math.max(0, Math.min(1, raw))
      const pct = Math.round(clamped * 100)
      return {
        pct,
        source: 'probe',
        low: p.low === true || clamped < CACHE_LOW_THRESHOLD,
        note: p.note,
      }
    }
    if (p.low === true) {
      return { pct: null, source: 'probe', low: true, note: p.note }
    }
  }
  return null
}

export function cacheToneClass(pct: number | null): string {
  if (pct == null || pct < 40) return 'bg-slate-100 text-slate-500 ring-slate-200'
  if (pct < 70) return 'bg-amber-50 text-amber-700 ring-amber-600/10'
  return 'bg-emerald-50 text-emerald-700 ring-emerald-600/10'
}
