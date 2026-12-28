import { getOfficialDiscount } from '@/features/pricing/lib/official-discount'
import type { PricingModel } from '@/features/pricing/types'

import type { TierKey } from './types'

export const USD_RATE = 7.3

export interface TierModel {
  model: string
  group: string
  groupRatio: number
  tier: TierKey
  /** 相对官方价占比（输入/输出取高者），没有官方价数据时为 null。只做展示，不参与分档 */
  pct: number | null
  officialInputCNY: number | null
  /** 本站售价（元 / 1M tokens，按最低价付费分组） */
  inputCNY: number
  outputCNY: number
  free: boolean
  description?: string
  tps?: number | null
  cachePct?: number | null
  cacheSource?: 'probe' | 'logs' | null
  ok?: boolean
  ms?: number | null
}

export interface TierData {
  all: TierModel[]
  byName: Record<string, TierModel>
  freePool: TierModel[]
  buckets: Record<TierKey, TierModel[]>
  loadedAt: number
}

/**
 * 三档按「模型档次」分：轻量 / 中档 / 旗舰（价格只做展示，不参与分档）。
 * 内部 TierKey 沿用 saving / balanced / strong，避免已存的本地会话失效。
 */
export const TIER_META: Record<TierKey, { label: string; hint: string }> = {
  saving: { label: '轻量', hint: '轻量：小模型/快速档，便宜且大多有免费线路' },
  balanced: { label: '中档', hint: '中档：主力标准模型，能力与价格均衡' },
  strong: { label: '旗舰', hint: '旗舰：各家最强模型（有免费线路的会先用免费）' },
}

export const TIER_ORDER: TierKey[] = ['saving', 'balanced', 'strong']

type PricingResponse = {
  data?: PricingModel[]
  group_ratio?: Record<string, number>
}

type RankRow = { model?: string; tps?: number }

/** 按模型家族/定位判断档次：轻量(saving) / 中档(balanced) / 旗舰(strong) */
export function classifyModelQuality(modelName: string): TierKey {
  const n = modelName.toLowerCase()
  const has = (...keys: string[]) => keys.some((k) => n.includes(k))

  // Anthropic Claude
  if (n.includes('claude')) {
    if (has('fable', 'opus-5')) return 'strong'
    if (has('haiku')) return 'saving'
    return 'balanced' // sonnet / opus-4.x
  }
  // OpenAI GPT
  if (n.includes('gpt')) {
    if (has('astra')) return 'strong'
    if (has('luna', 'mini', 'nano', 'terra', 'reserve')) return 'saving'
    if (has('sol')) return 'balanced'
    return 'balanced' // gpt-5.5 / gpt-chat-latest / gpt-CH
  }
  // Google Gemini
  if (n.includes('gemini')) {
    if (n.includes('gemini-4-')) return has('hydrogen') ? 'balanced' : 'strong' // argon / carbon / neon 旗舰，hydrogen 中档
    if (has('flash', 'lite', 'auto')) return 'saving'
    return 'balanced' // gemini-3.x-pro 等
  }
  // xAI Grok
  if (n.includes('grok')) {
    if (has('composer')) return 'saving'
    if (has('4.7')) return 'strong'
    return 'balanced'
  }
  // DeepSeek
  if (n.includes('deepseek')) {
    if (has('pro')) return 'strong'
    if (has('flash')) return 'saving'
    return 'balanced' // deepseek-chat
  }
  // 智谱 GLM
  if (n.includes('glm')) {
    if (has('5.4')) return 'strong'
    if (has('flash')) return 'saving'
    return 'balanced' // glm-5.3
  }
  // 阿里 Qwen / QwQ
  if (n.includes('qwen') || n.includes('qwq')) {
    if (has('qwq-32b')) return 'saving'
    if (has('character', 'flash')) return 'saving'
    if (/qwen(?:3\.8|4)-max/.test(n)) return 'strong'
    if (has('max', 'plus')) return 'balanced'
    if (has('27b', '7b', '4b', '1.5b')) return 'saving'
    return 'balanced'
  }
  // 月之暗面 Kimi
  if (n.includes('kimi')) {
    if (has('k3.1')) return 'strong'
    return 'balanced'
  }
  // MiniMax
  if (n.includes('minimax')) {
    if (has('flash')) return 'saving'
    if (has('m4')) return 'strong'
    return 'balanced'
  }
  // 腾讯混元
  if (n.includes('hy4')) {
    if (has('flash')) return 'saving'
    return 'balanced'
  }
  // 小米 MiMo
  if (n.includes('mimo')) return 'balanced'
  // 白鹿 Bailu（免费池）
  if (n.includes('bailu')) {
    if (has('apex')) return 'strong'
    if (has('lite', 'vl-2b')) return 'saving'
    return 'balanced'
  }
  if (n.includes('agnes')) return 'saving'
  if (n.includes('nemotron')) {
    if (has('ultra')) return 'strong'
    if (has('nano', 'e4b', 'lightning', '30b')) return 'saving'
    return 'balanced'
  }
  if (n.includes('laguna')) return 'saving'
  if (n.includes('sensenova')) return 'saving'
  if (n.includes('spark')) return 'saving'
  if (n.includes('step-5')) return 'strong'
  if (n.includes('u2-')) return has('flash') ? 'saving' : 'balanced'
  if (n.includes('intern')) return 'balanced'
  if (n.includes('sage') || n.includes('atria')) return 'balanced'

  // 兜底：按常见命名习惯
  if (has('flash', 'lite', 'mini', 'nano', 'tiny', 'small', 'light')) return 'saving'
  if (has('max', 'ultra', 'pro', 'opus', 'astra', 'apex')) return 'strong'
  return 'balanced'
}

function pickCheapestPaidGroup(
  model: PricingModel,
  groupRatio: Record<string, number>
): { group: string; ratio: number } | null {
  const paid = (model.enable_groups || []).filter((g) => g !== 'free')
  let best: string | null = null
  let bestRatio = Number.POSITIVE_INFINITY
  for (const g of paid) {
    const r = Number(groupRatio[g])
    if (Number.isFinite(r) && r > 0 && r < bestRatio) {
      bestRatio = r
      best = g
    }
  }
  if (!best) return null
  return { group: best, ratio: bestRatio }
}

export async function buildTierData(): Promise<TierData> {
  const [pricingRes, freeRes, speedRes, cacheRes] = await Promise.all([
    fetch('/api/pricing', { credentials: 'same-origin' }),
    fetch(`/brand/free-status.json?t=${  Date.now()}`, { cache: 'no-store' }).catch(() => null),
    fetch('/brand/speed-rank.json').catch(() => null),
    fetch(`/brand/cache-probe.json?t=${  Date.now()}`, { cache: 'no-store' }).catch(() => null),
  ])
  if (!pricingRes.ok) throw new Error('模型价格加载失败')
  const pricing = (await pricingRes.json()) as PricingResponse
  const items = pricing.data || []
  const groupRatio = pricing.group_ratio || {}

  const freeStatus: Record<string, { ok?: boolean; ms?: number }> = {}
  try {
    const j = freeRes ? await freeRes.json() : null
    Object.assign(freeStatus, j?.models || {})
  } catch {
    // ignore
  }

  const probeCacheMap: Record<string, number> = {}
  try {
    const cj = cacheRes ? await cacheRes.json() : null
    for (const [name, entry] of Object.entries((cj?.models || {}) as Record<string, { hit?: number; pct?: number }>)) {
      const hit = entry?.hit != null ? Number(entry.hit) : entry?.pct != null ? Number(entry.pct) / 100 : Number.NaN
      if (Number.isFinite(hit)) probeCacheMap[name] = Math.max(0, Math.min(100, Math.round(hit * 100)))
    }
  } catch {
    // ignore
  }

  const speedMap: Record<string, number> = {}
  try {
    const j = speedRes ? await speedRes.json() : null
    const w = j?.windows?.['24h']
    const rows: RankRow[] = Array.isArray(w) ? w : (w?.rows || [])
    for (const r of rows) {
      if (r?.model && Number.isFinite(r.tps)) speedMap[r.model] = r.tps as number
    }
  } catch {
    // ignore
  }

  const all: TierModel[] = []
  const byName: Record<string, TierModel> = {}
  const buckets: Record<TierKey, TierModel[]> = { saving: [], balanced: [], strong: [] }
  const freePool: TierModel[] = []

  for (const m of items) {
    const model = m?.model_name
    if (!model) continue
    if (m.quota_type !== 0) continue // 按次收费（图片等）不参与对话
    const eps = (m as unknown as { supported_endpoint_types?: string[] }).supported_endpoint_types
    if (eps && eps.length > 0 && !eps.includes('openai')) continue

    const qualityTier = classifyModelQuality(model)
    const probePct = probeCacheMap[model]
    const cachePct = probePct != null
      ? probePct
      : m.cache_hit_rate != null && Number.isFinite(Number(m.cache_hit_rate))
        ? Math.round(Number(m.cache_hit_rate) * 100)
        : null
    const cacheSource: 'probe' | 'logs' | null = probePct != null ? 'probe' : cachePct != null ? 'logs' : null
    const isFree = (!m.model_ratio || m.model_ratio <= 0) && (!m.model_price || m.model_price <= 0)

    if (isFree) {
      if ((m.enable_groups || []).includes('free')) {
        const st = freeStatus[model]
        // 最近真实调用失败过的免费线路不再出现在用户可选项里，避免选完才报 quota exceeded
        if (st?.ok === false) continue
        const t: TierModel = {
          model,
          group: 'free',
          groupRatio: 0,
          tier: qualityTier,
          pct: 0,
          officialInputCNY: null,
          inputCNY: 0,
          outputCNY: 0,
          free: true,
          description: m.description,
          tps: speedMap[model] ?? null,
          cachePct,
          cacheSource,
          ok: st?.ok,
          ms: st?.ms ?? null,
        }
        all.push(t)
        byName[model] = t
        freePool.push(t)
        buckets[qualityTier].push(t)
      }
      continue
    }

    if (m.model_price && m.model_price > 0) continue // 按次计费的模型不参与

    const g = pickCheapestPaidGroup(m, groupRatio)
    if (!g) continue
    const d = getOfficialDiscount(m, USD_RATE, groupRatio, g.group)
    const pct = d ? Math.round(d.maxPct * 10) / 10 : null
    const outRatio = m.completion_ratio && m.completion_ratio > 0 ? m.completion_ratio : 1
    const inputCNY = (m.model_ratio || 0) * 2 * USD_RATE * g.ratio
    const t: TierModel = {
      model,
      group: g.group,
      groupRatio: g.ratio,
      tier: qualityTier,
      pct,
      officialInputCNY: d?.officialInputCNY ?? null,
      inputCNY,
      outputCNY: inputCNY * outRatio,
      free: false,
      description: m.description,
      tps: speedMap[model] ?? null,
      cachePct,
      cacheSource,
    }
    all.push(t)
    byName[model] = t
    buckets[qualityTier].push(t)
  }

  // 免费池：先排实测能用的，再按实测延迟从快到慢
  const speedOrder = (a: TierModel, b: TierModel) => {
    const ao = a.ok === false ? 1 : 0
    const bo = b.ok === false ? 1 : 0
    if (ao !== bo) return ao - bo
    const am = a.ms ?? 99999
    const bm = b.ms ?? 99999
    if (am !== bm) return am - bm
    return a.model.localeCompare(b.model)
  }
  freePool.sort(speedOrder)

  // 每档内：有免费线路的先用免费（按实测快慢），再按官方价从高到低（同模型的各条线路挨在一起）
  const byOfficial = (a: TierModel, b: TierModel) =>
    (b.officialInputCNY ?? 0) - (a.officialInputCNY ?? 0) ||
    (b.pct ?? 0) - (a.pct ?? 0) ||
    a.model.localeCompare(b.model)

  for (const k of TIER_ORDER) {
    buckets[k].sort((a, b) => {
      if (a.free !== b.free) return a.free ? -1 : 1
      if (a.free && b.free) return speedOrder(a, b)
      return byOfficial(a, b)
    })
  }

  return { all, byName, freePool, buckets, loadedAt: Date.now() }
}

/** 某个档位下的候选模型顺序；游客只看该档里的免费线路。 */
export function pickCandidates(td: TierData, tier: TierKey, opts?: { freeOnly?: boolean }): TierModel[] {
  const list = td.buckets[tier]
  return opts?.freeOnly ? list.filter((m) => m.free) : [...list]
}

/** 对比默认选：轻量/中档/旗舰 各一个（游客：各档取免费的第一个）。 */
export function pickCompareDefaults(td: TierData, freeOnly?: boolean): string[] {
  const picks: string[] = []
  for (const k of TIER_ORDER) {
    const list = freeOnly ? td.buckets[k].filter((m) => m.free) : td.buckets[k]
    const c = list[0]
    if (c && !picks.includes(c.model)) picks.push(c.model)
  }
  return picks
}