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

import { getOfficialPriceInfo, type OfficialPriceInfo } from './official-price'
import type { PricingModel } from '../types'

export type OfficialDiscount = {
  official: OfficialPriceInfo
  officialInputCNY: number
  officialOutputCNY: number
  siteInputCNY: number
  siteOutputCNY: number
  inputPct: number
  outputPct: number
  /** 输入 / 输出取较高者，用于“最高占比”与超官方价判断 */
  maxPct: number
}

/**
 * 站内价格口径：model_ratio * 2 即「美元 / 1M tokens」，
 * 再按系统汇率换成人民币。所有模型（含国产模型）都走这个口径。
 */
export function getOfficialDiscount(
  model: PricingModel,
  usdExchangeRate = 7.3,
  groupRatio?: Record<string, number>,
  selectedGroup?: string
): OfficialDiscount | null {
  const official = getOfficialPriceInfo(model.model_name)
  if (!official) return null
  if (!model.model_ratio || model.model_ratio <= 0) return null
  if (model.model_price && model.model_price > 0) return null

  const rate = Math.max(usdExchangeRate || 7.3, 0.001)
  // 本站实际售价 = 上游倍率 × 分组倍率；榜单取该模型最低付费分组，展示“最低能到多少”。
  const paidGroups = (model.enable_groups || []).filter((g) => g !== 'free')
  const candidates = paidGroups
    .map((g) => Number(groupRatio?.[g]))
    .filter((v) => Number.isFinite(v) && v > 0)
  const selectedRatio =
    selectedGroup && paidGroups.includes(selectedGroup)
      ? Number(groupRatio?.[selectedGroup])
      : Number.NaN
  const effectiveGroupRatio =
    Number.isFinite(selectedRatio) && selectedRatio > 0
      ? selectedRatio
      : candidates.length
        ? Math.min(...candidates)
        : 0.132
  const siteInputCNY = model.model_ratio * 2 * rate * effectiveGroupRatio
  const siteOutputCNY =
    siteInputCNY * (model.completion_ratio && model.completion_ratio > 0
      ? model.completion_ratio
      : 1)
  const officialInputCNY =
    official.currency === 'USD' ? official.input * rate : official.input
  const officialOutputCNY =
    official.currency === 'USD' ? official.output * rate : official.output

  if (officialInputCNY <= 0 || officialOutputCNY <= 0) return null

  const inputPct = (siteInputCNY / officialInputCNY) * 100
  const outputPct = (siteOutputCNY / officialOutputCNY) * 100

  return {
    official,
    officialInputCNY,
    officialOutputCNY,
    siteInputCNY,
    siteOutputCNY,
    inputPct,
    outputPct,
    maxPct: Math.max(inputPct, outputPct),
  }
}

export function formatPercent(value: number): string {
  if (!Number.isFinite(value)) return '—'
  if (value < 10) return `${value.toFixed(1)}%`
  return `${Math.round(value)}%`
}

export function formatCNY(value: number): string {
  if (!Number.isFinite(value)) return '—'
  if (value < 1) return `¥${value.toFixed(2)}`
  return `¥${value.toFixed(2).replace(/0+$/, '').replace(/\.$/, '')}`
}
