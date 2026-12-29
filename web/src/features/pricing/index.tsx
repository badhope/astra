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
import { ChevronDown, ChevronUp } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { PublicLayout } from '@/components/layout/components/public-layout'
import { ContributePanel, PointsCheckinQuick } from '@/features/site-pages/contribute-panel'
import { FreeStats } from '@/features/site-pages/free-stats'
import { PageTransition } from '@/components/page-transition'

import { EmptyState } from './components/empty-state'
import { LoadingSkeleton } from './components/loading-skeleton'
import { ModelCardGrid } from './components/model-card-grid'
import { PricingSidebar } from './components/pricing-sidebar'
import { PricingTable } from './components/pricing-table'
import { PricingToolbar } from './components/pricing-toolbar'
import { SearchBar } from './components/search-bar'

// Keep VChart / CodeMirror out of the initial /models payload; these chunks load on demand.
const RankingsBoard = lazy(() =>
  import('@/features/rankings').then((m) => ({ default: m.RankingsBoard }))
)
const ModelDetailsDrawer = lazy(() =>
  import('./components/model-details').then((m) => ({
    default: m.ModelDetailsDrawer,
  }))
)
import { COST_TYPES, EXCLUDED_GROUPS, FILTER_ALL, SORT_OPTIONS, VIEW_MODES } from './constants'
import { useFilters } from './hooks/use-filters'
import { usePricingData } from './hooks/use-pricing-data'
import { isFreeModel } from './lib/filters'
import { groupLabel } from './lib/group-meta'
import { formatCny, getTokenCostSummary, getTypical100M } from './lib/token-cost'
import { fetchTiers } from './lib/tiers'
import { fetchCacheProbe, resolveCacheHits } from './lib/cache-probe'

export function Pricing() {
  const { t, i18n } = useTranslation()
  const [selectedModelName, setSelectedModelName] = useState<string | null>(
    null
  )
  const [freePanelOpen, setFreePanelOpen] = useState(false)
  const [fromAccess, setFromAccess] = useState(false)
  const [boardMode] = useState(
    () => typeof window !== 'undefined' && new URLSearchParams(window.location.search).get('board') === 'speed'
  )

  useEffect(() => {
    if (typeof window === 'undefined') return
    if (new URLSearchParams(window.location.search).get('from') === 'access') setFromAccess(true)
  }, [])

  const {
    models,
    vendors,
    groupRatio,
    usableGroup,
    endpointMap,
    autoGroups,
    modelOrder,
    isLoading,
    priceRate,
    usdExchangeRate,
  } = usePricingData()

  const tiersQuery = useQuery({
    queryKey: ['pricing-tiers'],
    queryFn: fetchTiers,
    staleTime: 5 * 60 * 1000,
    retry: false,
  })

  const cacheProbeQuery = useQuery({
    queryKey: ['pricing-cache-probe'],
    queryFn: fetchCacheProbe,
    staleTime: 30 * 1000,
    retry: false,
  })

  const {
    searchInput,
    sortBy,
    vendorFilter,
    groupFilter,
    costTypeFilter,
    quotaTypeFilter,
    endpointTypeFilter,
    tagFilter,
    tokenUnit,
    viewMode,
    showRechargePrice,
    setSearchInput,
    setSortBy,
    setVendorFilter,
    setGroupFilter,
    setCostTypeFilter,
    setQuotaTypeFilter,
    setEndpointTypeFilter,
    setTagFilter,
    setTokenUnit,
    setViewMode,
    setShowRechargePrice,
    filteredModels,
    hasActiveFilters,
    activeFilterCount,
    availableTags,
    clearFilters,
    clearSearch,
  } = useFilters(models || [], modelOrder)

  const handleModelClick = useCallback((modelName: string) => {
    setSelectedModelName(modelName)
  }, [])

  const selectedModel = useMemo(
    () =>
      selectedModelName
        ? (models || []).find(
            (model) => model.model_name === selectedModelName
          ) || null
        : null,
    [models, selectedModelName]
  )

  const tierStats = tiersQuery.data?.stats
  const totalModels = tierStats?.models ?? models?.length ?? 0
  const freeCountFallback = useMemo(
    () => (models || []).filter(isFreeModel).length,
    [models]
  )
  const freeCount = tierStats?.free_models ?? freeCountFallback
  const paidCount = tierStats?.paid_models ?? Math.max(totalModels - freeCount, 0)

  const priceExample = useMemo(() => {
    const preferred =
      (models || []).find(
        (model) => model.model_name === 'gpt-6.3-astra-CO'
      ) ||
      (models || []).find(
        (model) => model.model_name === 'gpt-6.3-astra-AS'
      )
    const model =
      preferred ||
      (models || []).find(
        (item) =>
          (item.model_ratio || 0) > 0 &&
          (item.enable_groups || []).some(
            (group) => group !== 'free' && group !== 'internal'
          )
      )
    if (!model) return null
    const summary = getTokenCostSummary(
      model,
      groupRatio,
      undefined,
      usdExchangeRate
    )
    if (!summary?.cost) return null
    const hits = resolveCacheHits(
      model.model_name || '',
      cacheProbeQuery.data,
      model.cache_hit_rate
    )
    const hit = hits.primary
    return {
      name: model.model_name,
      group: groupLabel(summary.group ?? ''),
      cost: summary.cost,
      hitRate: hit?.pct != null ? hit.pct / 100 : null,
      hitLow: hit?.low ?? false,
      hitSource: hit?.source ?? null,
      realPct: hits.real?.pct ?? null,
      realLow: hits.real?.low ?? false,
      probePct: hits.probe?.pct ?? null,
      probeLow: hits.probe?.low ?? false,
    }
  }, [models, groupRatio, usdExchangeRate, cacheProbeQuery.data])

  const handleCostTab = useCallback(
    (value: string) => {
      setCostTypeFilter(value)
      if (value === COST_TYPES.FREE) setGroupFilter(FILTER_ALL)
      setSortBy(SORT_OPTIONS.RECOMMENDED)
    },
    [setCostTypeFilter, setGroupFilter, setSortBy]
  )

  const availableGroups = useMemo(
    () =>
      Object.keys(usableGroup || {}).filter(
        (g) => !EXCLUDED_GROUPS.includes(g)
      ),
    [usableGroup]
  )

  const handleClearAll = useCallback(() => {
    clearFilters()
    clearSearch()
  }, [clearFilters, clearSearch])

  const renderPricingContent = () => {
    if (filteredModels.length === 0) {
      return (
        <EmptyState
          searchQuery={searchInput}
          hasActiveFilters={hasActiveFilters}
          onClearFilters={handleClearAll}
        />
      )
    }

    if (viewMode === VIEW_MODES.CARD) {
      return (
        <ModelCardGrid
          models={filteredModels}
          onModelClick={handleModelClick}
          priceRate={priceRate}
          usdExchangeRate={usdExchangeRate}
          tokenUnit={tokenUnit}
          showRechargePrice={showRechargePrice}
          selectedGroup={groupFilter}
          sortByStatus={costTypeFilter === COST_TYPES.FREE}
        />
      )
    }

    return (
      <PricingTable
        models={filteredModels}
        priceRate={priceRate}
        usdExchangeRate={usdExchangeRate}
        tokenUnit={tokenUnit}
        showRechargePrice={showRechargePrice}
        selectedGroup={groupFilter}
        onModelClick={handleModelClick}
      />
    )
  }

  if (isLoading) {
    return (
      <PublicLayout showMainContainer={false}>
        <div className='astra-v-models-page mx-auto w-full max-w-[1360px] px-4 pb-12 pt-4 sm:px-6 sm:pt-5 xl:px-7'>
          <LoadingSkeleton viewMode={viewMode} />
        </div>
      </PublicLayout>
    )
  }

  if (boardMode) {
    return (
      <PublicLayout showMainContainer={false}>
        <PageTransition className='astra-v-models-page relative mx-auto w-full max-w-[1360px] px-4 pb-12 pt-4 sm:px-6 sm:pt-5 xl:px-7'>
          <header className='astra-v-page-head'>
            <div>
              <h1>模型广场</h1>
              <p>速度榜 · 按真实成功请求的实测输出速度排行，含价格与性价比榜</p>
            </div>
          </header>
          <div className='astra-v-filter-row mb-4 flex flex-nowrap items-center gap-2 overflow-x-auto pb-1 [scrollbar-width:none] sm:flex-wrap sm:overflow-visible'>
            <a href='/models' className='astra-pill-tab'>← 全部模型</a>
            <a href='/models?board=speed' data-active='true' className='astra-pill-tab'>速度榜</a>
          </div>
          <Suspense fallback={<LoadingSkeleton viewMode='card' />}>
            <RankingsBoard />
          </Suspense>
        </PageTransition>
      </PublicLayout>
    )
  }

  return (
    <PublicLayout showMainContainer={false}>
      <div className='relative'>
        <PageTransition className='astra-v-models-page relative mx-auto w-full max-w-[1360px] px-4 pb-12 pt-4 sm:px-6 sm:pt-5 xl:px-7'>
          {fromAccess && (
            <div className='x6-from-access'>
              <span>
                从接入中心过来的：挑好模型后复制<b>完整模型名</b>（别删后缀），回到接入中心填进「示例模型」，示例代码会自动换成它。
              </span>
              <div className='x6-from-access-actions'>
                <a href='/developer' className='x6-primary-btn'>回到接入中心</a>
                <button type='button' className='x6-next-step-dismiss' onClick={() => setFromAccess(false)}>知道了</button>
              </div>
            </div>
          )}

          <header className='astra-v-page-head astra-v-models-head'>
            <div>
              <div className='astra-v-models-eyebrow'>MODEL ATLAS · 实时价格与速度</div>
              <h1>{i18n.language?.startsWith('en') ? 'Model Atlas' : '模型广场'}</h1>
              <p className='astra-v-models-lead'>
                把同一条模型的不同线路摆在一起：输入 / 输出价、缓存命中率与实测速度一眼看清，再决定用哪条。
              </p>
            </div>
            <div className='astra-v-models-stats' aria-label='模型数量概览'>
              <div className='astra-v-models-stat'><b>{totalModels}</b><span>个模型</span></div>
              <div className='astra-v-models-stat'><b>{freeCount}</b><span>免费模型</span></div>
              <div className='astra-v-models-stat'><b>{tierStats?.lines ?? models?.length ?? 0}</b><span>条线路</span></div>
            </div>
          </header>
          <div className='mb-4'>
            <SearchBar
              value={searchInput}
              onChange={setSearchInput}
              onClear={clearSearch}
              placeholder={t('Search model name, provider, endpoint, or tag...')}
              className='astra-v-models-search w-full'
            />
          </div>

          <div className='astra-v-filter-row mb-3 flex flex-wrap items-center gap-2 pb-1'>
            {[
              { value: COST_TYPES.ALL, label: t('All Models'), count: totalModels },
              { value: COST_TYPES.FREE, label: t('Free Models'), count: freeCount },
              { value: COST_TYPES.PAID, label: t('Paid Models'), count: paidCount },
            ].map((tab) => {
              const active =
                costTypeFilter === tab.value &&
                !(tab.value === COST_TYPES.PAID && sortBy === SORT_OPTIONS.INPUT_PRICE_LOW)
              return (
                <button
                  key={tab.value}
                  type='button'
                  onClick={() => handleCostTab(tab.value)}
                  data-active={active}
                  className='astra-pill-tab'
                >
                  {tab.label}
                  <span className='astra-pill-count'>{tab.count}</span>
                </button>
              )
            })}
            <button
              type='button'
              onClick={() => {
                setCostTypeFilter(COST_TYPES.PAID)
                setSortBy(SORT_OPTIONS.INPUT_PRICE_LOW)
              }}
              data-active={
                costTypeFilter === COST_TYPES.PAID &&
                sortBy === SORT_OPTIONS.INPUT_PRICE_LOW
              }
              className='astra-pill-tab'
            >
              低价优先
            </button>
            <a href='/models?board=speed' className='astra-pill-tab astra-pill-tab-board'>
              速度榜
            </a>
          </div>

          <p className='text-muted-foreground mb-2 text-xs leading-5'>
            {sortBy === SORT_OPTIONS.INPUT_PRICE_LOW
              ? '按输入价从低到高；免费模型点「免费模型」查看。'
              : costTypeFilter === COST_TYPES.FREE
                ? '免费池共享上游额度，优先选最近有成功记录的线路。'
                : '免费模型每日限次；付费模型按实际用量从余额扣费；1亿 token 是累计用量，不是单次上下文。'}
          </p>

          {costTypeFilter === COST_TYPES.FREE && (
            <div className='border-border/60 bg-card/60 mb-2.5 rounded-2xl border px-3 py-2.5 text-[11px] leading-5 backdrop-blur-sm'>
              <div className='flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
                <p className='text-muted-foreground min-w-0 flex-1'>
                  免费模型不扣余额：游客每 IP 每天 20 条，登录用户每天所有免费模型合计 20 条免费（单个模型全站共享 200 条/天）；超出后可用积分继续调用（1 积分/次），每日签到 +5 积分。免费池来自公开免费额度与用户共建 Key，存在全站总量上限，高峰期可能提前用完。
                </p>
                <div className='flex flex-wrap items-center justify-start gap-2 sm:shrink-0 sm:justify-end'>
                  <PointsCheckinQuick />
                  <button
                    type='button'
                    onClick={() => setFreePanelOpen((v) => !v)}
                    className='cosmic-outline-btn inline-flex shrink-0 items-center gap-1 rounded-full border px-2.5 py-1 text-[11px] font-medium transition-colors hover:border-[#2563eb]/45'
                  >
                    {freePanelOpen ? '收起算力池' : '算力池 · 我的记录 · 提交免费 Key'}
                    {freePanelOpen ? <ChevronUp className='size-3' /> : <ChevronDown className='size-3' />}
                  </button>
                </div>
              </div>
              {freePanelOpen && (
                <div className='border-border/60 mt-3 space-y-3 border-t pt-3'>
                  <FreeStats />
                  <ContributePanel />
                </div>
              )}
            </div>
          )}

          <details className='border-border/60 bg-card/45 mb-2.5 rounded-2xl border px-3 py-2 text-[11px] leading-5 backdrop-blur-sm'>
            <summary className='text-muted-foreground flex min-h-8 cursor-pointer list-none items-center select-none'>
              价格口径 / 例子
            </summary>
            <p className='text-muted-foreground mt-1.5'>
              1亿主数字按 90% 输入、10% 输出，套用本模型近30天实测缓存命中率；纯输入/纯输出作为边界值。
              有缓存价的模型按缓存读取价计，没有样本的按 0% 保守算。点开模型可用计算器改输入、输出和缓存比例。
              官方价仅对照，不含长上下文阶梯价、工具调用、图片/音频 token。
            </p>
            {priceExample ? (
              <div className='border-border/60 bg-muted/30 mt-1.5 rounded-md border px-2.5 py-1.5'>
                <span className='text-foreground font-medium'>例子：</span>
                {priceExample.name} · {priceExample.group} → 1亿典型（90/10）{' '}
                <span className='font-mono'>
                  {formatCny(getTypical100M(priceExample.cost, priceExample.hitRate))}
                </span>{' '}
                · 纯输入{' '}
                <span className='font-mono'>
                  {formatCny(priceExample.cost.input100M)}
                </span>{' '}
                · 纯输出{' '}
                <span className='font-mono'>
                  {formatCny(priceExample.cost.output100M)}
                </span>{' '}
                · 近30天真实缓存{' '}
                {priceExample.realPct != null
                  ? `${priceExample.realLow ? '! ' : ''}${priceExample.realPct}%`
                  : '—'}{' '}
                · 探针{' '}
                {priceExample.probePct != null
                  ? `${priceExample.probeLow ? '! ' : ''}${priceExample.probePct}%`
                  : '—'}
                {priceExample.cost.cachePerM != null ? (
                  <>
                    {' '}
                    · 缓存{' '}
                    <span className='font-mono'>
                      {formatCny(priceExample.cost.cachePerM)}/M
                    </span>
                  </>
                ) : null}
              </div>
            ) : null}
          </details>

          <div className='grid gap-4 xl:grid-cols-[280px_minmax(0,1fr)]'>
            <PricingSidebar
              quotaTypeFilter={quotaTypeFilter}
              endpointTypeFilter={endpointTypeFilter}
              vendorFilter={vendorFilter}
              groupFilter={groupFilter}
              tagFilter={tagFilter}
              costTypeFilter={costTypeFilter}
              onQuotaTypeChange={setQuotaTypeFilter}
              onEndpointTypeChange={setEndpointTypeFilter}
              onVendorChange={setVendorFilter}
              onGroupChange={setGroupFilter}
              onTagChange={setTagFilter}
              vendors={vendors || []}
              groups={availableGroups}
              groupRatios={groupRatio}
              groupLabels={Object.fromEntries(
                availableGroups.map((g) => {
                  const meta: unknown = usableGroup?.[g]
                  const label =
                    typeof meta === 'string'
                      ? meta
                      : (meta as { desc?: string } | undefined)?.desc || g
                  return [g, label]
                })
              )}
              tags={availableTags}
              models={models || []}
              hasActiveFilters={hasActiveFilters}
              onClearFilters={clearFilters}
              className='astra-v-pricing-sidebar hidden self-start xl:block'
            />

            <main className='min-w-0 space-y-4'>
              <PricingToolbar
                filteredCount={filteredModels.length}
                totalCount={models?.length}
                sortBy={sortBy}
                onSortChange={setSortBy}
                tokenUnit={tokenUnit}
                onTokenUnitChange={setTokenUnit}
                showRechargePrice={showRechargePrice}
                onRechargePriceChange={setShowRechargePrice}
                viewMode={viewMode}
                onViewModeChange={setViewMode}
                quotaTypeFilter={quotaTypeFilter}
                endpointTypeFilter={endpointTypeFilter}
                vendorFilter={vendorFilter}
                groupFilter={groupFilter}
                tagFilter={tagFilter}
                costTypeFilter={costTypeFilter}
                onQuotaTypeChange={setQuotaTypeFilter}
                onEndpointTypeChange={setEndpointTypeFilter}
                onVendorChange={setVendorFilter}
                onGroupChange={setGroupFilter}
                onTagChange={setTagFilter}
                vendors={vendors || []}
                groups={availableGroups}
                groupRatios={groupRatio}
                groupLabels={Object.fromEntries(
                  availableGroups.map((g) => {
                    const meta: unknown = usableGroup?.[g]
                    const label =
                      typeof meta === 'string'
                        ? meta
                        : (meta as { desc?: string } | undefined)?.desc || g
                    return [g, label]
                  })
                )}
                tags={availableTags}
                models={models || []}
                hasActiveFilters={hasActiveFilters}
                activeFilterCount={activeFilterCount}
                onClearFilters={clearFilters}
              />

              {renderPricingContent()}
            </main>
          </div>

          {selectedModel && (
            <Suspense fallback={null}>
              <ModelDetailsDrawer
                open={Boolean(selectedModel)}
                onOpenChange={(open) => {
                  if (!open) setSelectedModelName(null)
                }}
                model={selectedModel}
                groupRatio={groupRatio || {}}
                usableGroup={usableGroup || {}}
                endpointMap={
                  (endpointMap as Record<
                    string,
                    { path?: string; method?: string }
                  >) || {}
                }
                autoGroups={autoGroups || []}
                priceRate={priceRate ?? 1}
                usdExchangeRate={usdExchangeRate ?? 1}
                tokenUnit={tokenUnit}
                showRechargePrice={showRechargePrice}
              />
            </Suspense>
          )}
        </PageTransition>
      </div>
    </PublicLayout>
  )
}
