export type TierEntry = {
  tier: string
  model: string
  ratio: number
  price: number
  quota_type: number
  completion_ratio: number
}

export type TierGroup = {
  title: string
  vendor?: string
  count: number
  tiers: TierEntry[]
}

export type TierStats = {
  models: number
  lines: number
  free_models: number
  paid_models: number
  free_lines: number
  paid_lines: number
}

export type TierData = {
  updated: string
  group_count: number
  stats?: TierStats
  model_to_base: Record<string, string>
  groups: Record<string, TierGroup>
}

/**
 * 档位数据由服务端 /brand/tiers.json 提供（gen_tiers.py 生成）。
 * 拿不到就回退到「一条线一个卡片」的原始渲染，不会白屏。
 */
export async function fetchTiers(): Promise<TierData | null> {
  try {
    const res = await fetch('/brand/tiers.json', { cache: 'no-store' })
    if (!res.ok) return null
    const data = (await res.json()) as TierData
    if (!data?.groups) return null
    return data
  } catch {
    return null
  }
}
