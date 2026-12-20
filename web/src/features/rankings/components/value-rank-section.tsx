import { Trophy } from 'lucide-react'
import { useMemo } from 'react'

import { Skeleton } from '@/components/ui/skeleton'
import { usePricingData } from '@/features/pricing/hooks/use-pricing-data'
import { formatPercent, getOfficialDiscount } from '@/features/pricing/lib/official-discount'

/**
 * 性价比排行：本站（中转）价 占 厂商直连官方价 的百分比，越低越划算。
 * 只统计能从厂商官网核到官方价的 token 计费付费模型，
 * 价格与占比全部取自 /api/pricing 实时数据，不依赖任何静态快照。
 */
export function ValueRankSection() {
  const { models, usdExchangeRate, groupRatio, isLoading } = usePricingData()

  const rows = useMemo(() => {
    return models
      .map((model) => {
        const d = getOfficialDiscount(model, usdExchangeRate, groupRatio)
        if (!d) return null
        return {
          name: model.model_name,
          vendor: model.vendor_name ?? '',
          pct: d.maxPct,
          inputPct: d.inputPct,
          outputPct: d.outputPct,
          siteInput: d.siteInputCNY,
          officialInput: d.officialInputCNY,
        }
      })
      .filter((row): row is NonNullable<typeof row> => row !== null)
      .sort((a, b) => a.pct - b.pct)
      .slice(0, 20)
  }, [models, usdExchangeRate, groupRatio])

  if (isLoading) {
    return <Skeleton className='h-[520px] w-full rounded-xl' />
  }
  if (rows.length === 0) return null

  const now = new Date()
  const stamp = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`

  return (
    <section id='value-rank' className='bg-card overflow-hidden rounded-xl border shadow-sm'>
      <header className='border-b bg-gradient-to-r from-amber-500/[0.08] via-transparent to-transparent px-5 py-5 sm:px-6'>
        <div className='flex flex-wrap items-start justify-between gap-3'>
          <div className='min-w-0'>
            <h2 className='text-foreground flex items-center gap-2 text-base font-semibold sm:text-lg'>
              <Trophy className='size-5 text-amber-500' />
              性价比排行：价格与官方直连价对比
            </h2>
            <p className='text-muted-foreground mt-1.5 max-w-2xl text-sm leading-6'>
              百分比越低越划算。官方直连价 = 厂商官网公开标准价（美元按 {usdExchangeRate.toFixed(2)} 折算）；
              本站价 = 中转站实际扣费单价。输入、输出分别计算，排序取两者中较高的占比，避免用“最低一档”美化排名。
            </p>
          </div>
          <div className='shrink-0 rounded-lg border border-amber-500/20 bg-amber-500/[0.06] px-3.5 py-2 text-right'>
            <div className='text-muted-foreground text-[11px]'>数据实时取自行情接口</div>
            <div className='text-sm font-semibold tabular-nums text-amber-600 dark:text-amber-400'>
              更新于 {stamp}
            </div>
          </div>
        </div>
      </header>

      <div className='divide-y divide-border/60'>
        {rows.map((row, idx) => (
          <div key={row.name} className='flex items-center gap-3 px-4 py-2.5 hover:bg-muted/30 sm:px-5'>
            <span className='text-muted-foreground w-7 shrink-0 text-right font-mono text-xs tabular-nums'>
              {idx + 1}
            </span>
            <div className='min-w-0 flex-1'>
              <div className='flex items-baseline gap-2'>
                <span className='truncate font-mono text-sm text-foreground'>{row.name}</span>
                {row.vendor ? (
                  <span className='text-muted-foreground shrink-0 text-[11px]'>{row.vendor}</span>
                ) : null}
              </div>
              <div className='text-muted-foreground mt-1 flex items-center gap-2 text-[11px] tabular-nums'>
                <span>本站 ¥{row.siteInput.toFixed(2)}</span>
                <span className='opacity-50'>/</span>
                <span>官方直连 ¥{row.officialInput.toFixed(2)}</span>
                <span className='opacity-50'>·</span>
                <span>输入 {formatPercent(row.inputPct)} · 输出 {formatPercent(row.outputPct)}</span>
              </div>
            </div>
            <div className='w-24 shrink-0 sm:w-40'>
              <div className='bg-muted h-2 overflow-hidden rounded-full'>
                <div
                  className='h-full rounded-full bg-gradient-to-r from-[#2563eb] to-[#0d9488]'
                  style={{ width: `${Math.min(Math.max(row.pct, 0), 100)}%` }}
                />
              </div>
            </div>
            <span
              className={`w-14 shrink-0 text-right font-mono text-sm font-semibold tabular-nums ${
                row.pct > 100
                  ? 'text-rose-600 dark:text-rose-400'
                  : row.pct >= 60
                    ? 'text-amber-600 dark:text-amber-400'
                    : 'text-teal-600 dark:text-teal-300'
              }`}
            >
              {formatPercent(row.pct)}
            </span>
          </div>
        ))}
      </div>

      <footer className='text-muted-foreground border-t bg-muted/20 px-5 py-3 text-[11px] leading-5'>
        只收录能从厂商官网核对到官方价的 token 计费模型；官方价未公开的模型（如新上架的 GLM-5.3-FlashX、混元、MiMo）不参与排名，避免拿中转报价冒充官方价。
        本表每 10 分钟随价格接口自动刷新，调价后无需等人工更新。
      </footer>
    </section>
  )
}
