import { useEffect, useState } from 'react'

export type SiteStats = {
  total: number
  lines: number
  free: number
  paid: number
  minDisc: number
  maxDisc: number
}

const FALLBACK: SiteStats = {
  total: 318,
  lines: 318,
  free: 71,
  paid: 247,
  minDisc: 3.5,
  maxDisc: 80.7,
}
let cached: SiteStats | null = null
let inflight: Promise<SiteStats | null> | null = null
const listeners = new Set<(s: SiteStats) => void>()

function load(): Promise<SiteStats | null> {
  if (cached) return Promise.resolve(cached)
  if (inflight) return inflight
  inflight = Promise.all([
    fetch('/brand/limits-data.json', { cache: 'no-store' })
      .then((r) => (r.ok ? r.json() : null))
      .catch(() => null),
    fetch('/brand/tiers.json', { cache: 'no-store' })
      .then((r) => (r.ok ? r.json() : null))
      .catch(() => null),
  ])
    .then(([d, td]) => {
      const rows = (d?.rows ?? []) as Array<{
        free?: boolean
        disc?: number | null
      }>
      if (!rows.length) return null
      const paid = rows.filter((r) => !r.free)
      const discs = paid
        .map((r) => r.disc)
        .filter((v): v is number => typeof v === 'number')
      const ts = (td as { stats?: Record<string, number> } | null)?.stats
      const s: SiteStats = {
        total: ts?.models ?? rows.length,
        lines: ts?.lines ?? rows.length,
        free: ts?.free_models ?? rows.length - paid.length,
        paid: ts?.paid_models ?? paid.length,
        minDisc: discs.length ? Math.min(...discs) : FALLBACK.minDisc,
        maxDisc: discs.length ? Math.max(...discs) : FALLBACK.maxDisc,
      }
      cached = s
      listeners.forEach((fn) => fn(s))
      return s
    })
    .catch(() => null)
    .finally(() => {
      inflight = null
    })
  return inflight
}

/** 在售模型数、免费/付费数量、折扣区间统一从 /brand/limits-data.json 取，文案里不再写死。 */
export function useSiteStats(): SiteStats {
  const [stats, setStats] = useState<SiteStats>(cached ?? FALLBACK)
  useEffect(() => {
    if (cached) {
      setStats(cached)
      return
    }
    let alive = true
    load().then((s) => {
      if (alive && s) setStats(s)
    }).catch(() => {})
    const fn = (s: SiteStats) => {
      if (alive) setStats(s)
    }
    listeners.add(fn)
    return () => {
      alive = false
      listeners.delete(fn)
    }
  }, [])
  return stats
}

/** 把文案里的 {{model_total}} 之类占位符换成实时数字。 */
export function fillStats(
  text: string | undefined,
  s: SiteStats,
  _lang = 'zh'
): string {
  if (!text) return ''
  return text
    .replaceAll('{{model_total}}', String(s.total))
    .replaceAll('{{free_count}}', String(s.free))
    .replaceAll('{{paid_count}}', String(s.paid))
    .replaceAll('{{min_discount}}', String(s.minDisc))
    .replaceAll('{{max_discount}}', String(s.maxDisc))
}


export const QUOTA_PER_CNY = 68493

const TIERS: Array<{ name: string; price: number; fit: string; en: string }> = [
  { name: '体验档', price: 1, fit: '先试试手感', en: 'Trial · one quick test' },
  { name: '入门档', price: 2, fit: '一两次小任务', en: 'Starter · a couple of small tasks' },
  { name: '轻量档', price: 5, fit: '写几篇文章、跑小脚本', en: 'Light · a few articles or small scripts' },
  { name: '常用档', price: 10, fit: '日常写稿、问问题', en: 'Daily · routine drafting and Q&A' },
  { name: '高频档', price: 20, fit: '天天用，长对话不断', en: 'Heavy · everyday long conversations' },
  { name: '进阶档', price: 50, fit: '跑 Claude / GPT 主力模型', en: 'Advanced · main Claude and GPT models' },
  { name: '专业档', price: 100, fit: '批量写稿、代码项目', en: 'Pro · batch drafting and code projects' },
  { name: '重度档', price: 200, fit: '团队共用、长任务', en: 'Intensive · team use and long jobs' },
  { name: '批发档', price: 500, fit: '工作室、转售、长期跑量', en: 'Wholesale · studios and resale' },
]

function quotaWan(price: number): string {
  const wan = (price * QUOTA_PER_CNY) / 10000
  return wan >= 100 ? Math.round(wan).toLocaleString() : wan.toFixed(1)
}

/** 充值档位表：额度永远按「售价 × 68,493」算出来，不手写。 */
export type TierRowData = { name: string; price: number; quota: string; fit: string }

/** 充值档位表结构化数据，由页面用原生 <tr> 渲染。 */
export function tierRowsData(en = false): TierRowData[] {
  return TIERS.map((t) => ({
    name: en ? t.en.split(' · ')[0] : t.name,
    price: t.price,
    quota: en ? `≈ ${quotaWan(t.price)} (×10k credits)` : `约 ${quotaWan(t.price)} 万额度`,
    fit: en ? t.en : t.fit,
  }))
}
