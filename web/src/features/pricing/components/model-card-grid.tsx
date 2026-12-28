import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { memo, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { DEFAULT_PRICING_PAGE_SIZE, DEFAULT_TOKEN_UNIT } from '../constants'
import { fetchCacheProbe } from '../lib/cache-probe'
import { fetchTiers } from '../lib/tiers'
import type { PricingModel, TokenUnit } from '../types'
import { ModelGroupCard, type ProbeRecord, type TierRow } from './model-group-card'

function fallbackBase(name: string) {
  let x = name.trim()
  x = x.replace(/-A6$/, "")
  x = x.replace(/-(?:[A-Z]{2,4}\d{0,2})(?:G\d{2})?$/, "")
  return x.toLowerCase()
}

export interface ModelCardGridProps {
  models: PricingModel[]
  onModelClick: (modelName: string) => void
  priceRate?: number
  usdExchangeRate?: number
  tokenUnit?: TokenUnit
  showRechargePrice?: boolean
  selectedGroup?: string
  sortByStatus?: boolean
}

export const ModelCardGrid = memo(function ModelCardGrid(
  props: ModelCardGridProps
) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const pageSize = DEFAULT_PRICING_PAGE_SIZE
  const tokenUnit = props.tokenUnit ?? DEFAULT_TOKEN_UNIT

  // 档位表：拿不到就退化成一条线一个卡片，不会白屏
  const tiersQuery = useQuery({
    queryKey: ['pricing-tiers'],
    queryFn: fetchTiers,
    staleTime: 5 * 60 * 1000,
    retry: false,
  })

  const groups = useMemo(() => {
    const td = tiersQuery.data
    const byName = new Map<string, PricingModel>()
    for (const m of props.models) byName.set(m.model_name || '', m)

    const order: string[] = []
    const map = new Map<
      string,
      { title: string; vendor?: string; rows: TierRow[] }
    >()

    for (const m of props.models) {
      const n = m.model_name || ''
      const base = td?.model_to_base?.[n] || fallbackBase(n)
      if (map.has(base)) continue
      const g = td?.groups?.[base]
      map.set(base, {
        title: g?.title || n,
        vendor: g?.vendor || m.vendor_name,
        rows: [],
      })
      order.push(base)
    }

    for (const base of order) {
      const holder = map.get(base)
      if (!holder) continue
      const g = td?.groups?.[base]
      if (g) {
        holder.rows = g.tiers
          .map((tr) => ({ tier: tr.tier, pm: byName.get(tr.model) }))
          .filter((x): x is TierRow => Boolean(x.pm))
      }
      if (holder.rows.length === 0) {
        // 无档位数据（新模型未进 tiers.json）：按自身条目铺开
        holder.rows = props.models
          .filter(
            (m) =>
              (td?.model_to_base?.[m.model_name || ''] || fallbackBase(m.model_name || '')) ===
              base
          )
          .map((m) => ({ tier: '', pm: m }))
      }
    }

    return order
      .map((k) => ({ key: k, ...map.get(k)! }))
      .filter((g) => g.rows.length > 0)
  }, [props.models, tiersQuery.data])

  const probeNames = useMemo(
    () => groups.flatMap((g) => g.rows.map((r) => r.pm.model_name || '')),
    [groups]
  )

  const speedQuery = useQuery({
    queryKey: ['speed-rank-24h'],
    queryFn: async () => {
      const res = await fetch(`/brand/speed-rank.json?t=${  Date.now()}`, { cache: 'no-store' })
      if (!res.ok) return null
      const j = (await res.json()) as {
        windows?: Record<string, { rows?: Array<{ model?: string; tps?: number; samples?: number }> }>
        rows?: Array<{ model?: string; tps?: number; samples?: number }>
      }
      const rows = j?.windows?.['24h']?.rows || j?.rows || []
      const map: Record<string, { tps: number; samples: number }> = {}
      for (const row of rows) {
        if (!row?.model) continue
        map[row.model] = { tps: Number(row.tps) || 0, samples: Number(row.samples) || 0 }
      }
      return map
    },
    staleTime: 5 * 60 * 1000,
    retry: false,
  })

  const cacheQuery = useQuery({
    queryKey: ['cache-probe-map'],
    queryFn: fetchCacheProbe,
    staleTime: 30 * 1000,
    refetchInterval: 30 * 1000,
    retry: false,
  })

  const probeQuery = useQuery({
    queryKey: ['model-probe-status', probeNames.length],
    queryFn: async () => {
      const res = await fetch('/api/models/status', { cache: 'no-store' })
      if (!res.ok) return null
      return (await res.json()) as {
        models?: Record<string, ProbeRecord & { at?: number }>
      } | null
    },
    staleTime: 5 * 60 * 1000,
    retry: false,
  })

  const recordsQuery = useQuery({
    queryKey: ['model-probe-records'],
    queryFn: async () => {
      const res = await fetch('/api/model-probe/records', { cache: 'no-store' })
      if (!res.ok) return { records: {} as Record<string, ProbeRecord> }
      const j = (await res.json()) as { records?: Record<string, ProbeRecord> }
      return { records: j.records || {} }
    },
    staleTime: 15_000,
    refetchInterval: 30_000,
    retry: false,
  })

  const sortedGroups = useMemo(() => {
    if (!props.sortByStatus || !probeQuery.data?.models) return groups
    const rank = (g: (typeof groups)[number]) => {
      const values = g.rows.map(
        (r) => probeQuery.data?.models?.[r.pm.model_name || '']?.ok
      )
      if (values.some((v) => v === true)) return 0
      if (values.every((v) => v === false)) return 2
      return 1
    }
    return [...groups].sort((a, b) => rank(a) - rank(b))
  }, [groups, probeQuery.data, props.sortByStatus])

  if (props.models.length === 0) {
    return null
  }

  const totalPages = Math.max(1, Math.ceil(sortedGroups.length / pageSize))
  const currentPage = Math.min(page, totalPages)
  const paged = sortedGroups.slice(
    (currentPage - 1) * pageSize,
    currentPage * pageSize
  )

  return (
    <div className='flex flex-col gap-4 sm:gap-5'>
      <div className='grid grid-cols-1 gap-3 sm:gap-4 md:grid-cols-2 xl:grid-cols-2'>
        {paged.map((group) => (
          <ModelGroupCard
            key={group.key}
            title={group.title}
            vendor={group.vendor}
            tiers={group.rows}
            onClick={props.onModelClick}
            tokenUnit={tokenUnit}
            priceRate={props.priceRate}
            usdExchangeRate={props.usdExchangeRate}
            showRechargePrice={props.showRechargePrice}
            selectedGroup={props.selectedGroup}
            probe={probeQuery.data?.models}
            records={recordsQuery.data?.records}
            speed={speedQuery.data || undefined}
            cache={cacheQuery.data || undefined}
          />
        ))}
      </div>

      {totalPages > 1 && (
        <div className='text-muted-foreground flex flex-col items-center justify-between gap-3 border-t px-4 py-3 text-sm sm:flex-row'>
          <p className='text-muted-foreground'>
            {t('Page {{current}} of {{total}}', {
              current: currentPage,
              total: totalPages,
            })}
          </p>
          <div className='flex items-center gap-2'>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => setPage((current) => Math.max(1, current - 1))}
              disabled={currentPage <= 1}
              className='gap-1.5'
            >
              <ChevronLeft className='size-4' />
              {t('Previous page')}
            </Button>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() =>
                setPage((current) => Math.min(totalPages, current + 1))
              }
              disabled={currentPage >= totalPages}
              className='gap-1.5'
            >
              {t('Next page')}
              <ChevronRight className='size-4' />
            </Button>
          </div>
        </div>
      )}
    </div>
  )
})
