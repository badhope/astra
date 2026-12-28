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
    const res = await fetch(`/brand/cache-probe.json?t=${  Date.now()}`, {
      cache: 'no-store',
    })
    if (!res.ok) return null
    const data = (await res.json()) as CacheProbePayload
    return data?.models || null
  } catch {
    return null
  }
}

export type CacheHitPair = {
  /** Real customer traffic hit rate (last 30 days, cold-start excluded). */
  real: CacheHit | null
  /** Fixed-prefix probe hit rate (proves the upstream supports cache). */
  probe: CacheHit | null
  /** Preferred value for cost estimates: real when available, otherwise probe. */
  primary: CacheHit | null
}

function parseProbeEntry(p?: CacheProbeEntry | null): CacheHit | null {
  if (!p) return null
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
  return null
}

export function resolveCacheHits(
  model: string,
  probe?: Record<string, CacheProbeEntry> | null,
  fallback?: number | null
): CacheHitPair {
  let real: CacheHit | null = null
  if (fallback != null && Number.isFinite(Number(fallback))) {
    const raw = Math.max(0, Math.min(1, Number(fallback)))
    real = {
      pct: Math.round(raw * 100),
      source: 'logs',
      low: raw < CACHE_LOW_THRESHOLD,
    }
  }
  const probeHit = parseProbeEntry(probe?.[model])
  return { real, probe: probeHit, primary: real ?? probeHit }
}

export function resolveCacheHit(
  model: string,
  probe?: Record<string, CacheProbeEntry> | null,
  fallback?: number | null
): CacheHit | null {
  // Real customer billing logs always win for cost estimates; the fixed-prefix probe is only a fallback.
  return resolveCacheHits(model, probe, fallback).primary
}

export function cacheToneClass(pct: number | null): string {
  if (pct == null || pct < 40) return 'bg-slate-100 text-slate-500 ring-slate-200'
  if (pct < 70) return 'bg-amber-50 text-amber-700 ring-amber-600/10'
  return 'bg-emerald-50 text-emerald-700 ring-emerald-600/10'
}
