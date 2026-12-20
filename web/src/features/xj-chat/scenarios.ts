import type { Conversation, TierKey } from './types'
import { pickCandidates } from './tiers'
import type { TierData, TierModel } from './tiers'

export interface ChatScenario {
  id: string
  label: string
  hint: string
  tier: TierKey
  keywords?: string[]
}

/** 场景优先入口：每个场景对应一个档位与倾向的模型家族，仍可在高级里手动指定模型。 */
export const SCENARIOS: ChatScenario[] = [
  {
    id: 'quick',
    label: '快速便宜',
    hint: '日常问答、翻译、总结',
    tier: 'saving',
  },
  {
    id: 'code',
    label: '写代码',
    hint: '代码生成、调试与重构',
    tier: 'balanced',
    keywords: ['claude', 'gpt', 'deepseek', 'qwen', 'glm', 'code'],
  },
  {
    id: 'reason',
    label: '长文推理',
    hint: '复杂分析、长文档、难题',
    tier: 'strong',
    keywords: ['claude', 'gpt', 'gemini', 'deepseek', 'kimi', 'grok'],
  },
  {
    id: 'writing',
    label: '中文写作',
    hint: '文章、文案、润色与总结',
    tier: 'balanced',
    keywords: ['glm', 'qwen', 'kimi', 'deepseek', 'minimax', 'hy4', 'mimo'],
  },
  {
    id: 'vision',
    label: '看图',
    hint: '图片理解、识图和看图问答',
    tier: 'balanced',
    keywords: ['vision', 'vl', 'omni', 'gpt-4o', 'gemini', 'glm-4v'],
  },
  {
    id: 'daily',
    label: '日常推荐',
    hint: '均衡稳妥，拿不准就用它',
    tier: 'balanced',
  },
]

export function pickScenarioModel(td: TierData, scenario: ChatScenario, freeOnly: boolean): TierModel | null {
  const all = pickCandidates(td, scenario.tier, { freeOnly })
  if (!all.length) {
    if (freeOnly && td.freePool.length) return td.freePool[0]
    return null
  }
  if (scenario.keywords?.length) {
    const matched = all.filter((m) => scenario.keywords!.some((k) => m.model.toLowerCase().includes(k)))
    if (matched.length) {
      if (!freeOnly) {
        const paid = matched.find((m) => !m.free)
        if (paid) return paid
      }
      return matched[0]
    }
  }
  return all[0]
}

/** 对话发送的候选顺序：场景/手动指定模型优先，其后保持原有档位顺序。 */
export function orderedCandidates(td: TierData, conv: Conversation, freeOnly: boolean): TierModel[] {
  const list = pickCandidates(td, conv.tier, { freeOnly })
  if (!conv.preferredModel) return list
  const preferred = td.byName[conv.preferredModel]
  if (!preferred || (freeOnly && !preferred.free)) return list
  return [preferred, ...list.filter((m) => m.model !== preferred.model)]
}

/** 粗略估算一次发送的花费（输入按字符数折 token + 固定预留输出），只用于发送前提示。 */
export function estimateSendCost(m: TierModel, inputChars: number, historyChars = 0): number {
  if (m.free) return 0
  const inputTokens = Math.min(60000, Math.ceil((inputChars + Math.min(120000, historyChars)) / 1.8)) + 64
  const outputTokens = 400
  return (inputTokens / 1e6) * m.inputCNY + (outputTokens / 1e6) * m.outputCNY
}