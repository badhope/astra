import { FILTER_ALL } from '../constants'
import type { PricingModel } from '../types'

export type GroupTokenCost = {
  group: string
  inputPerM: number
  outputPerM: number
  cachePerM: number | null
  cacheWritePerM: number | null
  input100M: number
  output100M: number
  mixed50_100M: number
  mixed70_100M: number
}

export function getPaidGroups(
  model: PricingModel,
  groupRatio: Record<string, number>
): string[] {
  return (model.enable_groups || [])
    .filter((group) => group !== 'free' && group !== 'internal')
    .filter((group) => {
      const ratio = groupRatio?.[group]
      return typeof ratio === 'number' && Number.isFinite(ratio) && ratio > 0
    })
}

export function getCheapestPaidGroup(
  model: PricingModel,
  groupRatio: Record<string, number>
): string | null {
  const groups = getPaidGroups(model, groupRatio)
  if (!groups.length) return null
  return groups.sort((a, b) => groupRatio[a] - groupRatio[b])[0] || null
}

export function getDisplayGroup(
  model: PricingModel,
  groupRatio: Record<string, number>,
  selectedGroup?: string
): string | null {
  const groups = getPaidGroups(model, groupRatio)
  if (
    selectedGroup &&
    selectedGroup !== FILTER_ALL &&
    groups.includes(selectedGroup)
  ) {
    return selectedGroup
  }
  return getCheapestPaidGroup(model, groupRatio)
}

export function getGroupTokenCost(
  model: PricingModel,
  group: string,
  groupRatio: Record<string, number>,
  usdExchangeRate = 7.3
): GroupTokenCost | null {
  const ratio = Number(groupRatio?.[group])
  const modelRatio = Number(model.model_ratio)
  if (!Number.isFinite(ratio) || ratio <= 0) return null
  if (!Number.isFinite(modelRatio) || modelRatio <= 0) return null

  // 与后端结算口径一致：model_ratio * 2 得到 USD / 1M 输入 token，
  // 输出再乘 completion_ratio；缓存命中再乘 cache_ratio。
  const rate = Math.max(Number(usdExchangeRate) || 7.3, 0.001)
  const inputPerM = modelRatio * 2 * ratio * rate
  const completionRatio =
    Number.isFinite(Number(model.completion_ratio)) &&
    Number(model.completion_ratio) > 0
      ? Number(model.completion_ratio)
      : 1
  const outputPerM = inputPerM * completionRatio
  const cacheRatio = Number(model.cache_ratio)
  const cachePerM =
    model.cache_ratio != null && Number.isFinite(cacheRatio)
      ? inputPerM * cacheRatio
      : null
  const createCacheRatio = Number(model.create_cache_ratio)
  const cacheWritePerM =
    model.create_cache_ratio != null && Number.isFinite(createCacheRatio)
      ? inputPerM * createCacheRatio
      : null

  return {
    group,
    inputPerM,
    outputPerM,
    cachePerM,
    cacheWritePerM,
    input100M: inputPerM * 100,
    output100M: outputPerM * 100,
    mixed50_100M: (inputPerM + outputPerM) * 50,
    mixed70_100M: inputPerM * 70 + outputPerM * 30,
  }
}

export function getTokenCostSummary(
  model: PricingModel,
  groupRatio: Record<string, number>,
  selectedGroup?: string,
  usdExchangeRate = 7.3
): { group: string | null; cost: GroupTokenCost | null; costs: GroupTokenCost[] } {
  const groups = getPaidGroups(model, groupRatio)
  const costs = groups
    .map((group) =>
      getGroupTokenCost(model, group, groupRatio, usdExchangeRate)
    )
    .filter((item): item is GroupTokenCost => item != null)
    .sort((a, b) => a.inputPerM - b.inputPerM)
  const group = getDisplayGroup(model, groupRatio, selectedGroup)
  const cost = group ? costs.find((item) => item.group === group) || null : null
  return { group, cost, costs }
}

export function formatCny(value: number): string {
  if (!Number.isFinite(value)) return '—'
  if (value <= 0) return '¥0'
  if (value >= 1000) {
    return `¥${Math.round(value).toLocaleString('zh-CN')}`
  }
  if (value >= 100) return `¥${value.toFixed(0)}`
  if (value >= 10) return `¥${value.toFixed(1)}`
  return `¥${value.toFixed(2)}`
}

export function formatPct(value: number): string {
  if (!Number.isFinite(value)) return '—'
  return value < 10 ? `${value.toFixed(1)}%` : `${Math.round(value)}%`
}

export function formatCacheHitInput100M(
  cost: GroupTokenCost,
  hitRate: number
): number {
  if (!Number.isFinite(hitRate)) return cost.input100M
  const rate = Math.min(1, Math.max(0, hitRate))
  if (cost.cachePerM == null) return cost.input100M
  return (cost.inputPerM * (1 - rate) + cost.cachePerM * rate) * 100
}

/** Effective input price after applying a real cache-hit rate. */
export function getCacheAdjustedInputPerM(
  cost: GroupTokenCost,
  hitRate: number | null | undefined
): number {
  if (cost.cachePerM == null || hitRate == null) return cost.inputPerM
  const rate = Math.min(1, Math.max(0, hitRate))
  return cost.inputPerM * (1 - rate) + cost.cachePerM * rate
}

/**
 * 1亿 token cost under a realistic 90/10 chat mix, using the model's
 * observed cache-hit rate. Falls back to 0% when no sample exists.
 */
export function getTypical100M(
  cost: GroupTokenCost,
  hitRate: number | null | undefined,
  inputShare = 0.9
): number {
  const share = Math.min(1, Math.max(0, inputShare))
  const inputPerM = getCacheAdjustedInputPerM(cost, hitRate)
  return inputPerM * 100 * share + cost.outputPerM * 100 * (1 - share)
}
