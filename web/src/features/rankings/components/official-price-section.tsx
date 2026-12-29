/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { CircleDollarSign, Info, ShieldCheck } from 'lucide-react'
import { useMemo, useState } from 'react'

import { Skeleton } from '@/components/ui/skeleton'
import { usePricingData } from '@/features/pricing/hooks/use-pricing-data'
import {
  formatCNY,
  formatPercent,
  getOfficialDiscount,
} from '@/features/pricing/lib/official-discount'
import { formatOfficialPrice, getOfficialPrice } from '@/features/pricing/lib/official-price'

function pctClass(value: number): string {
  if (value > 100) return 'text-rose-600 dark:text-rose-400'
  if (value >= 60) return 'text-amber-600 dark:text-amber-400'
  return 'text-teal-600 dark:text-teal-300'
}

export function OfficialPriceSection() {
  const [astraShowAll, setAstraShowAll] = useState(false)
  const { models, usdExchangeRate, groupRatio, isLoading } = usePricingData()

  const rows = useMemo(() => {
    return models
      .map((model) => {
        const discount = getOfficialDiscount(model, usdExchangeRate, groupRatio)
        return discount ? { model, discount } : null
      })
      .filter((row): row is NonNullable<typeof row> => row !== null)
      .sort((a, b) => a.discount.maxPct - b.discount.maxPct)
  }, [models, usdExchangeRate])

  if (isLoading) {
    return <Skeleton className='h-[420px] w-full rounded-xl' />
  }

  if (rows.length === 0) return null

  const lowest = Math.min(...rows.map((row) => row.discount.inputPct))
  const highest = Math.max(...rows.map((row) => row.discount.maxPct))
  const aboveOfficial = rows.filter((row) => row.discount.maxPct > 100)
  const pricedModels = models.filter(
    (model) => model.model_ratio > 0 && !(model.model_price && model.model_price > 0)
  ).length
  const unpricedModels = models.filter(
    (model) => model.model_ratio > 0 && !(model.model_price && model.model_price > 0) &&
      !getOfficialPrice(model.model_name)
  )

  return (
    <section
      id='official-price'
      className='cosmic-card overflow-hidden rounded-2xl'
    >
      <header className='border-b bg-gradient-to-r from-[#2563eb]/[0.08] via-transparent to-transparent px-5 py-5 sm:px-6'>
        <div className='flex flex-wrap items-start justify-between gap-4'>
          <div className='min-w-0'>
            <h2 className='text-foreground flex items-center gap-2 text-base font-semibold sm:text-lg'>
              <CircleDollarSign className='text-teal-600 dark:text-teal-300 size-5' />
              价格与官方价对比
            </h2>
            <p className='text-muted-foreground mt-1.5 max-w-2xl text-sm leading-6'>
              按输入、输出分别计算，不拿“最低一档”代表全部。下方逐条列出本站价、厂商直连官方价、折扣和计费参数，可逐项核对。
            </p>
          </div>
          <div className='shrink-0 rounded-lg border border-[#2563eb]/25 bg-[#2563eb]/[0.06] px-4 py-3 text-right'>
            <div className='text-muted-foreground text-[11px]'>本站价 / 官方价</div>
            <div className='text-2xl font-semibold tabular-nums text-[#1e56d6] dark:text-[#8fb4ff] sm:text-3xl'>
              {Math.floor(lowest)}% – {Math.floor(highest)}%
            </div>
            <div className='text-muted-foreground mt-1 text-[11px]'>
              覆盖 {rows.length} 条已核价付费线路
            </div>
          </div>
        </div>

        <div className='astra-rank-stats mt-4 grid grid-cols-3 gap-2'>
          <div className='rounded-xl border border-[#2563eb]/15 bg-white/50 px-3.5 py-3 backdrop-blur-xs dark:border-white/10 dark:bg-white/[0.04]'>
            <div className='text-muted-foreground text-xs'>最低占比</div>
            <div className='mt-1 text-lg font-semibold tabular-nums'>
              {Math.floor(lowest)}%
            </div>
            <div className='text-muted-foreground mt-0.5 text-[11px]'>
              约为官方价的 {(Math.floor(lowest) / 10).toFixed(1)} 折
            </div>
          </div>
          <div className='rounded-xl border border-[#2563eb]/15 bg-white/50 px-3.5 py-3 backdrop-blur-xs dark:border-white/10 dark:bg-white/[0.04]'>
            <div className='text-muted-foreground text-xs'>已核价 / 全部付费线路</div>
            <div className='mt-1 text-lg font-semibold tabular-nums'>
              {rows.length} / {pricedModels}
            </div>
            <div className='text-muted-foreground mt-0.5 text-[11px]'>
              只收录能从厂商官网核对到的官方价
            </div>
          </div>
          <div className='rounded-xl border border-[#2563eb]/15 bg-white/50 px-3.5 py-3 backdrop-blur-xs dark:border-white/10 dark:bg-white/[0.04]'>
            <div className='text-muted-foreground text-xs'>低于官方价</div>
            <div className='mt-1 text-lg font-semibold tabular-nums'>
              {rows.length - aboveOfficial.length} / {rows.length}
            </div>
            <div className='text-muted-foreground mt-0.5 text-[11px]'>
              {aboveOfficial.length > 0
                ? `${aboveOfficial.length} 个高于官方价，已在表中标红`
                : '当前已核价线路全部低于厂商官方价'}
            </div>
          </div>
        </div>

        <div className='mt-4 flex items-start gap-2 rounded-lg border border-blue-500/20 bg-blue-500/[0.05] px-3.5 py-2.5 text-xs leading-5 text-muted-foreground'>
          <Info className='mt-0.5 size-3.5 shrink-0 text-blue-500' />
          <span>
            官方价来源：OpenAI、Anthropic、xAI、月之暗面、智谱、DeepSeek 官网公开标准价（直连价，不是同行的中转报价）；美元按站内汇率{' '}
            {usdExchangeRate.toFixed(2)} 折算。DeepSeek 官方分时计价，本表按高峰标准价对比，空闲时段官方价减半，实际折扣会更高。图片模型按次计价，不参与 token 折扣对比。
          </span>
        </div>
      </header>

      {/* 移动端：核价线路卡片（桌面端为表格） */}
      <div className='mt-3 md:hidden'>
        {(astraShowAll ? rows : rows.slice(0, 8)).map(({ model, discount }) => (
          <div
            key={model.model_name}
            className='border-border/60 flex items-start justify-between gap-3 border-t py-3'
          >
            <div className='min-w-0'>
              <div className='font-mono text-[12px] font-medium break-all'>{model.model_name}</div>
              <div className='text-muted-foreground mt-0.5 text-[11px]'>
                {model.vendor_name || '未标注厂商'} · 本站 入 {formatCNY(discount.siteInputCNY)} · 出 {formatCNY(discount.siteOutputCNY)}
              </div>
              <div className='text-muted-foreground mt-0.5 text-[11px]'>
                官方 {formatOfficialPrice(discount.official)}
              </div>
            </div>
            <div className='shrink-0 text-right'>
              <div className={`font-mono text-sm font-semibold tabular-nums ${pctClass(discount.inputPct)}`}>
                {formatPercent(discount.inputPct)}
              </div>
              <div className='text-muted-foreground mt-0.5 text-[10px]'>价格对比</div>
            </div>
          </div>
        ))}
      </div>

      <div className='hidden max-h-[620px] overflow-auto md:block'>
        <table className='w-full min-w-0 border-collapse text-left text-xs sm:min-w-[920px]'>
          <thead className='bg-muted/60 sticky top-0 z-10 backdrop-blur'>
            <tr className='text-muted-foreground'>
              <th className='px-3 py-2.5 font-medium sm:px-4'>模型</th>
              <th className='px-2 py-2.5 font-medium sm:px-3'>
                <span className='sm:hidden'>本站价</span>
                <span className='hidden sm:inline'>本站（中转）输入 / 输出</span>
              </th>
              <th className='px-2 py-2.5 font-medium sm:px-3'>
                <span className='sm:hidden'>官方价</span>
                <span className='hidden sm:inline'>官方输入 / 输出</span>
              </th>
              <th className='px-2 py-2.5 font-medium sm:px-3'>
                <span className='sm:hidden'>折扣</span>
                <span className='hidden sm:inline'>折扣（输入 / 输出）</span>
              </th>
              <th className='hidden px-3 py-2.5 font-medium sm:table-cell'>补全倍率</th>
              <th className='hidden px-3 py-2.5 font-medium sm:table-cell'>缓存倍率</th>
              <th className='hidden px-3 py-2.5 font-medium sm:table-cell'>计费端点</th>
            </tr>
          </thead>
          <tbody>
            {(astraShowAll ? rows : rows.slice(0, 8)).map(({ model, discount }) => (
              <tr key={model.model_name} className='border-t border-border/60 align-top hover:bg-muted/30'>
                <td className='px-2 py-3 sm:px-4'>
                  <div className='font-mono text-[11px] font-medium break-all sm:text-xs'>{model.model_name}</div>
                  <div className='text-muted-foreground mt-0.5 text-[11px]'>
                    {model.vendor_name || '未标注厂商'}
                  </div>
                </td>
                <td className='px-2 py-3 font-mono sm:whitespace-nowrap sm:px-3'>
                  {formatCNY(discount.siteInputCNY)} / {formatCNY(discount.siteOutputCNY)}
                </td>
                <td className='px-2 py-3 font-mono sm:whitespace-nowrap sm:px-3'>
                  {formatOfficialPrice(discount.official)}
                  <div className='text-muted-foreground mt-0.5 hidden text-[11px] font-sans sm:block'>
                    {discount.official.currency === 'USD'
                      ? `≈ ${formatCNY(discount.officialInputCNY)} / ${formatCNY(discount.officialOutputCNY)}`
                      : '人民币官方价'}
                  </div>
                </td>
                <td className='px-2 py-3 sm:whitespace-nowrap sm:px-3'>
                  <span className={`font-mono font-semibold tabular-nums ${pctClass(discount.inputPct)}`}>
                    {formatPercent(discount.inputPct)}
                  </span>
                  <span className='text-muted-foreground'> / </span>
                  <span className={`font-mono font-semibold tabular-nums ${pctClass(discount.outputPct)}`}>
                    {formatPercent(discount.outputPct)}
                  </span>
                  {discount.maxPct > 100 && (
                    <div className='mt-1 text-[10px] font-medium text-rose-600 dark:text-rose-400'>
                      高于官方价
                    </div>
                  )}
                </td>
                <td className='hidden px-3 py-3 whitespace-nowrap font-mono sm:table-cell'>
                  {model.completion_ratio ? `${model.completion_ratio}×` : '—'}
                </td>
                <td className='hidden px-3 py-3 whitespace-nowrap font-mono sm:table-cell'>
                  {model.cache_ratio ? `${model.cache_ratio}×` : '—'}
                </td>
                <td className='hidden px-3 py-3 text-[11px] sm:table-cell'>
                  {(model.supported_endpoint_types || []).join(', ') || '—'}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {rows.length > 8 && (
        <div className='border-t px-5 py-3 text-center'>
          <button
            type='button'
            onClick={() => setAstraShowAll((v) => !v)}
            className='text-muted-foreground hover:text-foreground rounded-full border border-white/10 px-3.5 py-1.5 text-xs transition-colors'
          >
            {astraShowAll ? '收起明细' : `展开全部 ${rows.length} 条核价明细`}
          </button>
        </div>
      )}

      <footer className='flex flex-wrap items-center justify-between gap-2 border-t bg-muted/20 px-5 py-3 text-[11px] text-muted-foreground'>
        <span className='inline-flex items-center gap-1.5'>
          <ShieldCheck className='size-3.5 text-teal-600 dark:text-teal-300' />
          {unpricedModels.length > 0
            ? `未核价 ${unpricedModels.length} 个模型（厂商未公开定价），卡片标注“需询价”，不参与百分比排名。`
            : '价格与官方价逐条对照；官方价缺失的模型不参与百分比排名，也不编造基准价。'}
        </span>
        <span>价格口径：厂商官网公开标准价，随核价实时更新</span>
      </footer>
    </section>
  )
}
