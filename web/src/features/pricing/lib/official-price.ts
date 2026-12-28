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

export const OFFICIAL_PRICE_AS_OF = '2026-12-15'
export const OFFICIAL_PRICE_SOURCE = '厂商官网公开标准价（短上下文/标准处理档）'

export type OfficialCurrency = 'USD' | 'CNY'

export type OfficialPriceInfo = {
  currency: OfficialCurrency
  input: number
  output: number
  /** 官方缓存读取价，未公布则留空 */
  cache?: number
  /** 官方计价口径备注（例如 DeepSeek 分时计价） */
  note?: string
}

/**
 * 厂商官网公开标准价（每 1M tokens）。
 *
 * 口径：
 * - OpenAI / Anthropic / xAI 官方以美元计价，页面按站内汇率折算后比较；
 * - Kimi / 智谱 / DeepSeek 官方以人民币计价；
 * - DeepSeek 官方分时计价，这里取「高峰标准价」，空闲时段官方价为一半，
 *   因此本站相对空闲价会更便宜，这里刻意用高峰价做保守对比。
 * - 只收录能从官网价格页直接核对到的模型；核不到的模型不编造价格。
 */
export const OFFICIAL_PRICE_TABLE: Record<string, OfficialPriceInfo> = {
  // 国产厂商（人民币计价，官网价格页可核对）
  'qwen3.7-max': { currency: 'CNY', input: 12, output: 36, cache: 2.4 },
  'qwen3.8-max': { currency: 'CNY', input: 12, output: 36, cache: 1.5 },
  'minimax-m2.7': { currency: 'CNY', input: 2.1, output: 8.4, cache: 0.42 },
  'minimax-m2.7-highspeed': { currency: 'CNY', input: 4.2, output: 16.8, cache: 0.42 },
  'hy4-preview': { currency: 'CNY', input: 6, output: 18, cache: 0.3 },
  'gpt-6.2-sol-eco': { currency: 'USD', input: 2, output: 10 },
  'gpt-6-sol-eco': { currency: 'USD', input: 2, output: 10 },
  'gpt-6.1-sol-eco': { currency: 'USD', input: 2, output: 10 },
  'claude-opus-4-6-eco': { currency: 'USD', input: 5, output: 25 },
  'claude-opus-5-eco': { currency: 'USD', input: 5, output: 25 },
  'claude-sonnet-5-5-eco': { currency: 'USD', input: 2, output: 10 },
  'claude-haiku-4-5-eco': { currency: 'USD', input: 1, output: 5 },
  // Google Gemini（Token 88 Gemini 分组，官方价按厂商美元价折算）
  'gemini-3-flash': { currency: 'USD', input: 0.5, output: 3, cache: 0.05 },
  'gemini-3.5-flash': { currency: 'USD', input: 1.5, output: 9, cache: 0.15 },
  'gemini-3.6-flash': { currency: 'USD', input: 0.75, output: 3.75, cache: 0.075 },
  'gemini-2.5-flash': { currency: 'USD', input: 0.3, output: 2.5, cache: 0.075 },
  'gemini-2.5-flash-lite': { currency: 'USD', input: 0.1, output: 0.4, cache: 0.025 },
  'gemini-3.1-flash-lite': { currency: 'USD', input: 0.25, output: 1.5, cache: 0.025 },
  'gemini-3.1-pro-preview': { currency: 'USD', input: 2.6667, output: 16, cache: 0.2667 },
  // OpenAI
  'gpt-6-astra': { currency: 'USD', input: 10, output: 50 },
  'gpt-6.2-astra': { currency: 'USD', input: 8, output: 40 },
  'gpt-6.3-astra': { currency: 'USD', input: 8, output: 40 },
  'gemini-4-neon': { currency: 'USD', input: 3, output: 15 },
  'gemini-4-hydrogen': { currency: 'USD', input: 1.5, output: 7.5 },
  'gemini-4-carbon': { currency: 'USD', input: 4, output: 20 },
  'gemini-4-argon': { currency: 'USD', input: 4, output: 20 },
  'gemini-3.8-flash': { currency: 'USD', input: 0.75, output: 3.75 },
  'glm-5.4': { currency: 'CNY', input: 8, output: 28 },
  'qwen4-max': { currency: 'CNY', input: 10, output: 30 },
  'kimi-k3': { currency: 'CNY', input: 20, output: 100 },
  'gpt-chat-latest': { currency: 'USD', input: 5, output: 30 },
  'gpt-reserve': { currency: 'CNY', input: 2.5, output: 15 },
  'codex-auto-review': { currency: 'USD', input: 0.2, output: 1.2 },
  'hy4': { currency: 'CNY', input: 6, output: 18 },
  'mimo-v2.6-pro': { currency: 'CNY', input: 3, output: 6 },

  'qwen-max': { currency: 'CNY', input: 11.68, output: 46.72 },
  'qwen-plus': { currency: 'CNY', input: 2.92, output: 8.76 },
  'qwen-plus-2025-12-01': { currency: 'CNY', input: 2.92, output: 8.76 },
  'qwen-plus-character': { currency: 'CNY', input: 3.65, output: 10.22 },
  'qwq-32b': { currency: 'CNY', input: 14.6, output: 43.8 },
  'qwen3.8-omni-flash': { currency: 'CNY', input: 1.095, output: 3.43 },
  'qwen-flash': { currency: 'CNY', input: 0.365, output: 2.92 },
  'MiniMax-M4': { currency: 'CNY', input: 5.84, output: 22.63 },
  'hy4-flash': { currency: 'CNY', input: 0.511, output: 2.05 },
  'gpt-6-sol': { currency: 'USD', input: 2, output: 10 },
  'gpt-6.1-sol': { currency: 'USD', input: 2, output: 10 },
  'gpt-6.2-sol': { currency: 'USD', input: 2, output: 10 },
  'gpt-6.1-terra': { currency: 'USD', input: 1, output: 5 },
  'gpt-6-luna': { currency: 'USD', input: 0.1, output: 0.5 },
  'gpt-5.6-sol': { currency: 'USD', input: 4, output: 20 },
  'gpt-5.6-terra': { currency: 'USD', input: 2, output: 12 },
  'gpt-5.6-luna': { currency: 'USD', input: 0.2, output: 1.2 },

  // Anthropic
  'claude-sonnet-5-5': { currency: 'USD', input: 2, output: 10 },
  'claude-opus-5-5': { currency: 'USD', input: 4, output: 20 },
  'claude-fable-5': { currency: 'USD', input: 10, output: 50 },
  'claude-fable-5-1': { currency: 'USD', input: 10, output: 50 },
  'claude-fable-5-2': { currency: 'USD', input: 8, output: 40 },
  'claude-opus-4-7': { currency: 'USD', input: 5, output: 25 },
  'claude-opus-4-6': { currency: 'USD', input: 5, output: 25 },
  'claude-opus-5': { currency: 'USD', input: 5, output: 25 },
  'claude-opus-4-8': { currency: 'USD', input: 5, output: 25 },
  'claude-sonnet-5': { currency: 'USD', input: 2, output: 10 },
  'claude-sonnet-4-6': { currency: 'USD', input: 3, output: 15 },
  'claude-haiku-5-5': { currency: 'USD', input: 1, output: 5 },
  'claude-haiku-4-5': { currency: 'USD', input: 1, output: 5 },
  'claude-opus-4-5': { currency: 'USD', input: 5, output: 25 },
  'claude-opus-4-5-20251101': { currency: 'USD', input: 5, output: 25 },
  'claude-opus-4-5-20251101-thinking': { currency: 'USD', input: 5, output: 25 },
  'claude-opus-5-thinking': { currency: 'USD', input: 5, output: 25 },
  'claude-sonnet-4-5': { currency: 'USD', input: 3, output: 15 },
  'claude-sonnet-4-5-20250929': { currency: 'USD', input: 3, output: 15 },
  'claude-sonnet-4-5-20250929-thinking': { currency: 'USD', input: 3, output: 15 },
  'claude-haiku-4-5-20251001': { currency: 'USD', input: 1, output: 5 },

  // xAI
  'grok-4.7': { currency: 'USD', input: 2, output: 6 },
  'grok-4.6': { currency: 'USD', input: 2, output: 6 },
  'grok-4.5': { currency: 'USD', input: 2, output: 6 },

  'claude-fable-5-1-pro': { currency: 'USD', input: 10, output: 50 },
  'claude-fable-5-2-pro': { currency: 'USD', input: 8, output: 40 },
  'claude-fable-5-pro': { currency: 'USD', input: 10, output: 50 },
  'claude-haiku-4-5-20251001-pro': { currency: 'USD', input: 1, output: 5 },
  'claude-haiku-5-5-pro': { currency: 'USD', input: 1, output: 5 },
  'claude-opus-4-6-pro': { currency: 'USD', input: 5, output: 25 },
  'claude-opus-4-7-pro': { currency: 'USD', input: 5, output: 25 },
  'claude-opus-4-8-pro': { currency: 'USD', input: 5, output: 25 },
  'claude-opus-5-5-pro': { currency: 'USD', input: 4, output: 20 },
  'claude-opus-5-pro': { currency: 'USD', input: 5, output: 25 },
  'claude-sonnet-4-6-pro': { currency: 'USD', input: 3, output: 15 },
  'claude-sonnet-5-5-pro': { currency: 'USD', input: 2, output: 10 },
  'claude-sonnet-5-pro': { currency: 'USD', input: 2, output: 10 },
  'gpt-5.6-sol-pro': { currency: 'USD', input: 4, output: 20 },
  'gpt-5.6-terra-pro': { currency: 'USD', input: 2, output: 12 },
  'gpt-6-astra-pro': { currency: 'USD', input: 10, output: 50 },
  'gpt-6-sol-pro': { currency: 'USD', input: 2, output: 10 },
  'gpt-6.1-sol-pro': { currency: 'USD', input: 2, output: 10 },
  'gpt-6.1-terra-pro': { currency: 'USD', input: 1, output: 5 },
  'gpt-6.2-astra-pro': { currency: 'USD', input: 8, output: 40 },
  'gpt-6.2-sol-pro': { currency: 'USD', input: 2, output: 10 },

  // 小米 MiMo（platform.xiaomimimo.com 官方按量价）
  'mimo-v2.5': { currency: 'CNY', input: 1, output: 2 },
  'mimo-v2.5-pro': { currency: 'CNY', input: 3, output: 6 },
  'mimo-v2.6-flash': { currency: 'CNY', input: 1, output: 2 },

  // 月之暗面 Kimi
  'kimi-k3.1-pro': { currency: 'CNY', input: 13, output: 68 },
  'kimi-k2.7-code': { currency: 'CNY', input: 6.5, output: 27 },

  // 智谱 GLM
  'glm-5.3': { currency: 'CNY', input: 8, output: 28 },
  'glm-5.3-flash': { currency: 'CNY', input: 0.8, output: 2.8 },
  'glm-5.2': { currency: 'CNY', input: 8, output: 28 },
  'glm-5.3-flashx': { currency: 'CNY', input: 2, output: 7 },
  'hy3': { currency: 'CNY', input: 1, output: 4 },

  // DeepSeek（官分时计价，取高峰标准价）
  'deepseek-v4-flash': {
    currency: 'CNY',
    input: 2,
    output: 8,
    note: '官方分时计价，此处为高峰标准价；空闲时段官方价减半',
  },
  'deepseek-v4.1-flash': {
    currency: 'CNY',
    input: 2,
    output: 8,
    note: '官方分时计价，此处为高峰标准价；空闲时段官方价减半',
  },
  'deepseek-v4.1-flash-1017': {
    currency: 'CNY',
    input: 2,
    output: 8,
    note: '官方分时计价，此处为高峰标准价；空闲时段官方价减半',
  },
  'deepseek-v4-pro': {
    currency: 'CNY',
    input: 9,
    output: 27,
    note: '官方分时计价，此处为高峰标准价；空闲时段官方价减半',
  },

  // Claude 3.x / 4.x 快照（Anthropic 官方标准价）
  'claude-3-5-haiku-20241022': { currency: 'USD', input: 0.8, output: 4 },
  'claude-3-5-sonnet-20240620': { currency: 'USD', input: 3, output: 15 },
  'claude-3-5-sonnet-20241022': { currency: 'USD', input: 3, output: 15 },
  'claude-3-7-sonnet-20250219': { currency: 'USD', input: 3, output: 15 },
  'claude-opus-4-1-20250805': { currency: 'USD', input: 15, output: 75 },
  'claude-opus-4-20250514': { currency: 'USD', input: 15, output: 75 },
  'claude-sonnet-4-20250514': { currency: 'USD', input: 3, output: 15 },

  // OpenAI 经典线（官方标准价）
  'gpt-4o': { currency: 'USD', input: 2.5, output: 10 },
  'gpt-4o-mini': { currency: 'USD', input: 0.15, output: 0.6 },
  'gpt-4.1': { currency: 'USD', input: 2, output: 8 },
  'gpt-4.1-mini': { currency: 'USD', input: 0.4, output: 1.6 },
  'gpt-3.5-turbo': { currency: 'USD', input: 0.5, output: 1.5 },
  'gpt-5-mini': { currency: 'USD', input: 0.25, output: 2 },
  'gpt-5-nano': { currency: 'USD', input: 0.05, output: 0.4 },

  // MiniMax / GLM
  'MiniMax-M3': { currency: 'USD', input: 0.3, output: 1.2 },
  'minimax-m3': { currency: 'USD', input: 0.3, output: 1.2 },
  'glm-5.1': { currency: 'CNY', input: 8, output: 28 },
}


function trimNumber(value: number): string {
  return Number.isInteger(value)
    ? String(value)
    : value.toFixed(2).replace(/0+$/, '').replace(/\.$/, '')
}

export function formatOfficialPrice(info: OfficialPriceInfo): string {
  const symbol = info.currency === 'USD' ? '$' : '¥'
  return `${symbol}${trimNumber(info.input)} / ${symbol}${trimNumber(info.output)}`
}

const OFFICIAL_SUFFIX_RE =
  /-(?:TO|DR|WO|CO|RE|CH|XD|XJ|IN|AG|BA|BI|CL|SP|UN)$/i

/** key 归一：点号与横线等价、小写，用于跨命名格式匹配 */
function normalizeKey(name: string): string {
  return name.toLowerCase().replaceAll('.', '-')
}

let normalizedIndex: Map<string, OfficialPriceInfo> | null = null
function getNormalizedIndex(): Map<string, OfficialPriceInfo> {
  if (!normalizedIndex) {
    normalizedIndex = new Map()
    for (const [k, v] of Object.entries(OFFICIAL_PRICE_TABLE)) {
      normalizedIndex.set(normalizeKey(k), v)
    }
  }
  return normalizedIndex
}

/**
 * 逐级查找官方价：
 * 1) 原始名精确匹配
 * 2) 剥掉来源后缀（-TO/-DR/...）后精确匹配
 * 3) 点横线归一后匹配（claude-haiku-4.5 -> claude-haiku-4-5）
 * 4) 最长前缀匹配（带 -thinking / -20251001 等快照后缀）
 */
export function getOfficialPriceInfo(
  modelName?: string
): OfficialPriceInfo | undefined {
  if (!modelName) return undefined
  const raw = OFFICIAL_PRICE_TABLE[modelName]
  if (raw) return raw

  const stripped = modelName.replace(OFFICIAL_SUFFIX_RE, '')
  if (OFFICIAL_PRICE_TABLE[stripped]) return OFFICIAL_PRICE_TABLE[stripped]

  const idx = getNormalizedIndex()
  const norm = normalizeKey(stripped)
  if (idx.has(norm)) return idx.get(norm)

  let best = ''
  for (const k of idx.keys()) {
    if ((norm === k || norm.startsWith(`${k  }-`)) && k.length > best.length) {
      best = k
    }
  }
  return best ? idx.get(best) : undefined
}

/** 价格卡片 / 表格里显示的灰色官方原价。 */
export function getOfficialPrice(modelName?: string): string | undefined {
  const info = getOfficialPriceInfo(modelName)
  return info ? formatOfficialPrice(info) : undefined
}


/**
 * 官方价核对入口。只跳厂商官网，不跳任何第三方报价站。
 * 官方价表是静态快照，新增模型或厂商调价后需要人工复核。
 */
const OFFICIAL_PRICE_URLS: Array<[prefix: string, url: string]> = [
  ['gpt', 'https://platform.openai.com/docs/pricing'],
  ['codex', 'https://platform.openai.com/docs/pricing'],
  ['claude', 'https://www.anthropic.com/pricing#api'],
  ['gemini', 'https://ai.google.dev/gemini-api/docs/pricing'],
  ['grok', 'https://docs.x.ai/docs/models'],
  ['deepseek', 'https://api-docs.deepseek.com/quick_start/pricing'],
  ['qwen', 'https://help.aliyun.com/zh/model-studio/models'],
  ['glm', 'https://open.bigmodel.cn/pricing'],
  ['kimi', 'https://platform.moonshot.cn/docs/pricing'],
  ['minimax', 'https://www.minimaxi.com/document/price'],
  ['hy', 'https://cloud.tencent.com/document/product/1729/97731'],
]

export function getOfficialPriceUrl(modelName: string): string | null {
  const lower = String(modelName || '').toLowerCase()
  const hit = OFFICIAL_PRICE_URLS.find(([prefix]) => lower.startsWith(prefix))
  return hit ? hit[1] : null
}
