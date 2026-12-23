export type GroupMeta = {
  label: string
  hint: string
  ratio: number | null
}

const PUBLIC_RATIO_BASE = 0.08

const TIERS = [
  { key: 'ultra', label: '极致省钱', hint: '同家族最低价线路，适合高频、可重试', ratio: 0.035 },
  { key: 'saving', label: '省钱优选', hint: '同家族低价线路，日常性价比', ratio: 0.045 },
  { key: 'economy', label: '均衡实惠', hint: '价格和速度折中，适合长期使用', ratio: 0.08 },
  { key: 'standard', label: '标准主力', hint: '同家族主力稳定线路', ratio: 0.11 },
  { key: 'default', label: '稳定兜底', hint: '覆盖更全、可用性优先', ratio: 0.145 },
  { key: 'express', label: '极速优先', hint: '低延迟优先，适合对外服务', ratio: 0.48 },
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
  free: { label: '免费体验', hint: '每日限次，0 元使用', ratio: 0 },
  internal: { label: '内部组', hint: '站内自用', ratio: 1 },
  auto: { label: '智能路由', hint: '按站点顺序自动选择可用线路，倍率由实际命中模型决定', ratio: null },
  'cache-first': {
    label: '缓存优先 · 高命中',
    hint: '只走实测高缓存线路；分组倍率 0.145×，缓存读取按 0.1× 计费',
    ratio: 0.145,
  },
}

for (const family of FAMILIES) {
  for (const tier of TIERS) {
    const key = `${family.key}-${tier.key}`
    base[key] = {
      label: `${family.label} · ${tier.label}`,
      hint: family.key === 'image' ? `图片按次计价，不参与 token 倍率对比；${tier.hint}` : tier.hint,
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

export function formatGroupMultiplier(ratio: number | null | undefined): string {
  if (ratio == null || !Number.isFinite(ratio)) return ''
  if (ratio === 0) return '0×'
  return `${Number(ratio.toFixed(4))}×`
}

/** Public pricing API hides absolute ratios behind a 0.08 base. */
export function groupDisplayRatio(
  key: string,
  publicRatio?: number | null
): number | null {
  const metaRatio = GROUP_META[key]?.ratio
  if (typeof metaRatio === 'number' && Number.isFinite(metaRatio)) {
    return metaRatio
  }
  if (typeof publicRatio === 'number' && Number.isFinite(publicRatio)) {
    return publicRatio * PUBLIC_RATIO_BASE
  }
  return null
}

export function groupRatioText(
  key: string,
  publicRatio?: number | null
): string {
  return formatGroupMultiplier(groupDisplayRatio(key, publicRatio))
}

export function groupBaseLabel(key: string): string {
  return GROUP_META[key]?.label || key
}

export function groupLabel(key: string): string {
  const meta = GROUP_META[key]
  if (!meta) return key
  const ratio = formatGroupMultiplier(meta.ratio)
  return ratio ? `${meta.label}（${ratio}）` : meta.label
}

export function groupOptionLabel(
  key: string,
  publicRatio?: number | null
): string {
  const meta = GROUP_META[key]
  if (!meta) {
    const ratio = groupRatioText(key, publicRatio)
    return ratio ? `${key}（${ratio}）` : key
  }
  return groupLabel(key)
}

export function groupHint(key: string): string {
  return GROUP_META[key]?.hint || ''
}

export function groupPercent(key: string) {
  if (key.startsWith('image-')) return '按次计价'
  if (key === 'free') return '0 元'
  return groupRatioText(key) ? `分组倍率 ${groupRatioText(key)}` : '按模型实价'
}