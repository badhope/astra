import { useEffect, useState } from 'react'

import { useAuthStore } from '@/stores/auth-store'

// /api/free/stats 需要 access_token 查询参数，先静默刷新拿短期 token
async function fetchFreeStats() {
  const refresh = await fetch('/api/user/auth/refresh', {
    signal: AbortSignal.timeout(8000),
    method: 'POST',
    credentials: 'include',
  })
  if (!refresh.ok) return null
  const r = await refresh.json()
  const token = r?.data?.access_token || r?.access_token
  if (!token) return null
  const res = await fetch('/api/free/stats', {
    headers: { Authorization: `Bearer ${  token}` },
  })
  if (!res.ok) return null
  return res.json()
}

export function FreeStats() {
  const { auth } = useAuthStore()
  const [d, setD] = useState<null | {
    calls: number
    tokens: number
    saved_cny: number
    detail?: { model: string; calls: number; tokens: number; saved: number }[]
  }>(null)
  const [state, setState] = useState<'idle' | 'loading' | 'error' | 'guest'>('idle')

  useEffect(() => {
    if (!auth?.user) {
      setState('guest')
      return
    }
    setState('loading')
    fetchFreeStats()
      .then((x) => {
        if (!x) {
          setState('error')
          return
        }
        setD(x)
        setState('idle')
      })
      .catch(() => setState('error'))
  }, [auth?.user])

  if (state === 'guest') return null

  return (
    <div className='my-6 rounded-xl border p-4'>
      <div className='mb-3 text-sm font-medium'>我的免费使用记录</div>
      {state === 'loading' ? (
        <div className='text-muted-foreground text-sm'>加载中…</div>
      ) : state === 'error' || !d ? (
        <div className='text-muted-foreground text-sm'>暂时读取不到统计，稍后刷新。</div>
      ) : (
        <div className='grid grid-cols-3 gap-3 text-center'>
          <div>
            <div className='text-lg font-semibold'>{d.calls}</div>
            <div className='text-muted-foreground text-xs'>累计调用</div>
          </div>
          <div>
            <div className='text-lg font-semibold'>{(d.tokens || 0).toLocaleString()}</div>
            <div className='text-muted-foreground text-xs'>tokens</div>
          </div>
          <div>
            <div className='text-lg font-semibold'>¥{Number(d.saved_cny || 0).toFixed(2)}</div>
            <div className='text-muted-foreground text-xs'>按原价折算已省</div>
          </div>
        </div>
      )}
    </div>
  )
}
