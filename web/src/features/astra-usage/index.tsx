import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  ChevronLeft,
  ChevronRight,
  Inbox,
  RefreshCw,
  Search,
} from 'lucide-react'

import { SectionPageLayout } from '@/components/layout/components/section-page-layout'

import { DeveloperSubnav } from '@/features/astra-developer/subnav'
import { Skeleton } from '@/components/ui/skeleton'
import { Button } from '@/components/ui/button'
import { getFreshAuthHeaders } from '@/lib/api'
import { formatQuota } from '@/lib/format'

interface UsageLogItem {
  id: number
  created_at: number
  model_name?: string
  token_name?: string
  prompt_tokens?: number
  completion_tokens?: number
  quota?: number
  use_time?: number
  is_stream?: boolean
  group?: string
  content?: string
}

const PAGE_SIZE = 30

function fmtTime(ts: number) {
  const d = new Date(ts * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

export function SimpleUsageLogs() {
  const [items, setItems] = useState<UsageLogItem[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [kw, setKw] = useState('')

  const load = useCallback(async (p: number) => {
    setLoading(true)
    setError('')
    try {
      const headers = await getFreshAuthHeaders()
      const res = await fetch(`/api/log/self?p=${p}&page_size=${PAGE_SIZE}`, { headers })
      const j = (await res.json().catch(() => ({}))) as {
        success?: boolean
        message?: string
        data?: { items?: UsageLogItem[]; total?: number }
      }
      if (!res.ok || j.success === false) {
        setError(j.message || '读取用量记录失败')
        return
      }
      setItems(j.data?.items || [])
      setTotal(j.data?.total || 0)
    } catch {
      setError('网络异常，请稍后再试')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load(page)
  }, [load, page])

  const filtered = useMemo(() => {
    const q = kw.trim().toLowerCase()
    if (!q) return items
    return items.filter(
      (it) =>
        (it.model_name || '').toLowerCase().includes(q) ||
        (it.token_name || '').toLowerCase().includes(q)
    )
  }, [items, kw])

  const pageCost = useMemo(
    () => items.reduce((n, it) => n + (it.quota || 0), 0),
    [items]
  )
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>用量记录</SectionPageLayout.Title>
      <SectionPageLayout.Content>
      <div className='x6-page x6-usage'>
      <DeveloperSubnav />
      <header className='x6-page-head'>
        <div className='x6-page-head-main'>
          <span className='x6-kicker'>用量日志</span>
          <h1>调用记录</h1>
          <p>查看每次模型调用的模型、令牌、token、费用和耗时；支持按当前页筛选核对。</p>
        </div>
        <div className='x6-page-head-actions'>
          <Button type='button' size='sm' variant='outline' onClick={() => void load(page)} disabled={loading} className='gap-1.5'>
            <RefreshCw className={`size-3.5 ${loading ? 'animate-spin' : ''}`} />
            刷新
          </Button>
        </div>
      </header>

      <div className='x6-inline-stats' aria-label='用量概览'>
        <span><b>{loading && items.length === 0 ? '…' : filtered.length}</b> 本页调用</span>
        <span><b>{formatQuota(pageCost)}</b> 本页花费</span>
        <span><b>{total.toLocaleString()}</b> 累计记录</span>
      </div>

      <section className='x6-toolbar x6-usage-toolbar'>
        <div className='x6-search'>
          <Search className='text-muted-foreground h-4 w-4' />
          <input
            value={kw}
            onChange={(e) => setKw(e.target.value)}
            placeholder='按模型名或令牌名筛选当前页'
            className='w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground'
          />
          {kw ? (
            <button type='button' onClick={() => setKw('')} className='text-muted-foreground hover:text-foreground shrink-0 text-xs'>
              清空
            </button>
          ) : null}
        </div>
      </section>

      <section className='x6-card x6-usage-list'>
        {error ? (
          <div className='x6-empty'>
            <div className='text-sm text-red-500'>{error}</div>
            <Button type='button' size='sm' variant='outline' className='mt-2' onClick={() => void load(page)}>重试</Button>
          </div>
        ) : loading && items.length === 0 ? (
          <div className='x6-usage-skeleton'>
            {[0, 1, 2, 3].map((i) => (
              <div key={i} className='space-y-2 px-4 py-3.5'>
                <Skeleton className='h-3.5 w-2/5' />
                <Skeleton className='h-3 w-4/5' />
              </div>
            ))}
          </div>
        ) : filtered.length === 0 ? (
          <div className='x6-empty'>
            <Inbox className='mx-auto h-7 w-7' />
            <h2>{kw ? '当前页没有匹配的记录' : '还没有调用记录'}</h2>
            <p>{kw ? '试试换成模型名的关键片段。' : '创建 API 密钥并发起第一次调用后，明细会出现在这里。'}</p>
            {!kw && (
              <Button type='button' variant='outline' size='sm' onClick={() => { window.location.href = '/developer/playground' }}>去调试台发一次请求</Button>
            )}
          </div>
        ) : (
          <>
            <div className='x6-usage-head' aria-hidden='true'>
              <span>时间</span>
              <span>模型 / 令牌</span>
              <span>Tokens（入 / 出）</span>
              <span>花费</span>
              <span>耗时</span>
            </div>
            <div className='x6-usage-rows'>
              {filtered.map((it) => (
                <div key={it.id} className='x6-usage-row'>
                  <span className='x6-usage-time'>{fmtTime(it.created_at)}</span>
                  <span className='min-w-0'>
                    <span className='x6-usage-model'>
                      <span className='truncate font-mono'>{it.model_name || '—'}</span>
                      {it.is_stream ? <em>流式</em> : null}
                    </span>
                    <span className='x6-usage-token'>
                      {it.token_name || '默认令牌'}{it.group ? ` · ${it.group}` : ''}
                    </span>
                  </span>
                  <span className='x6-usage-cell' data-label='Tokens'>
                    {(it.prompt_tokens || 0).toLocaleString()} / {(it.completion_tokens || 0).toLocaleString()}
                  </span>
                  <span className='x6-usage-cell x6-usage-cost' data-label='花费'>
                    {formatQuota(it.quota || 0)}
                  </span>
                  <span className='x6-usage-cell' data-label='耗时'>
                    {it.use_time ? `${it.use_time}s` : '—'}
                  </span>
                </div>
              ))}
            </div>
          </>
        )}
      </section>

      {totalPages > 1 && (
        <div className='x6-pagination'>
          <span>第 {page} / {totalPages} 页</span>
          <div>
            <Button type='button' size='sm' variant='outline' disabled={page <= 1 || loading} onClick={() => setPage((p) => Math.max(1, p - 1))} className='gap-1'>
              <ChevronLeft className='size-3.5' />上一页
            </Button>
            <Button type='button' size='sm' variant='outline' disabled={page >= totalPages || loading} onClick={() => setPage((p) => Math.min(totalPages, p + 1))} className='gap-1'>
              下一页<ChevronRight className='size-3.5' />
            </Button>
          </div>
        </div>
      )}
      </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
