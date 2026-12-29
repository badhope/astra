import { ChevronDown } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'

import { cn } from '@/lib/utils'
import {
  resolveCacheHit,
  type CacheProbeEntry,
} from '@/features/pricing/lib/cache-probe'

type SpeedRow = {
  model: string
  vendor?: string
  tps: number
  p25?: number
  p75?: number
  samples: number
  median_sec?: number
  max_sec?: number
  paid?: boolean
  free?: boolean
  active?: boolean
  rank?: number
  sample_source?: string
}

type SpeedWindow = {
  label?: string
  min_samples?: number
  total_samples?: number
  rows?: SpeedRow[]
}

type SpeedPayload = {
  updated?: string
  windows?: Record<string, SpeedWindow>
}

type PriceInfo = {
  free: boolean
  input?: number
  cacheFallback?: number | null
}

const WINDOWS = [
  { key: '24h', label: '近 24 小时' },
  { key: '7d', label: '近 7 天' },
  { key: 'all', label: '全部实测' },
] as const

const FILTERS = [
  { key: 'all', label: '全部线路' },
  { key: 'paid', label: '付费线路' },
  { key: 'free', label: '免费线路' },
] as const

function formatInputPrice(info?: PriceInfo): string {
  if (!info) return '—'
  if (info.free) return '免费'
  if (info.input == null || !Number.isFinite(info.input)) return '—'
  const v = info.input
  if (v >= 100) return `¥${v.toFixed(0)}/M`
  if (v >= 10) return `¥${v.toFixed(1)}/M`
  return `¥${v.toFixed(2)}/M`
}

export function SpeedRankSection() {
  const [period, setPeriod] = useState<'24h' | '7d' | 'all'>('all')
  const [filter, setFilter] = useState<'all' | 'paid' | 'free'>('all')
  const [q, setQ] = useState('')
  const [data, setData] = useState<SpeedPayload | null>(null)
  const [error, setError] = useState(false)
  const [priceMap, setPriceMap] = useState<Record<string, PriceInfo>>({})
  const [cacheProbe, setCacheProbe] = useState<Record<string, CacheProbeEntry> | null>(null)
  const [showAll, setShowAll] = useState(false)

  useEffect(() => {
    let cancelled = false
    const load = () => {
      fetch(`/brand/speed-rank.json?t=${Date.now()}`, { cache: 'no-store' })
        .then((r) => {
          if (!r.ok) throw new Error('speed rank unavailable')
          return r.json() as Promise<SpeedPayload>
        })
        .then((payload) => {
          if (!cancelled) {
            setData(payload)
            setError(false)
          }
        })
        .catch(() => {
          if (!cancelled) setError(true)
        })
    }
    load()
    const timer = window.setInterval(load, 60_000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [])

  useEffect(() => {
    let cancelled = false
    void (async () => {
      const [pricing, probe] = await Promise.all([
        fetch('/api/pricing', { credentials: 'same-origin' }).then((r) => (r.ok ? r.json() : null)).catch(() => null),
        fetch(`/brand/cache-probe.json?t=${  Date.now()}`, { cache: 'no-store' }).then((r) => (r.ok ? r.json() : null)).catch(() => null),
      ])
      if (cancelled) return
      const groupRatio: Record<string, number> = pricing?.group_ratio || {}
      const next: Record<string, PriceInfo> = {}
      for (const m of pricing?.data || []) {
        const name = m?.model_name
        if (!name) continue
        const isFree = (!m.model_ratio || m.model_ratio <= 0) && (!m.model_price || m.model_price <= 0) && (m.enable_groups || []).includes('free')
        if (isFree) {
          next[name] = { free: true, cacheFallback: m.cache_hit_rate ?? null }
          continue
        }
        if (m.quota_type !== 0 || !(m.model_ratio > 0)) continue
        const ratios = (m.enable_groups || [])
          .filter((g: string) => g !== 'free' && Number(groupRatio[g]) > 0)
          .map((g: string) => Number(groupRatio[g]))
        const minRatio = ratios.length ? Math.min(...ratios) : Number.NaN
        next[name] = {
          free: false,
          input: Number.isFinite(minRatio) ? m.model_ratio * 2 * 7.3 * minRatio : undefined,
          cacheFallback: m.cache_hit_rate ?? null,
        }
      }
      setPriceMap(next)
      setCacheProbe(probe?.models || null)
    })()
    return () => {
      cancelled = true
    }
  }, [])

  const windowData = data?.windows?.[period]
  const rows = useMemo(() => {
    const all = windowData?.rows ?? []
    const byType =
      filter === 'paid' ? all.filter((row) => row.paid) : filter === 'free' ? all.filter((row) => row.free) : all
    const kw = q.trim().toLowerCase()
    return kw ? byType.filter((row) => row.model.toLowerCase().includes(kw)) : byType
  }, [windowData, filter, q])

  const stats = useMemo(() => {
    let cacheSum = 0
    let cacheCount = 0
    let topCache = 0
    for (const row of rows) {
      const c = resolveCacheHit(row.model, cacheProbe, priceMap[row.model]?.cacheFallback)
      if (c && c.pct != null) {
        cacheSum += c.pct
        cacheCount += 1
        if (c.pct > topCache) topCache = c.pct
      }
    }
    return {
      fastest: rows[0]?.tps || 0,
      avgCache: cacheCount ? Math.round(cacheSum / cacheCount) : null,
      topCache: cacheCount ? topCache : null,
      measured: cacheCount,
    }
  }, [rows, cacheProbe, priceMap])

  const visibleRows = showAll ? rows : rows.slice(0, 24)

  return (
    <section id='speed-rank' className='astra-v-rank'>
      <div className='astra-v-rank-head'>
        <div>
          <h1>速度榜</h1>
          <p>按真实成功请求的输出速度排序</p>
        </div>
        <span className='astra-v-rank-updated'>
          <i />
          更新于 {data?.updated || '加载中'}
        </span>
      </div>

      <div className='astra-v-stat-strip'>
        <div className='astra-v-stat'>
          <small>当前最快</small>
          <b>{stats.fastest ? stats.fastest.toFixed(1) : '—'}<span>tok/s</span></b>
        </div>
        <div className='astra-v-stat'>
          <small>平均缓存 · {stats.measured} 个模型</small>
          <b className='grn'>{stats.avgCache != null ? `${stats.avgCache}` : '—'}<span>%</span></b>
        </div>
        <div className='astra-v-stat'>
          <small>有效样本</small>
          <b>{windowData?.total_samples ?? 0}<span>条</span></b>
        </div>
      </div>

      <div className='astra-v-rank-tabs'>
        <div className='astra-v-rtabs' role='tablist' aria-label='统计窗口'>
          {WINDOWS.map((item) => (
            <button
              key={item.key}
              type='button'
              role='tab'
              aria-selected={period === item.key}
              onClick={() => {
                setPeriod(item.key)
                setShowAll(false)
              }}
              className={cn(period === item.key && 'on')}
            >
              {item.label.replace('近 ', '')}
            </button>
          ))}
        </div>
        <input
          type='search'
          value={q}
          onChange={(e) => {
            setQ(e.target.value)
            setShowAll(false)
          }}
          placeholder='搜模型名，如 gpt / claude / deepseek'
          className='astra-v-rsearch'
          aria-label='搜索模型'
        />
        <div className='astra-v-rfilter' role='group' aria-label='线路范围'>
          {FILTERS.map((item) => (
            <button
              key={item.key}
              type='button'
              onClick={() => {
                setFilter(item.key)
                setShowAll(false)
              }}
              className={cn(filter === item.key && 'on')}
            >
              {item.label.replace('线路', '')}
            </button>
          ))}
        </div>
      </div>

      {error ? (
        <div className='astra-v-rank-empty'>速度数据暂时加载失败，请稍后再看。</div>
      ) : rows.length === 0 ? (
        <div className='astra-v-rank-empty'>当前窗口暂无足够的真实请求样本。</div>
      ) : (
        <>
          <div className='astra-v-rank-list'>
            {visibleRows.map((row) => {
              const isFree = Boolean(row.free) && !row.paid
              const rank = row.rank ?? 0
              const cache = resolveCacheHit(row.model, cacheProbe, priceMap[row.model]?.cacheFallback)
              const price = priceMap[row.model]
              return (
                <div key={`${row.model}-${rank}-${row.tps}`} className='astra-v-rrow'>
                  <span className={cn('astra-v-rnum', rank <= 3 && 'top')}>{rank || '-'}</span>
                  <div className='astra-v-rbody'>
                    <div className='astra-v-rname' title={row.model}>{row.model}</div>
                    <div className='astra-v-rmeta'>
                      <span>{row.vendor || 'AI'}</span>
                      <span className='astra-v-dot' />
                      {row.active === false ? (
                        <span className='astra-v-roff'>已下线 · 历史实测</span>
                      ) : (
                        <>
                          <span>{isFree ? '免费' : '付费'}</span>
                          {!isFree ? (
                            <>
                              <span className='astra-v-dot' />
                              <span>{formatInputPrice(price)}</span>
                            </>
                          ) : null}
                        </>
                      )}
                      <span className='astra-v-dot' />
                      <span>{row.samples} 条样本</span>
                      {cache ? (
                        <>
                          <span className='astra-v-dot' />
                          <span className={cn('cg', cache.low && 'cg-low')} title={cache.low ? '缓存命中低于 85%，实际费用可能高于估算' : undefined}>
                            {cache.low ? `! 低缓存${cache.pct != null ? ` ${cache.pct}%` : ''}` : `缓存 ${cache.pct}%`}
                          </span>
                        </>
                      ) : null}
                    </div>
                  </div>
                  <div className='astra-v-rspeed'>
                    <b>{row.tps.toFixed(1)}</b>
                    <small>tok/s</small>
                  </div>
                </div>
              )
            })}
          </div>
          {rows.length > 24 ? (
            <button
              type='button'
              onClick={() => setShowAll((v) => !v)}
              className='astra-v-rank-more'
            >
              {showAll ? '收起' : `展开全部 ${rows.length} 个模型`}
              <ChevronDown className={cn('size-3.5 transition-transform', showAll && 'rotate-180')} />
            </button>
          ) : null}
          <p className='astra-v-rank-foot'>
            每 60 秒更新 · 有 1 条成功样本即上榜，样本越多越可信；「已下线」为历史实测{stats.topCache != null ? ` · 最高缓存 ${stats.topCache}%` : ''}
          </p>
        </>
      )}
    </section>
  )
}
