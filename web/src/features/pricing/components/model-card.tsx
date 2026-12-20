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
import { ChevronRight } from 'lucide-react'
import { memo, useMemo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardFooter, CardHeader } from '@/components/ui/card'
import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { DEFAULT_TOKEN_UNIT } from '../constants'
import { useBillingTime } from '../hooks/use-billing-time'
import {
  getCardExamplePrice,
  getDynamicDisplayGroupRatio,
  getDynamicPriceUnitLabelKey,
  getDynamicPricingSummary,
  isUnconfiguredTaskUsageModel,
} from '../lib/dynamic-price'
import { isFreeModel, parseTags } from '../lib/filters'
import { isTokenBasedModel } from '../lib/model-helpers'
import { withBasePricing } from '../lib/plugin-pricing'
import { getOfficialPrice, OFFICIAL_PRICE_AS_OF, OFFICIAL_PRICE_SOURCE } from '../lib/official-price'
import { formatPercent, getOfficialDiscount } from '../lib/official-discount'
import { groupLabel } from '../lib/group-meta'
import { formatCny, getTokenCostSummary, getTypical100M } from '../lib/token-cost'
import { formatPrice, formatRequestPrice } from '../lib/price'
import { taskPriceLabel, taskUsageUnitLabel } from '../lib/task-price-display'
import type { PricingModel, PriceType, TokenUnit } from '../types'
import { ModelBillingModeBadge } from './model-billing-mode-badge'
import { ModelPerfBadge, type ModelPerfBadgeData } from './model-perf-badge'

export interface ModelCardProps {
  model: PricingModel
  onClick: (modelName: string) => void
  priceRate?: number
  usdExchangeRate?: number
  tokenUnit?: TokenUnit
  showRechargePrice?: boolean
  selectedGroup?: string
  perf?: ModelPerfBadgeData
  probe?: { ok?: boolean; ms?: number; ts?: number; at?: number }
}

export const ModelCard = memo(function ModelCard(props: ModelCardProps) {
  const { t, i18n } = useTranslation()
  const tokenUnit = props.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const priceRate = props.priceRate ?? 1
  const usdExchangeRate = props.usdExchangeRate ?? 1
  const showRechargePrice = props.showRechargePrice ?? false
  // Prices summarise the model-level price when ordinary requests pay it.
  const model = useMemo(() => withBasePricing(props.model), [props.model])
  const officialPrice = getOfficialPrice(props.model.model_name)
  const isTokenBased = isTokenBasedModel(model)
  const tokenUnitLabel = tokenUnit === 'K' ? '1K' : '1M'
  const tags = parseTags(props.model.tags)
  const isFree = isFreeModel(props.model)
  const groupRatio = props.model.group_ratio || {}
  const tokenCostSummary = useMemo(
    () =>
      getTokenCostSummary(
        model,
        groupRatio,
        props.selectedGroup,
        props.usdExchangeRate ?? 7.3
      ),
    [model, groupRatio, props.selectedGroup, props.usdExchangeRate]
  )
  const tokenCost = tokenCostSummary.cost

  const observedHit = model.cache_hit_rate
  const cacheLabel =
    tokenCost?.cachePerM != null
      ? observedHit != null
        ? `实测缓存${Math.round(observedHit * 100)}%`
        : '无缓存样本·按0%'
      : '无缓存价'

  const displayGroupLabel = tokenCost ? groupLabel(tokenCost.group) : ''
  const officialDiscount = useMemo(
    () =>
      getOfficialDiscount(
        model,
        props.usdExchangeRate ?? 7.3,
        groupRatio,
        props.selectedGroup
      ),
    [model, groupRatio, props.selectedGroup, props.usdExchangeRate]
  )
  const groups = props.model.enable_groups || []
  const endpoints = props.model.supported_endpoint_types || []
  const modelIconKey = props.model.icon || props.model.vendor_icon
  const modelIcon = modelIconKey ? getLobeIcon(modelIconKey, 28) : null
  const xjIsCode = (props.model.model_name || '').startsWith('xj-')
  const xjRealName = xjIsCode
    ? (props.model.description || '').split('·')[0].trim() ||
      props.model.model_name
    : props.model.model_name
  const initial = props.model.model_name?.charAt(0).toUpperCase() || '?'
  const isUnconfiguredTaskUsage = isUnconfiguredTaskUsageModel(model)
  const billingTime = useBillingTime(model.billing_expr)
  const currency = useSystemConfigStore((state) => state.config.currency)
  const dynamicPriceOptions = useMemo(
    () => ({
      now: billingTime === undefined ? undefined : new Date(billingTime),
      tokenUnit,
      showRechargePrice,
      priceRate,
      usdExchangeRate,
      groupRatioMultiplier: getDynamicDisplayGroupRatio(
        model,
        props.selectedGroup
      ),
    }),
    [
      model,
      props.selectedGroup,
      billingTime,
      tokenUnit,
      showRechargePrice,
      priceRate,
      usdExchangeRate,
    ]
  )
  const dynamicSummary = useMemo(
    () => getDynamicPricingSummary(model, dynamicPriceOptions),
    // Currency is read indirectly by the price formatter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [model, dynamicPriceOptions, currency]
  )
  const cardExamplePrice = useMemo(
    () => getCardExamplePrice(model, dynamicPriceOptions),
    // Currency is read indirectly by the price formatter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [model, dynamicPriceOptions, currency]
  )
  let priceSummary: ReactNode
  if (dynamicSummary) {
    const cacheReadEntries = dynamicSummary.secondaryEntries.filter(
      (entry) => entry.field === 'cacheReadPrice' && entry.unit === 'token'
    )
    if (dynamicSummary.isSpecialExpression) {
      priceSummary = (
        <div className='col-span-full min-w-0'>
          <span className='text-warning'>
            {t('Special billing expression')}
          </span>
          <code className='text-muted-foreground mt-1 line-clamp-2 block font-mono text-xs break-all'>
            {dynamicSummary.rawExpression}
          </code>
        </div>
      )
    } else if (
      dynamicSummary.primaryEntries.length > 0 ||
      cacheReadEntries.length > 0
    ) {
      priceSummary = (
        <>
          {[
            dynamicSummary.primaryEntries.slice(
              0,
              dynamicSummary.providerCount ? 2 : undefined
            ),
            cacheReadEntries,
          ]
            .flat()
            .map((entry) => {
              const unitLabelKey = getDynamicPriceUnitLabelKey(entry)
              const unitLabel = taskUsageUnitLabel(
                entry,
                i18n.language,
                unitLabelKey ? t(unitLabelKey) : tokenUnitLabel
              )
              let label: ReactNode = null
              if (entry.labelKind !== 'schema') {
                label = t(entry.shortLabel)
              } else {
                label = taskPriceLabel(
                  entry.description,
                  entry.shortLabel,
                  i18n.language
                )
              }
              return (
                <div
                  key={entry.key}
                  className={cn(
                    'flex min-w-0 flex-col gap-1',
                    dynamicSummary.isTaskUsage && 'col-span-full'
                  )}
                >
                  {label && (
                    <span className='text-muted-foreground text-xs break-words whitespace-normal'>
                      {label}
                    </span>
                  )}
                  <span className='flex flex-wrap items-baseline gap-x-1 font-mono text-sm font-semibold tabular-nums'>
                    <span>{entry.formattedRange ?? entry.formatted}</span>
                    <span className='text-muted-foreground text-xs font-normal whitespace-nowrap'>
                      {' '}
                      / {unitLabel}
                    </span>
                  </span>
                </div>
              )
            })}
          {dynamicSummary.isTimePricing && (
            <span className='text-muted-foreground col-span-full text-xs'>
              {t('Current period price')}
            </span>
          )}
          {dynamicSummary.isMixedBilling && (
            <span className='text-muted-foreground col-span-full text-xs'>
              {t('Token or per-call pricing')}
            </span>
          )}
          {cardExamplePrice && (
            <span className='text-muted-foreground col-span-full text-xs break-words'>
              {cardExamplePrice.label} ≈ {cardExamplePrice.formatted}
            </span>
          )}
          {dynamicSummary.isTaskUsage &&
            dynamicSummary.tierCount > 1 &&
            dynamicSummary.tier?.label &&
            !dynamicSummary.primaryEntries.some(
              (entry) => entry.formattedRange
            ) && (
              <span className='text-muted-foreground col-span-full text-xs break-words'>
                ({dynamicSummary.tier.label})
              </span>
            )}
        </>
      )
    } else {
      priceSummary = (
        <span className='text-muted-foreground col-span-full'>
          {dynamicSummary.hasUnconfiguredProviders
            ? t('Usage-based billing · price not configured')
            : t('Dynamic Pricing')}
        </span>
      )
    }
  } else if (isUnconfiguredTaskUsage) {
    priceSummary = (
      <span className='text-muted-foreground col-span-full'>
        {t('Usage-based billing · price not configured')}
      </span>
    )
  } else if (isTokenBased) {
    const prices: { type: PriceType; label: string }[] = [
      { type: 'input', label: t('Input') },
      { type: 'output', label: t('Output') },
      ...(model.cache_ratio != null
        ? [{ type: 'cache' as const, label: t('Cached') }]
        : []),
    ]
    priceSummary = prices.map((price) => (
      <div key={price.type} className='flex min-w-0 flex-col gap-1'>
        <span className='text-muted-foreground block text-xs whitespace-normal break-words'>{price.label}</span>
        <span className='font-mono text-sm font-semibold tabular-nums'>
          {formatPrice(
            model,
            price.type,
            tokenUnit,
            showRechargePrice,
            priceRate,
            usdExchangeRate,
            props.selectedGroup
          )}
          <span className='text-muted-foreground text-xs font-normal'>
            {' '}
            / {tokenUnitLabel}
          </span>
        </span>
      </div>
    ))
  } else {
    priceSummary = (
      <div className='col-span-full flex min-w-0 flex-col gap-1'>
        <span className='font-mono text-sm font-semibold tabular-nums'>
          {formatRequestPrice(
            model,
            showRechargePrice,
            priceRate,
            usdExchangeRate,
            props.selectedGroup
          )}
          <span className='text-muted-foreground text-xs font-normal'>
            {' '}
            / {t('request')}
          </span>
        </span>
      </div>
    )
  }

  return (
    <Card className='cosmic-card hover:ring-foreground/20 h-full min-w-0 gap-3 transition-all duration-200 hover:-translate-y-0.5'>
      <CardHeader className='flex flex-row items-start gap-3'>
        <div
          aria-hidden
          className='cosmic-icon-halo flex size-10 shrink-0 items-center justify-center rounded-xl'
        >
          {modelIcon || (
            <span className='text-muted-foreground text-sm font-bold'>
              {initial}
            </span>
          )}
        </div>
        <div className='min-w-0 flex-1'>
          <h3
            className='font-mono text-[15px] leading-snug font-semibold [overflow-wrap:anywhere]'
            title={props.model.model_name}
          >
            {xjRealName}
          </h3>
          {xjIsCode && (
            <p className='text-muted-foreground/60 mt-1 font-mono text-[10px] break-all'>
              {props.model.model_name}
            </p>
          )}
          {props.model.vendor_name && (
            <p
              className='text-muted-foreground mt-1 text-xs break-words'
              title={props.model.vendor_name}
            >
              {props.model.vendor_name}
            </p>
          )}
          <span
            className={cn(
              'mt-1 inline-flex w-fit items-center rounded-full border px-1.5 py-0.5 text-[10px] font-medium',
              isFree
                ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400'
                : 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-400'
            )}
          >
            {isFree ? t('Free Model') : t('Paid Model')}
          </span>
        </div>
        <CopyButton
          value={props.model.model_name}
          tooltip={t('Copy model name')}
          className='size-7'
          iconClassName='size-3.5'
        />
      </CardHeader>
      <CardContent className='flex flex-1 flex-col gap-3'>
        <div className='flex min-w-0 flex-col gap-1.5'>
          <p className='text-muted-foreground line-clamp-2 text-[13px] leading-5 break-words'>
            {props.model.description || t('No description available.')}
          </p>
          {tags.length > 0 && (
            <div
              role='group'
              aria-label={t('Tags')}
              className='text-muted-foreground flex min-w-0 items-baseline gap-1.5 text-xs'
            >
              <span className='shrink-0'>{t('Tags')}</span>
              <span className='break-words' title={tags.join(', ')}>
                {tags.slice(0, 2).join(', ')}
              </span>
              {tags.length > 2 && (
                <span className='shrink-0' title={tags.slice(2).join(', ')}>
                  +{tags.length - 2}
                </span>
              )}
            </div>
          )}
        </div>
        <div
          role='group'
          aria-label={t('Pricing')}
          className='mt-auto flex min-w-0 flex-col gap-1.5'
        >
          {!isFree && (
            <ModelBillingModeBadge model={props.model} appearance='caption' />
          )}
          {dynamicSummary?.providerCount && (
            <span className='text-muted-foreground text-xs break-words'>
              {t('{{count}} providers', {
                count: dynamicSummary.providerCount,
              })}
              {dynamicSummary.hasUnconfiguredProviders &&
                ` · ${t('Not configured for some providers')}`}
            </span>
          )}
          <div className='grid grid-cols-[repeat(auto-fit,minmax(88px,1fr))] gap-x-3 gap-y-2'>
            {priceSummary}
          </div>
          {isFree ? (
            <span className='text-emerald-700 dark:text-emerald-400 text-xs font-medium'>
              免费（每日限次，不按 token 计费）
            </span>
          ) : tokenCost ? (
            <div className='text-muted-foreground space-y-1 text-xs'>
              <div className='flex flex-wrap items-baseline gap-x-2 gap-y-0.5'>
                <span>
                  1亿输入{' '}
                  <span className='text-foreground font-mono font-semibold'>
                    {formatCny(tokenCost.input100M)}
                  </span>
                </span>
                <span className='text-muted-foreground/40'>·</span>
                <span>
                  1亿输出{' '}
                  <span className='text-foreground font-mono font-semibold'>
                    {formatCny(tokenCost.output100M)}
                  </span>
                </span>
                <span className='text-muted-foreground/40'>·</span>
                <span title='按 90% 输入、10% 输出，并套用本模型近30天实测缓存命中率'>
                  1亿典型（90/10，{cacheLabel}）{' '}
                  <span className='text-foreground font-mono font-semibold'>
                    {formatCny(getTypical100M(tokenCost, observedHit))}
                  </span>
                </span>
                {tokenCost.cachePerM != null ? (
                  <>
                    <span className='text-muted-foreground/40'>·</span>
                    <span title='缓存读取单价；命中缓存的部分按此价计费'>
                      缓存 <span className='text-foreground font-mono font-semibold'>{formatCny(tokenCost.cachePerM)}</span>/M
                    </span>
                  </>
                ) : null}
              </div>
              <div className='text-[10px] leading-4'>
                按「{displayGroupLabel}」的真实分组价估算
                {tokenCost.cachePerM != null
                  ? `；${cacheLabel}，命中缓存按 ${formatCny(tokenCost.cachePerM)}/M 计`
                  : '；该模型无缓存价，按输入价计'}
                。长上下文阶梯价、工具调用等另计。
              </div>
              {tokenCostSummary.costs.length > 1 && (
                <details className='pt-0.5'>
                  <summary className='text-primary cursor-pointer text-[10px]'>
                    查看全部 {tokenCostSummary.costs.length} 个分组价
                  </summary>
                  <div className='mt-1 space-y-1'>
                    {tokenCostSummary.costs.map((item) => (
                      <div
                        key={item.group}
                        className={cn(
                          'flex flex-wrap items-baseline justify-between gap-x-2 gap-y-0.5 rounded border px-1.5 py-1',
                          item.group === tokenCost.group
                            ? 'border-primary/30 bg-primary/5'
                            : 'border-border/50'
                        )}
                      >
                        <span className='text-[10px]'>
                          {groupLabel(item.group)}
                        </span>
                        <span className='font-mono text-[10px]'>
                          输入 {formatCny(item.inputPerM)}/M · 输出{' '}
                          {formatCny(item.outputPerM)}/M
                          {item.cachePerM != null
                            ? ` · 缓存 ${formatCny(item.cachePerM)}/M`
                            : ''}
                        </span>
                      </div>
                    ))}
                  </div>
                </details>
              )}
            </div>
          ) : null}
          {officialPrice ? (
            <span className='text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-xs whitespace-normal break-words'>
              <span title={OFFICIAL_PRICE_SOURCE + ' · ' + OFFICIAL_PRICE_AS_OF + ' 核对'}>
                官方原价 <span className='font-mono'>{officialPrice}</span>
                <span className='ml-1 text-[10px] opacity-60'>（{OFFICIAL_PRICE_AS_OF} 核对）</span>
              </span>
              {officialDiscount &&
              Number.isFinite(officialDiscount.inputPct) &&
              officialDiscount.inputPct > 0 &&
              officialDiscount.inputPct < 999 ? (
                <span className='rounded-full border border-emerald-500/30 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 dark:text-emerald-400'>
                  输入约官方 {formatPercent(officialDiscount.inputPct)} · 输出约官方{' '}
                  {formatPercent(officialDiscount.outputPct)}
                </span>
              ) : null}
            </span>
          ) : (props.model.model_ratio > 0 || (props.model.model_price && props.model.model_price > 0)) ? (
            <span className='text-muted-foreground block text-xs whitespace-normal break-words'>
              {props.model.model_price && props.model.model_price > 0 ? '图片模型按次计价，不参与 token 折扣对比' : '官方价：未公开 / 需询价，不参与折扣对比'}
            </span>
          ) : null}
        </div>
        {(groups.length > 0 || endpoints.length > 0) && (
          <dl
            className={cn(
              'grid min-w-0 grid-cols-2 gap-3 text-xs',
              (groups.length === 0 || endpoints.length === 0) && 'grid-cols-1'
            )}
          >
            {groups.length > 0 && (
              <div className='flex min-w-0 items-baseline gap-1.5'>
                <dt className='text-muted-foreground shrink-0'>
                  {i18n.language?.startsWith('en') ? 'Billing' : '计费'}
                </dt>
                <dd className='min-w-0 break-words'>
                  {isFreeModel(props.model)
                    ? i18n.language?.startsWith('en') ? 'Free' : '免费'
                    : props.model.model_price && props.model.model_price > 0
                      ? i18n.language?.startsWith('en') ? 'Per request' : '按次'
                      : i18n.language?.startsWith('en') ? 'Pay as you go' : '按量'}
                </dd>
              </div>
            )}
            {endpoints.length > 0 && (
              <div className='flex min-w-0 items-baseline gap-1.5'>
                <dt className='text-muted-foreground shrink-0'>
                  {t('Endpoints')}
                </dt>
                <dd className='flex min-w-0 items-baseline gap-1'>
                  <span className='break-words' title={endpoints.join(', ')}>
                    {endpoints.slice(0, 2).join(', ')}
                  </span>
                  {endpoints.length > 2 && (
                    <span
                      className='text-muted-foreground shrink-0'
                      title={endpoints.slice(2).join(', ')}
                    >
                      +{endpoints.length - 2}
                    </span>
                  )}
                </dd>
              </div>
            )}
          </dl>
        )}
      </CardContent>
      <CardFooter className='mt-auto border-0 bg-transparent pt-0'>
        <ModelPerfBadge
          probe={props.probe}
          perf={props.perf}
          className='border-border/60 border-t pt-2'
        >
          <Button
            variant='ghost'
            size='sm'
            onClick={() => props.onClick(props.model.model_name || '')}
          >
            {t('Details')}
            <ChevronRight aria-hidden className='size-3.5' />
          </Button>
        </ModelPerfBadge>
      </CardFooter>
    </Card>
  )
})
