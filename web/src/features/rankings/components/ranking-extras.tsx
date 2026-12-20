import { useEffect, useMemo, useState, type ReactNode } from 'react'

import type { PricingModel } from '@/features/pricing/types'
import { formatCny, getTokenCostSummary } from '@/features/pricing/lib/token-cost'
import { cn } from '@/lib/utils'

type PricingRow = {
  model_name?: string
  vendor_name?: string
  model_ratio?: number
  completion_ratio?: number
  cache_ratio?: number | null
  enable_groups?: string[]
}

type PricingPayload = {
  data?: PricingRow[]
  group_ratio?: Record<string, number>
}

type SpeedRow = {
  model: string
  vendor?: string
  tps: number
  samples: number
  paid?: boolean
  free?: boolean
  median_sec?: number
}

type SpeedPayload = {
  updated?: string
  windows?: Record<string, { rows?: SpeedRow[] }>
}

type StatusPayload = {
  checked_at?: number
  models?: Record<
    string,
    { ok?: boolean; ms?: number; tps?: number | null; err?: string }
  >
}

type PriceInfo = {
  model: string
  vendor?: string
  group: string
  mixed50: number
}

function modelPriceMap(payload: PricingPayload | null): Map<string, PriceInfo> {
  const result = new Map<string, PriceInfo>()
  const ratios = payload?.group_ratio || {}
  for (const row of payload?.data || []) {
    const summary = getTokenCostSummary(
      row as unknown as PricingModel,
      ratios,
      undefined,
      7.3
    )
    if (!summary.cost || !summary.group) continue
    const current = result.get(row.model_name || '')
    if (!current || summary.cost.mixed50_100M < current.mixed50) {
      result.set(row.model_name || '', {
        model: row.model_name || '',
        vendor: row.vendor_name,
        group: summary.group,
        mixed50: summary.cost.mixed50_100M,
      })
    }
  }
  return result
}

function RankingCard(props: {
  title: string
  subtitle: string
  caveat: string
  children: ReactNode
}) {
  return (
    <div className='cosmic-card rounded-2xl border p-4'>
      <div className='mb-2'>
        <h2 className='text-sm font-semibold sm:text-base'>{props.title}</h2>
        <p className='text-muted-foreground mt-0.5 text-[11px]'>
          {props.subtitle}
        </p>
      </div>
      <div className='space-y-1.5'>{props.children}</div>
      <p className='text-muted-foreground/60 mt-2 border-t pt-2 text-[10px] leading-4'>
        {props.caveat}
      </p>
    </div>
  )
}

export function RankingExtras() {
  const [pricing, setPricing] = useState<PricingPayload | null>(null)
  const [speed, setSpeed] = useState<SpeedPayload | null>(null)
  const [status, setStatus] = useState<StatusPayload | null>(null)

  useEffect(() => {
    let alive = true
    fetch('/api/pricing', { cache: 'no-store' })
      .then((res) => res.json())
      .then((data) => {
        if (alive) setPricing(data)
      })
      .catch(() => {})
    fetch(`/brand/speed-rank.json?t=${Date.now()}`, { cache: 'no-store' })
      .then((res) => res.json())
      .then((data) => {
        if (alive) setSpeed(data)
      })
      .catch(() => {})
    fetch('/api/models/status', { cache: 'no-store' })
      .then((res) => res.json())
      .then((data) => {
        if (alive) setStatus(data)
      })
      .catch(() => {})
    return () => {
      alive = false
    }
  }, [])

  const priceMap = useMemo(() => modelPriceMap(pricing), [pricing])
  const speedRows = useMemo(() => speed?.windows?.['24h']?.rows || [], [speed])

  const valueRows = useMemo(
    () =>
      speedRows
        .filter((row) => row.paid && priceMap.has(row.model) && row.tps > 0)
        .map((row) => {
          const price = priceMap.get(row.model)!
          return {
            ...row,
            price,
            score: row.tps / Math.max(price.mixed50, 0.01),
          }
        })
        .sort((a, b) => b.score - a.score)
        .slice(0, 8),
    [speedRows, priceMap]
  )

  const freeRows = useMemo(
    () =>
      speedRows
        .filter((row) => row.free && !row.paid)
        .sort((a, b) => b.tps - a.tps)
        .slice(0, 8),
    [speedRows]
  )

  const availableRows = useMemo(() => {
    const models = status?.models || {}
    return Object.entries(models)
      .filter(([, value]) => value.ok === true)
      .map(([model, value]) => ({ model, ...value }))
      .sort((a, b) => (a.ms || Number.MAX_SAFE_INTEGER) - (b.ms || Number.MAX_SAFE_INTEGER))
      .slice(0, 8)
  }, [status])

  return (
    <section id='more-rankings' className='space-y-3'>
      <div className='flex flex-wrap items-baseline justify-between gap-2'>
        <div>
          <p className='cosmic-eyebrow mb-1'>MORE · 多维榜单</p>
          <h2 className='text-base font-semibold sm:text-lg'>不只看谁最便宜</h2>
        </div>
        <span className='text-muted-foreground text-xs'>
          速度样本：{speed?.updated || '加载中'}
        </span>
      </div>

      <div className='grid gap-3 lg:grid-cols-3'>
        <RankingCard
          title='性价比榜'
          subtitle='按「输出速度 ÷ 1亿 50/50 成本」排序'
          caveat='只反映速度和价格，不代表模型能力；价格按该模型最低价分组估算。'
        >
          {valueRows.length ? (
            valueRows.map((row) => (
              <a
                key={row.model}
                className='hover:bg-muted/50 flex items-center justify-between gap-2 rounded-lg px-1.5 py-1.5 text-xs'
                href={`/models?search=${encodeURIComponent(row.model)}`}
              >
                <span className='min-w-0'>
                  <span className='block truncate font-mono'>{row.model}</span>
                  <span className='text-muted-foreground text-[10px]'>
                    {row.price.vendor || row.vendor || 'AI'} · 1亿50/50{' '}
                    {formatCny(row.price.mixed50)}
                  </span>
                </span>
                <span className='shrink-0 text-right font-mono'>
                  <span className='block'>{row.tps.toFixed(1)} tok/s</span>
                  <span className='text-muted-foreground text-[10px]'>性价比优先</span>
                </span>
              </a>
            ))
          ) : (
            <p className='text-muted-foreground py-4 text-xs'>正在等速度/价格数据…</p>
          )}
        </RankingCard>

        <RankingCard
          title='免费模型速度榜'
          subtitle='免费线路按真实输出速度排序'
          caveat='免费池共享上游额度，速度只代表最近成功样本；额度用完会 429。'
        >
          {freeRows.length ? (
            freeRows.map((row) => (
              <a
                key={row.model}
                className='hover:bg-muted/50 flex items-center justify-between gap-2 rounded-lg px-1.5 py-1.5 text-xs'
                href={`/models?search=${encodeURIComponent(row.model)}`}
              >
                <span className='min-w-0'>
                  <span className='block truncate font-mono'>{row.model}</span>
                  <span className='text-muted-foreground text-[10px]'>
                    {row.vendor || 'AI'} · {row.samples} 条样本
                  </span>
                </span>
                <span className='shrink-0 font-mono'>{row.tps.toFixed(1)} tok/s</span>
              </a>
            ))
          ) : (
            <p className='text-muted-foreground py-4 text-xs'>当前没有足够的免费样本。</p>
          )}
        </RankingCard>

        <RankingCard
          title='实时可用性榜'
          subtitle='当前探针能通、响应最快的线路'
          caveat='这是此刻的单次探针快照，不是历史成功率；上游波动时请以实际请求为准。'
        >
          {availableRows.length ? (
            availableRows.map((row) => (
              <a
                key={row.model}
                className='hover:bg-muted/50 flex items-center justify-between gap-2 rounded-lg px-1.5 py-1.5 text-xs'
                href={`/models?search=${encodeURIComponent(row.model)}`}
              >
                <span className='min-w-0'>
                  <span className='block truncate font-mono'>{row.model}</span>
                  <span className='text-muted-foreground text-[10px]'>
                    {row.tps ? `${Number(row.tps).toFixed(1)} tok/s` : '已响应'}
                  </span>
                </span>
                <span
                  className={cn(
                    'shrink-0 font-mono',
                    (row.ms || 0) < 3000
                      ? 'text-emerald-600 dark:text-emerald-400'
                      : 'text-muted-foreground'
                  )}
                >
                  {row.ms ? `${(row.ms / 1000).toFixed(1)}s` : '—'}
                </span>
              </a>
            ))
          ) : (
            <p className='text-muted-foreground py-4 text-xs'>正在读取探针状态…</p>
          )}
        </RankingCard>
      </div>
    </section>
  )
}