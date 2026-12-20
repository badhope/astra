import { useEffect, useMemo, useState } from 'react'

import type { PricingModel } from '@/features/pricing/types'
import { groupLabel } from '@/features/pricing/lib/group-meta'
import {
  formatCny,
  getGroupTokenCost,
  type GroupTokenCost,
} from '@/features/pricing/lib/token-cost'
import { formatPercent, getOfficialDiscount } from '@/features/pricing/lib/official-discount'
import { OFFICIAL_PRICE_AS_OF } from '@/features/pricing/lib/official-price'
import { cn } from '@/lib/utils'

type PricingRow = {
  model_name?: string
  model_ratio?: number
  completion_ratio?: number
  cache_ratio?: number | null
  vendor_name?: string
  tags?: string
  enable_groups?: string[]
  group_ratio?: Record<string, number>
}

type PricingPayload = {
  data?: PricingRow[]
  group_ratio?: Record<string, number>
  usable_group?: Record<string, string | { desc?: string }>
}

type PriceLine = {
  row: PricingRow
  group: string
  cost: GroupTokenCost
  official: ReturnType<typeof getOfficialDiscount>
}

const RECOMMENDED = [
  'gpt-6-sol-RR',
  'claude-haiku-5-5-OL',
  'claude-opus-5-5-HP',
  'glm-5.4-RN',
  'deepseek-v4.1-flash-CO',
  'kimi-k3-RN',
  'qwen4-max-OL',
]

const RATE = 7.3

const FAMILIES = [
  { key: 'all', label: '全部模型' },
  { key: 'gpt', label: 'GPT' },
  { key: 'claude', label: 'Claude' },
  { key: 'gemini', label: 'Gemini' },
  { key: 'grok', label: 'Grok' },
  { key: 'deepseek', label: 'DeepSeek' },
  { key: 'qwen', label: 'Qwen' },
  { key: 'glm', label: 'GLM' },
  { key: 'kimi', label: 'Kimi' },
  { key: 'other', label: '其他' },
] as const

const TIERS = [
  { key: 'all', label: '全部档位' },
  { key: 'ultra', label: '极限省钱' },
  { key: 'saving', label: '省钱' },
  { key: 'economy', label: '均衡' },
  { key: 'standard', label: '标准' },
  { key: 'default', label: '稳定' },
  { key: 'express', label: '极速' },
] as const

const SORTS = [
  { key: 'mixed', label: '50/50 混合' },
  { key: 'input', label: '按输入价' },
  { key: 'output', label: '按输出价' },
] as const

type SortKey = (typeof SORTS)[number]['key']

function familyOf(group: string): string {
  const key = group.split('-')[0] || 'other'
  return FAMILIES.some((item) => item.key === key) ? key : 'other'
}

function tierOf(group: string): string {
  return group.split('-').pop() || ''
}

function readDeadModels(data: unknown): Set<string> {
  const models = (data as { models?: unknown } | null)?.models
  if (!models) return new Set()
  if (Array.isArray(models)) {
    return new Set(
      models
        .filter((item) => item && typeof item === 'object' && (item as { ok?: boolean }).ok === false)
        .map((item) => String((item as { model?: string }).model || ''))
        .filter(Boolean)
    )
  }
  if (typeof models === 'object') {
    return new Set(
      Object.entries(models as Record<string, { ok?: boolean }>)
        .filter(([, value]) => value?.ok === false)
        .map(([key]) => key)
        .filter(Boolean)
    )
  }
  return new Set()
}

export function PriceRankSection() {
  const [payload, setPayload] = useState<PricingPayload | null>(null)
  const [dead, setDead] = useState<Set<string>>(new Set())
  const [family, setFamily] = useState<(typeof FAMILIES)[number]['key']>('all')
  const [tier, setTier] = useState<(typeof TIERS)[number]['key']>('all')
  const [sortBy, setSortBy] = useState<SortKey>('mixed')
  const [showAll, setShowAll] = useState(false)
  const [error, setError] = useState(false)

  useEffect(() => {
    let alive = true
    fetch('/api/pricing', { cache: 'no-store' })
      .then((res) => res.json())
      .then((data) => {
        if (alive) setPayload(data)
      })
      .catch(() => {
        if (alive) setError(true)
      })
    fetch('/api/models/status', { cache: 'no-store' })
      .then((res) => res.json())
      .then((data) => {
        if (alive) setDead(readDeadModels(data))
      })
      .catch(() => {})
    return () => {
      alive = false
    }
  }, [])

  const allLines = useMemo(() => {
    const ratios = payload?.group_ratio || {}
    const lines: PriceLine[] = []
    for (const row of payload?.data || []) {
      if (dead.has(row.model_name || '')) continue
      for (const group of row.enable_groups || []) {
        if (group === 'free' || group === 'internal') continue
        const cost = getGroupTokenCost(
          row as unknown as PricingModel,
          group,
          ratios,
          RATE
        )
        if (!cost) continue
        lines.push({
          row,
          group,
          cost,
          official: getOfficialDiscount(
            row as unknown as PricingModel,
            RATE,
            ratios,
            group
          ),
        })
      }
    }
    return lines.sort((a, b) => a.cost.mixed50_100M - b.cost.mixed50_100M)
  }, [payload, dead])

  const lines = useMemo(
    () =>
      allLines.filter(
        (line) =>
          (family === 'all' || familyOf(line.group) === family) &&
          (tier === 'all' || tierOf(line.group) === tier)
      ),
    [allLines, family, tier]
  )

  const sortedLines = useMemo(
    () =>
      [...lines].sort((a, b) => {
        if (sortBy === 'input') return a.cost.inputPerM - b.cost.inputPerM
        if (sortBy === 'output') return a.cost.outputPerM - b.cost.outputPerM
        return a.cost.mixed50_100M - b.cost.mixed50_100M
      }),
    [lines, sortBy]
  )

  const shownLines = useMemo(
    () => (showAll ? sortedLines : sortedLines.slice(0, 18)),
    [sortedLines, showAll]
  )

  const recommended = useMemo(() => {
    return RECOMMENDED.map((name) => allLines.find((line) => line.row.model_name === name)).filter(
      (line): line is PriceLine => Boolean(line)
    )
  }, [allLines])

  if (error) {
    return (
      <section
        id='price-rank'
        className='cosmic-card text-muted-foreground rounded-2xl border p-5 text-sm'
      >
        价格榜暂时加载失败，稍后刷新重试。
      </section>
    )
  }

  return (
    <section id='price-rank' className='space-y-6'>
      <div className='cosmic-card rounded-2xl border p-4 sm:p-5'>
        <div className='mb-2 flex flex-wrap items-baseline justify-between gap-2'>
          <div>
            <p className='cosmic-eyebrow mb-1'>VALUE · 按分组拆开</p>
            <h2 className='text-base font-semibold sm:text-lg'>
              价格榜 · 同一模型的不同分组分别计价
            </h2>
          </div>
          <span className='text-muted-foreground text-xs'>
            {allLines.length} 条付费线路 · 最低价优先
          </span>
        </div>
        <p className='text-muted-foreground mb-3 text-[11px] leading-5'>
          这里不再用一个“综合价”代表整个模型。每条线路按自己的分组倍率展示输入、输出和缓存命中价；
          榜单固定用 50/50、0% 缓存做同口径横向基准；模型广场卡片会按该模型近30天实测缓存展示典型账单。两者都是估算，不含长上下文阶梯价、工具调用、图片/音频等附加费。官方对比为厂商官网标准价（{OFFICIAL_PRICE_AS_OF} 核对），不是上游成本。图片按次模型不按 token 计费，不参与本榜，去模型广场看按次价。
        </p>
        <div className='flex flex-wrap gap-1.5' role='group' aria-label='模型家族'>
          {FAMILIES.map((item) => (
            <button
              key={item.key}
              type='button'
              onClick={() => {
                setFamily(item.key)
                setShowAll(false)
              }}
              className={cn(
                'rounded-full border px-2.5 py-1 text-[11px] transition-colors',
                family === item.key
                  ? 'border-foreground/30 bg-foreground text-background'
                  : 'border-border text-muted-foreground hover:text-foreground'
              )}
            >
              {item.label}
            </button>
          ))}
        </div>
        <div className='mt-2 flex flex-wrap items-center gap-1.5'>
          <span className='text-muted-foreground text-[11px]'>档位</span>
          {TIERS.map((item) => (
            <button
              key={item.key}
              type='button'
              onClick={() => {
                setTier(item.key)
                setShowAll(false)
              }}
              className={cn(
                'rounded-full border px-2.5 py-1 text-[11px] transition-colors',
                tier === item.key
                  ? 'border-foreground/30 bg-foreground text-background'
                  : 'border-border text-muted-foreground hover:text-foreground'
              )}
            >
              {item.label}
            </button>
          ))}
          <span className='text-muted-foreground ml-2 text-[11px]'>排序</span>
          {SORTS.map((item) => (
            <button
              key={item.key}
              type='button'
              onClick={() => {
                setSortBy(item.key)
                setShowAll(false)
              }}
              className={cn(
                'rounded-full border px-2.5 py-1 text-[11px] transition-colors',
                sortBy === item.key
                  ? 'border-foreground/30 bg-foreground text-background'
                  : 'border-border text-muted-foreground hover:text-foreground'
              )}
            >
              {item.label}
            </button>
          ))}
        </div>
      </div>

      <div className='cosmic-card rounded-2xl border p-4 sm:p-5'>
        <div className='mb-3 flex flex-wrap items-baseline justify-between gap-2'>
          <h2 className='text-base font-semibold sm:text-lg'>编辑推荐 · 稳定优先</h2>
          <span className='text-muted-foreground text-xs'>
            实测可用、速度靠前的主力线路
          </span>
        </div>
        {recommended.length > 0 ? (
          <div className='grid gap-2 sm:grid-cols-2 lg:grid-cols-3'>
            {recommended.map((line) => (
              <a
                key={`${line.row.model_name}-${line.group}`}
                className='border-border/60 hover:border-primary/40 flex items-center justify-between gap-3 rounded-xl border px-3 py-2 transition-colors'
                href={`/models?search=${encodeURIComponent(line.row.model_name || '')}`}
              >
                <span className='min-w-0'>
                  <span className='block truncate font-mono text-xs font-medium'>
                    {line.row.model_name}
                  </span>
                  <span className='text-muted-foreground block truncate text-[10px]'>
                    {line.row.vendor_name || '推荐线路'} · {groupLabel(line.group)}
                  </span>
                </span>
                <span className='shrink-0 text-right'>
                  <span className='block font-mono text-xs font-semibold'>
                    1亿输入 {formatCny(line.cost.input100M)}
                  </span>
                  <span className='text-muted-foreground block text-[10px]'>
                    1亿输出 {formatCny(line.cost.output100M)} · 50/50{' '}
                    {formatCny(line.cost.mixed50_100M)}
                  </span>
                </span>
              </a>
            ))}
          </div>
        ) : (
          <p className='text-muted-foreground text-xs'>正在加载推荐线路…</p>
        )}
      </div>

      <div className='cosmic-card rounded-2xl border p-4 sm:p-5'>
        <div className='mb-3 flex flex-wrap items-baseline justify-between gap-2'>
          <h2 className='text-base font-semibold sm:text-lg'>价格排行 · 按所选维度从低到高</h2>
          <a className='text-primary text-xs hover:underline' href='/models'>
            去模型广场按价格筛选 →
          </a>
        </div>
        <div className='overflow-x-auto'>
          <table className='w-full min-w-[880px] text-left text-xs'>
            <thead className='text-muted-foreground'>
              <tr className='border-border/60 border-b'>
                <th className='py-2 pr-2 font-medium'>#</th>
                <th className='py-2 pr-2 font-medium'>模型 / 供应商</th>
                <th className='py-2 pr-2 font-medium'>分组</th>
                <th className='py-2 pr-2 text-right font-medium'>输入 /1M</th>
                <th className='py-2 pr-2 text-right font-medium'>输出 /1M</th>
                <th className='py-2 pr-2 text-right font-medium'>1亿输入</th>
                <th className='py-2 pr-2 text-right font-medium'>1亿输出</th>
                <th className='py-2 pr-2 text-right font-medium'>1亿混合 50/50</th>
                <th className='py-2 text-right font-medium'>官方对比</th>
              </tr>
            </thead>
            <tbody>
              {shownLines.map((line, index) => (
                <tr
                  key={`${line.row.model_name}-${line.group}`}
                  className='border-border/40 hover:bg-muted/40 border-b last:border-0'
                >
                  <td className='text-muted-foreground py-2 pr-2 tabular-nums'>
                    {index + 1}
                  </td>
                  <td className='py-2 pr-2'>
                    <a
                      className='block max-w-[220px] truncate font-mono hover:underline'
                      href={`/models?search=${encodeURIComponent(line.row.model_name || '')}`}
                      title={line.row.model_name}
                    >
                      {line.row.model_name}
                    </a>
                    <span className='text-muted-foreground text-[10px]'>
                      {line.row.vendor_name}
                    </span>
                  </td>
                  <td className='py-2 pr-2'>
                    <span className='border-border inline-flex rounded-full border px-1.5 py-0.5 text-[10px] whitespace-nowrap'>
                      {groupLabel(line.group)}
                    </span>
                  </td>
                  <td className='py-2 pr-2 text-right font-mono'>
                    {formatCny(line.cost.inputPerM)}
                    {line.cost.cachePerM != null ? (
                      <span className='text-muted-foreground block text-[9px]'>
                        缓存 {formatCny(line.cost.cachePerM)}
                      </span>
                    ) : null}
                  </td>
                  <td className='py-2 pr-2 text-right font-mono'>
                    {formatCny(line.cost.outputPerM)}
                  </td>
                  <td className='py-2 pr-2 text-right font-mono'>
                    {formatCny(line.cost.input100M)}
                  </td>
                  <td className='py-2 pr-2 text-right font-mono'>
                    {formatCny(line.cost.output100M)}
                  </td>
                  <td className='py-2 pr-2 text-right font-mono font-semibold'>
                    {formatCny(line.cost.mixed50_100M)}
                  </td>
                  <td className='text-muted-foreground py-2 text-right text-[10px] whitespace-nowrap'>
                    {line.official &&
                    Number.isFinite(line.official.inputPct) &&
                    line.official.inputPct > 0 &&
                    line.official.inputPct < 999 ? (
                      <>
                        输入 {formatPercent(line.official.inputPct)}
                        <br />
                        输出 {formatPercent(line.official.outputPct)}
                      </>
                    ) : (
                      '—'
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {!lines.length && (
          <p className='text-muted-foreground py-6 text-center text-xs'>
            {payload ? '当前筛选没有可用付费线路。' : '正在加载价格数据…'}
          </p>
        )}
        {lines.length > shownLines.length && (
          <button
            type='button'
            onClick={() => setShowAll((value) => !value)}
            className='text-primary mt-3 text-xs hover:underline'
          >
            {showAll ? '收起' : `查看全部 ${lines.length} 条线路`}
          </button>
        )}
      </div>
    </section>
  )
}

export function RecommendedStrip() {
  return null
}