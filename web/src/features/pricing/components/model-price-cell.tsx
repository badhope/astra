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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'

import { getCurrencyLabel } from '@/lib/currency'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { DEFAULT_TOKEN_UNIT } from '../constants'
import { useBillingTime } from '../hooks/use-billing-time'
import {
  getDynamicDisplayGroupRatio,
  getDynamicPriceUnitLabelKey,
  getDynamicPricingSummary,
  isUnconfiguredTaskUsageModel,
} from '../lib/dynamic-price'
import { isTokenBasedModel } from '../lib/model-helpers'
import { withBasePricing } from '../lib/plugin-pricing'
import { getOfficialPrice, OFFICIAL_PRICE_AS_OF, OFFICIAL_PRICE_SOURCE } from '../lib/official-price'
import { formatPercent, getOfficialDiscount } from '../lib/official-discount'
import { formatCny, getTokenCostSummary, getTypical100M } from '../lib/token-cost'
import { formatPrice, formatRequestPrice } from '../lib/price'
import { fetchCacheProbe, resolveCacheHits } from '../lib/cache-probe'
import { taskUsageUnitLabel } from '../lib/task-price-display'
import type { PricingModel, TokenUnit } from '../types'

export type ModelPriceCellOptions = {
  tokenUnit?: TokenUnit
  priceRate?: number
  usdExchangeRate?: number
  showRechargePrice?: boolean
  selectedGroup?: string
  /** Condensed layout for the pricing table: price lines + discount only. */
  compact?: boolean
}

export function ModelPriceCell(props: {
  model: PricingModel
  options?: ModelPriceCellOptions
  showExpression?: boolean
}) {
  const { t, i18n } = useTranslation()
  const model = useMemo(() => withBasePricing(props.model), [props.model])
  const cacheProbeQuery = useQuery({
    queryKey: ['cache-probe-map'],
    queryFn: fetchCacheProbe,
    staleTime: 30 * 1000,
    refetchInterval: 30 * 1000,
    retry: false,
  })
  const cacheHits = resolveCacheHits(
    model.model_name || '',
    cacheProbeQuery.data,
    model.cache_hit_rate
  )
  const realCacheText = cacheHits.real
    ? `${cacheHits.real.low ? '! ' : ''}${cacheHits.real.pct}%`
    : '—'
  const probeCacheText = cacheHits.probe
    ? `${cacheHits.probe.low ? '! ' : ''}${cacheHits.probe.pct != null ? `${cacheHits.probe.pct}%` : '低缓存'}`
    : '—'
  const officialPrice = getOfficialPrice(model.model_name)
  const currency = useSystemConfigStore((state) => state.config.currency)
  const currencyLabel =
    currency.quotaDisplayType === 'TOKENS' ? 'USD' : getCurrencyLabel()
  const options = props.options ?? {}
  const tokenUnit = options.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const tokenUnitLabel = tokenUnit === 'K' ? '1K' : '1M'
  const billingTime = useBillingTime(model.billing_expr)
  const dynamic = useMemo(
    () =>
      getDynamicPricingSummary(model, {
        priceRate: options.priceRate,
        usdExchangeRate: options.usdExchangeRate,
        showRechargePrice: options.showRechargePrice,
        now: billingTime === undefined ? undefined : new Date(billingTime),
        tokenUnit,
        showCurrencySymbol: false,
        groupRatioMultiplier: getDynamicDisplayGroupRatio(
          model,
          options.selectedGroup
        ),
      }),
    // Currency is read indirectly by the price formatter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [
      model,
      tokenUnit,
      options.priceRate,
      options.usdExchangeRate,
      options.showRechargePrice,
      options.selectedGroup,
      billingTime,
      currency,
    ]
  )
  let metrics: Array<{ label: string; value: string }>
  const tokenCostSummary = getTokenCostSummary(
    model,
    model.group_ratio || {},
    options.selectedGroup,
    options.usdExchangeRate ?? 7.3
  )
  const officialDiscount = getOfficialDiscount(
    model,
    options.usdExchangeRate ?? 7.3,
    model.group_ratio,
    options.selectedGroup
  )
  const providerCaption = dynamic?.providerCount
    ? t('{{count}} providers', { count: dynamic.providerCount })
    : ''
  const unconfiguredCaption = dynamic?.hasUnconfiguredProviders
    ? t('Not configured for some providers')
    : ''
  let caption = t('{{currency}} / {{unit}} tokens', {
    currency: currencyLabel,
    unit: tokenUnitLabel,
  })

  if (dynamic) {
    if (dynamic.isSpecialExpression) {
      return (
        <span className='block max-w-full min-w-0'>
          <span className='text-muted-foreground block break-words text-sm'>
            {t('Special billing expression')}
          </span>
          {providerCaption && (
            <span className='text-muted-foreground block text-xs whitespace-normal break-words'>
              {[providerCaption, unconfiguredCaption]
                .filter(Boolean)
                .join(' · ')}
            </span>
          )}
          {props.showExpression !== false && (
            <code className='text-muted-foreground mt-1 block max-h-24 overflow-auto text-xs break-all whitespace-normal'>
              {dynamic.rawExpression}
            </code>
          )}
        </span>
      )
    }
    const hasRequestPrice = dynamic.primaryEntries.some(
      (entry) => entry.unit === 'request' || entry.unit === 'image'
    )
    metrics = dynamic.primaryEntries
      .slice(0, hasRequestPrice ? 3 : 2)
      .map((entry) => {
        const unit = getDynamicPriceUnitLabelKey(entry)
        const unitLabel = taskUsageUnitLabel(
          entry,
          i18n.language,
          unit ? t(unit) : ''
        )
        let suffix = unitLabel ? `/${unitLabel}` : ''
        if (hasRequestPrice && entry.unit === 'token') {
          suffix = `/${t('{{unit}} tokens', { unit: tokenUnitLabel })}`
        }
        return {
          label:
            entry.labelKind === 'schema'
              ? entry.shortLabel
              : t(entry.shortLabel),
          value: `${entry.formattedRange ?? entry.formatted}${suffix}`,
        }
      })
    if (metrics.length === 0) {
      return (
        <span className='text-muted-foreground text-sm'>
          {dynamic.hasUnconfiguredProviders
            ? t('Not configured')
            : t('Dynamic Pricing')}
          {providerCaption && (
            <span className='block text-xs'>
              {[providerCaption, unconfiguredCaption]
                .filter(Boolean)
                .join(' · ')}
            </span>
          )}
        </span>
      )
    }
    if (dynamic.isTaskUsage || hasRequestPrice) caption = currencyLabel
    if (dynamic.isTimePricing) caption += ` · ${t('Current period price')}`
    if (dynamic.isMixedBilling) {
      caption += ` · ${t('Token or per-call pricing')}`
    }
    if (providerCaption) caption += ` · ${providerCaption}`
    if (unconfiguredCaption) caption += ` · ${unconfiguredCaption}`
    if (dynamic.tierCount > 1) {
      caption += ` · ${t('{{count}} tiers', { count: dynamic.tierCount })}`
    }
  } else {
    if (isUnconfiguredTaskUsageModel(model)) {
      return (
        <span className='text-muted-foreground text-sm'>
          {t('Not configured')}
        </span>
      )
    }
    const tokenBased = isTokenBasedModel(model)
    if (!Number.isFinite(tokenBased ? model.model_ratio : model.model_price)) {
      return (
        <span className='text-muted-foreground text-sm'>
          {t('Unset price')}
        </span>
      )
    }
    if (tokenBased) {
      metrics = [
        {
          label: t('Input'),
          value: formatPrice(
            model,
            'input',
            tokenUnit,
            options.showRechargePrice,
            options.priceRate,
            options.usdExchangeRate,
            options.selectedGroup,
            false
          ),
        },
        {
          label: t('Output'),
          value: formatPrice(
            model,
            'output',
            tokenUnit,
            options.showRechargePrice,
            options.priceRate,
            options.usdExchangeRate,
            options.selectedGroup,
            false
          ),
        },
      ]
    } else {
      metrics = [
        {
          label: t('Per-request'),
          value: formatRequestPrice(
            model,
            options.showRechargePrice,
            options.priceRate,
            options.usdExchangeRate,
            options.selectedGroup,
            false
          ),
        },
      ]
      caption = `${currencyLabel} / ${t('request')}`
    }
  }
  if (options.compact) {
    const compactDiscount =
      officialDiscount &&
      Number.isFinite(officialDiscount.inputPct) &&
      officialDiscount.inputPct > 0 &&
      officialDiscount.inputPct < 999
        ? formatPercent(officialDiscount.inputPct)
        : null
    return (
      <span className='block min-w-0 space-y-0.5'>
        {metrics.map((metric) => (
          <span
            key={metric.label}
            className='flex items-baseline gap-1.5 text-sm'
          >
            <span className='text-muted-foreground shrink-0 text-xs'>
              {metric.label}
            </span>
            <span className='min-w-0 font-mono break-words tabular-nums'>
              {metric.value}
            </span>
          </span>
        ))}
        {compactDiscount ? (
          <span className='text-muted-foreground block text-xs'>
            约官方 {compactDiscount}
          </span>
        ) : null}
      </span>
    )
  }

  return (
    <span className='block w-full max-w-full min-w-0 space-y-1.5'>
      <span
        className={metrics.length > 1 ? 'grid grid-cols-2 gap-x-4' : 'grid'}
      >
        {metrics.map((metric) => (
          <span
            key={metric.label}
            className='flex min-w-0 flex-col items-start gap-y-0.5 sm:flex-row sm:flex-wrap sm:items-baseline sm:gap-x-1.5'
          >
            <span
              className='text-muted-foreground min-w-0 break-words text-xs font-normal'
              title={metric.label}
            >
              {metric.label}
            </span>
            <span
              className='min-w-0 font-mono text-sm break-words whitespace-normal tabular-nums'
              title={metric.value}
            >
              {metric.value}
            </span>
          </span>
        ))}
      </span>
      {officialPrice ? (
        <span className='text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-xs whitespace-normal break-words'>
          <span title={`${OFFICIAL_PRICE_SOURCE  } · ${  OFFICIAL_PRICE_AS_OF  } 核对`}>官方原价 <span className='font-mono'>{officialPrice}</span></span> <span className='text-[10px] opacity-60'>（{OFFICIAL_PRICE_AS_OF} 核对）</span>
          <span className='flex flex-wrap items-center gap-1.5'>
            {officialDiscount &&
            Number.isFinite(officialDiscount.inputPct) &&
            officialDiscount.inputPct > 0 &&
            officialDiscount.inputPct < 999 ? (
              <span className='rounded-full border border-emerald-500/30 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 dark:text-emerald-400'>
                输入约官方 {formatPercent(officialDiscount.inputPct)} · 输出约官方{' '}
                {formatPercent(officialDiscount.outputPct)}
              </span>
            ) : null}
            {tokenCostSummary.cost ? (
              <span className='text-muted-foreground text-[10px]'>
                1亿典型 {formatCny(getTypical100M(tokenCostSummary.cost, model.cache_hit_rate))}
                （90/10，近30天真实缓存 {realCacheText} · 探针 {probeCacheText}）
                · 纯输入 {formatCny(tokenCostSummary.cost.input100M)} · 纯输出{' '}
                {formatCny(tokenCostSummary.cost.output100M)}
                {tokenCostSummary.costs.length > 1
                  ? `（按${tokenCostSummary.group ? ` ${tokenCostSummary.group} ` : '最低价'}分组）`
                  : ''}
              </span>
            ) : null}
          </span>
        </span>
      ) : (model.model_ratio > 0 || (model.model_price && model.model_price > 0)) ? (
        <span className='text-muted-foreground block text-xs whitespace-normal break-words'>
          {model.model_price && model.model_price > 0 ? '图片模型按次计价，不参与 token 折扣对比' : '官方价：未公开 / 需询价，不参与折扣对比'}
        </span>
      ) : null}
      <span
        className='text-muted-foreground block text-xs font-normal break-words whitespace-normal'
        title={caption}
      >
        {caption}
      </span>
    </span>
  )
}
