export type GroupMeta = {
  label: string
  hint: string
  ratio: number
}

const TIERS = [
  { key: 'ultra', label: '极限省钱', hint: '同家族最低价线路，适合高频重试', ratio: 0.035 },
  { key: 'saving', label: '省钱', hint: '同家族低价线路，日常性价比', ratio: 0.045 },
  { key: 'economy', label: '均衡', hint: '价格和速度折中，适合长期用', ratio: 0.08 },
  { key: 'standard', label: '标准', hint: '同家族主力稳定线路', ratio: 0.11 },
  { key: 'default', label: '稳定', hint: '覆盖更全、稳定性更好', ratio: 0.145 },
  { key: 'express', label: '极速', hint: '低延迟优先，适合对外服务', ratio: 0.48 },
] as const

const FAMILIES = [
  { key: 'gpt', label: 'GPT' },
  { key: 'claude', label: 'Claude' },
  { key: 'gemini', label: 'Gemini' },
  { key: 'grok', label: 'Grok' },
  { key: 'deepseek', label: 'DeepSeek' },
  { key: 'qwen', label: 'Qwen' },
  { key: 'glm', label: 'GLM' },
  { key: 'kimi', label: 'Kimi' },
  { key: 'other', label: '其他模型' },
  { key: 'image', label: '图像' },
] as const

const base: Record<string, GroupMeta> = {
  free: { label: '免费专区', hint: '0 元模型', ratio: 0 },
  internal: { label: '内部组', hint: '站内自用', ratio: 1 },
}

for (const family of FAMILIES) {
  for (const tier of TIERS) {
    const key = `${family.key}-${tier.key}`
    base[key] = {
      label: `${family.label} · ${tier.label}`,
      hint: family.key === 'image' ? '图片按次计价，不参与 token 折扣对比' : tier.hint,
      ratio: tier.ratio,
    }
  }
}

for (const tier of TIERS) {
  base[`universal-${tier.key}`] = {
    label: `全部模型 · ${tier.label}`,
    hint: '老 key 兼容；覆盖全量付费模型，实际价格看卡片',
    ratio: tier.ratio,
  }
}

export const GROUP_META: Record<string, GroupMeta> = base

export function groupLabel(key: string) {
  return GROUP_META[key]?.label || key
}

export function groupHint(key: string) {
  return GROUP_META[key]?.hint || ''
}

export function groupPercent(key: string) {
  if (key.startsWith('image-')) return '按次计价'
  if (key === 'free') return '0 元'
  // 同一个档位里各模型成本不同，ModelRatio 也不同；实际占比由模型卡片按实价计算。
  return '按模型实价'
}