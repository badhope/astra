import { ChevronDown, ChevronRight } from 'lucide-react'
import { memo, useState } from 'react'
import { toast } from 'sonner'

import { useAuthStore } from '@/stores/auth-store'
import { cn } from '@/lib/utils'

import { DEFAULT_TOKEN_UNIT, QUOTA_TYPE_VALUES } from '../constants'
import { formatPercent, getOfficialDiscount } from '../lib/official-discount'
import { formatCny, getTokenCostSummary, getTypical100M } from '../lib/token-cost'
import { groupLabel } from '../lib/group-meta'
import { formatPrice, formatRequestPrice } from '../lib/price'
import { resolveCacheHit, resolveCacheHits, type CacheProbeEntry } from '../lib/cache-probe'
import type { PricingModel, TokenUnit } from '../types'

export type TierRow = {
  tier: string
  pm: PricingModel
}

export type ProbeRecord = {
  ok?: boolean
  ms?: number
  ts?: number
  by?: string
  error?: string
  cached?: boolean
}

function formatAgo(ts?: number) {
  if (!ts) return ''
  const diff = Math.max(0, Math.floor(Date.now() / 1000) - ts)
  if (diff < 60) return '刚刚'
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`
  return `${Math.floor(diff / 86400)} 天前`
}

function pickLatestProbe(a?: ProbeRecord, b?: ProbeRecord): ProbeRecord | undefined {
  if (!a) return b
  if (!b) return a
  return (a.ts || 0) >= (b.ts || 0) ? a : b
}

export interface ModelGroupCardProps {
  title: string
  vendor?: string
  tiers: TierRow[]
  onClick: (modelName: string) => void
  priceRate?: number
  usdExchangeRate?: number
  tokenUnit?: TokenUnit
  showRechargePrice?: boolean
  selectedGroup?: string
  probe?: Record<string, ProbeRecord>
  records?: Record<string, ProbeRecord>
  speed?: Record<string, { tps?: number; samples?: number }>
  cache?: Record<string, CacheProbeEntry>
}

export const ModelGroupCard = memo(function ModelGroupCard(props: ModelGroupCardProps) {
  const tokenUnit = props.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const multi = props.tiers.length > 1
  const unitLabel = tokenUnit === 'K' ? '1K' : '1M'
  const initial = (props.title || '?').charAt(0).toUpperCase()
  const [probing, setProbing] = useState('')
  const [results, setResults] = useState<Record<string, ProbeRecord>>({})
  const [expanded, setExpanded] = useState(false)
  const visibleTiers = expanded ? props.tiers : props.tiers.slice(0, 2)
  const lowCacheLines = props.tiers.filter((row) => {
    const name = row.pm.model_name || ''
    return resolveCacheHit(name, props.cache, row.pm.cache_hit_rate)?.low === true
  })

  const runProbe = async (name: string, e: React.MouseEvent) => {
    e.stopPropagation()
    if (probing) return
    setProbing(name)
    try {
      const token = useAuthStore.getState().auth.accessToken
      const headers: Record<string, string> = {}
      if (token) headers.Authorization = `Bearer ${token}`
      const res = await fetch(`/api/model-probe?model=${encodeURIComponent(name)}`, { cache: 'no-store', headers })
      const data = (await res.json()) as ProbeRecord
      const rec: ProbeRecord = {
        ok: Boolean(data.ok),
        ms: data.ms,
        ts: data.ts || Math.floor(Date.now() / 1000),
        by: data.by || '游客',
        error: data.error || '',
        cached: Boolean(data.cached),
      }
      setResults((prev) => ({ ...prev, [name]: rec }))
      const ago = formatAgo(rec.ts)
      if (rec.cached) {
        if (rec.ok) toast.info(`${name} 已有检测记录：${rec.by} ${ago}检测 · 可用`)
        else toast.info(`${name} 已有检测记录：${rec.by} ${ago}检测 · 不通：${rec.error || '上游无响应'}`)
      } else if (rec.ok) {
        toast.success(`${name} 实测可用 · ${((rec.ms || 0) / 1000).toFixed(1)}s`)
      } else {
        toast.error(`${name} 实测不可用：${rec.error || '上游无响应'}`)
      }
    } catch {
      toast.error('检测请求失败，请稍后再试')
    } finally {
      setProbing('')
    }
  }

  return (
    <article className='astra-v-mcard astra-model-card'>
      <div className='astra-v-mcard-head'>
        <span className='astra-v-prov' aria-hidden>{initial}</span>
        <button type='button' onClick={() => props.tiers[0] && props.onClick(props.tiers[0].pm.model_name || '')} className='astra-v-mcard-title'>
          <b>{props.title}</b>
          <small>
            {props.vendor || 'AI'}{multi ? ` · ${props.tiers.length} 条线路` : ''}
            {lowCacheLines.length > 0 ? (
              <span
                className='astra-v-card-warn'
                title={`${lowCacheLines.length} 条线路缓存命中低于 85%：${lowCacheLines.map((row) => row.pm.model_name).join('、')}`}
              >
                ! {lowCacheLines.length} 条低缓存
              </span>
            ) : null}
          </small>
        </button>
        <ChevronRight className='h-4 w-4 opacity-35' />
      </div>

      <div className='astra-v-pricerows'>
        {visibleTiers.map((row) => {
          const name = row.pm.model_name || ''
          const price = formatPrice(
            row.pm,
            'input',
            tokenUnit,
            props.showRechargePrice,
            props.priceRate ?? 1,
            props.usdExchangeRate ?? 1,
            props.selectedGroup
          )
          const monitor = props.probe?.[name]
          const remote = props.records?.[name]
          const probe = pickLatestProbe(
            results[name],
            pickLatestProbe(remote, monitor ? { ...monitor, by: monitor.by || '巡检' } : undefined)
          )
          const spd = props.speed?.[name]
          const isFree = row.pm.model_ratio === 0 && row.pm.model_price === 0
          const isRequestPrice =
            row.pm.quota_type === QUOTA_TYPE_VALUES.REQUEST && !isFree
          const requestPrice = isRequestPrice
            ? formatCny(
                Number(
                  formatRequestPrice(
                    row.pm,
                    props.showRechargePrice,
                    props.priceRate ?? 1,
                    props.usdExchangeRate ?? 1,
                    props.selectedGroup
                  ).replaceAll(/[^\d.]/g, '')
                )
              )
            : ''
          const tokenCostSummary = getTokenCostSummary(
            row.pm,
            row.pm.group_ratio || {},
            props.selectedGroup,
            props.usdExchangeRate ?? 7.3
          )
          const tokenCost = tokenCostSummary.cost
          const hits = resolveCacheHits(name, props.cache, row.pm.cache_hit_rate)
          const cache = hits.primary
          const cachePct = cache?.pct ?? null
          const typical100M = tokenCost
            ? getTypical100M(tokenCost, cachePct != null ? cachePct / 100 : null)
            : null
          const officialDiscount = getOfficialDiscount(
            row.pm,
            props.usdExchangeRate ?? 7.3,
            row.pm.group_ratio,
            props.selectedGroup
          )
          const discountPct =
            officialDiscount &&
            Number.isFinite(officialDiscount.inputPct) &&
            officialDiscount.inputPct > 0 &&
            officialDiscount.inputPct < 999
              ? formatPercent(officialDiscount.inputPct)
              : null
          const groupPriceTitle = tokenCostSummary.costs
            .map(
              (item) =>
                `${groupLabel(item.group)}：输入 ${formatCny(item.inputPerM)}/M · 输出 ${formatCny(item.outputPerM)}/M${
                  item.cachePerM != null ? ` · 缓存 ${formatCny(item.cachePerM)}/M` : ''
                }`
            )
            .join('\n')

          return (
            <div key={name} className='astra-v-pricerow-wrap'>
              <button type='button' onClick={() => props.onClick(name)} className='astra-v-pricerow'>
                <span className='astra-v-pricerow-l'>
                  <span className='astra-v-line-name'>
                    {multi && row.tier ? <span className='astra-v-tier-tag'>{row.tier}</span> : null}
                    {name}
                  </span>
                  <span className='astra-v-line-meta'>
                    {spd?.tps ? <span>{spd.tps >= 100 ? Math.round(spd.tps) : Number(spd.tps).toFixed(1)} tok/s</span> : null}
                    {spd?.tps && cache ? <span className='astra-v-dot' /> : null}
                    {hits.real ? (
                      <span
                        className={cn('cg', hits.real.low && 'cg-low')}
                        title={[
                          '近 30 天真实用户日志（外部用户，剔除首条冷启动）',
                          hits.real.low ? '低于 85%，实际费用可能高于典型估算' : '',
                        ].filter(Boolean).join(' · ')}
                      >
                        {hits.real.low
                          ? `! 真实低缓存${hits.real.pct != null ? ` ${hits.real.pct}%` : ''}`
                          : `真实缓存 ${hits.real.pct}%`}
                      </span>
                    ) : null}
                    {hits.probe ? (
                      <span
                        className={cn('cg', hits.probe.low && 'cg-low')}
                        title={[
                          '固定前缀探针实测，仅证明上游支持缓存，不代表真实用户流量',
                          hits.probe.low ? '探针低于 85% 阈值' : '',
                          hits.probe.note || '',
                        ].filter(Boolean).join(' · ')}
                      >
                        {hits.probe.low
                          ? `! 探针低${hits.probe.pct != null ? ` ${hits.probe.pct}%` : ''}`
                          : `探针缓存 ${hits.probe.pct}%`}
                      </span>
                    ) : null}
                    {(spd?.tps || cache) && probe?.ts ? <span className='astra-v-dot' /> : null}
                    {probe?.ts ? (
                      <span
                        className='astra-v-probe-meta'
                        title={`${probe.by || '巡检'} 检测于 ${new Date(probe.ts * 1000).toLocaleString('zh-CN')}`}
                      >
                        {probe.by || '巡检'} · {formatAgo(probe.ts)}检测
                      </span>
                    ) : !spd?.tps && !cache ? (
                      <span>暂无实测</span>
                    ) : null}
                  </span>
                  {tokenCost && !isFree ? (
                    <span className='astra-v-line-extra'>
                      {groupLabel(tokenCost.group)} · 1亿典型 {formatCny(typical100M ?? tokenCost.mixed50_100M)}
                      {discountPct ? ` · 约官方 ${discountPct}` : ''}
                    </span>
                  ) : null}
                </span>
                <span className='astra-v-pricerow-r'>
                  {isFree ? (
                    <b className='free'>免费</b>
                  ) : isRequestPrice ? (
                    <>
                      <b>{requestPrice}</b>
                      <small>/ 次</small>
                    </>
                  ) : (
                    <>
                      <b>{price}</b>
                      <small>/ {unitLabel} 输入</small>
                    </>
                  )}
                  {tokenCost && !isFree ? <span className='out'>输出 {formatCny(tokenCost.outputPerM)}</span> : null}
                </span>
              </button>
              <span className='astra-v-probe-slot'>
                <button
                  type='button'
                  onClick={(e) => void runProbe(name, e)}
                  className={cn('astra-v-probe-btn', probe?.ok === true && 'is-ok', probe?.ok === false && 'is-bad')}
                  title={
                    probe?.ts
                      ? `${probe.by || '巡检'} 检测于 ${new Date(probe.ts * 1000).toLocaleString('zh-CN')} · ${probe.ok ? '可用' : '不通'}${probe.error ? `：${probe.error}` : ''}`
                      : groupPriceTitle || '点击检测这条线路'
                  }
                >
                  {probing === name ? '检测中' : probe?.ok === true ? '可用' : probe?.ok === false ? '不通' : '检测'}
                </button>
              </span>
            </div>
          )
        })}
      </div>

      {props.tiers.length > 2 ? (
        <button type='button' onClick={() => setExpanded((v) => !v)} className='astra-v-mcard-foot'>
          <span>{expanded ? '收起线路' : `展开另外 ${props.tiers.length - 2} 条线路`}</span>
          <ChevronDown className={cn('h-3.5 w-3.5 transition-transform', expanded && 'rotate-180')} />
        </button>
      ) : null}
    </article>
  )
})
