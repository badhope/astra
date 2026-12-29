// Astra: 管理后台工单处理台。
import { Loader2, RefreshCw, Send } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { cn } from '@/lib/utils'

type Ticket = {
  id: number
  user_id: number
  username: string
  subject: string
  category: string
  category_name?: string
  status: string
  created_at: number
  updated_at: number
  last_reply_by?: string
  messages?: Array<{ id: number; author: string; content: string; created_at: number }>
}
const STATUSES = [
  { value: '', label: '全部' },
  { value: 'open', label: '待处理' },
  { value: 'processing', label: '处理中' },
  { value: 'resolved', label: '已解决' },
  { value: 'closed', label: '已关闭' },
]
const STATUS_LABEL: Record<string, string> = { open: '待处理', processing: '处理中', resolved: '已解决', closed: '已关闭' }
const STATUS_STYLE: Record<string, string> = {
  open: 'bg-sky-500/10 text-sky-600 dark:text-sky-400',
  processing: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
  resolved: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400',
  closed: 'bg-muted text-muted-foreground',
}
function unwrap(res: any) {
  const body = res?.data ?? res
  return body?.data ?? body
}
function errText(e: any, fallback: string) {
  return e?.response?.data?.message || e?.message || fallback
}
function fmtTime(sec?: number) {
  if (!sec) return '—'
  const d = new Date(sec * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

export function TicketsTab() {
  const [status, setStatus] = useState('')
  const [list, setList] = useState<Ticket[]>([])
  const [loading, setLoading] = useState(true)
  const [activeId, setActiveId] = useState<number | null>(null)
  const [detail, setDetail] = useState<Ticket | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [reply, setReply] = useState('')
  const [sending, setSending] = useState(false)
  const [updating, setUpdating] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get('/api/astra/admin/tickets', { params: status ? { status } : {} })
      const data = unwrap(res)
      setList(Array.isArray(data) ? data : [])
    } catch (e) {
      toast.error(`读取工单失败：${  errText(e, '请求失败')}`)
    } finally {
      setLoading(false)
    }
  }, [status])

  useEffect(() => {
    void load()
  }, [load])

  const open = async (id: number) => {
    setActiveId(id)
    setDetailLoading(true)
    try {
      const res = await api.get(`/api/astra/admin/tickets/${id}`)
      setDetail(unwrap(res) as Ticket)
      setReply('')
    } catch (e) {
      toast.error(`读取工单详情失败：${  errText(e, '请求失败')}`)
    } finally {
      setDetailLoading(false)
    }
  }

  const refreshDetail = async (id: number) => {
    const res = await api.get(`/api/astra/admin/tickets/${id}`)
    setDetail(unwrap(res) as Ticket)
  }

  const sendReply = async () => {
    if (!detail || !reply.trim()) return
    setSending(true)
    try {
      const res = await api.post(`/api/astra/admin/tickets/${detail.id}/reply`, { content: reply.trim() })
      const body = res?.data ?? res
      if (body?.success === false) {
        toast.error(body?.message || '回复失败')
        return
      }
      setDetail(unwrap(res) as Ticket)
      setReply('')
      toast.success('已回复')
      void load()
    } catch (e) {
      toast.error(`回复失败：${  errText(e, '请求失败')}`)
    } finally {
      setSending(false)
    }
  }

  const changeStatus = async (next: string) => {
    if (!detail || next === detail.status) return
    setUpdating(true)
    try {
      const res = await api.patch(`/api/astra/admin/tickets/${detail.id}`, { status: next })
      const body = res?.data ?? res
      if (body?.success === false) {
        toast.error(body?.message || '更新状态失败')
        return
      }
      await refreshDetail(detail.id)
      toast.success(`工单已标记为「${STATUS_LABEL[next] || next}」`)
      void load()
    } catch (e) {
      toast.error(`更新状态失败：${  errText(e, '请求失败')}`)
    } finally {
      setUpdating(false)
    }
  }

  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap gap-1.5'>
          {STATUSES.map((s) => (
            <button
              key={s.value || 'all'}
              type='button'
              onClick={() => setStatus(s.value)}
              className={cn(
                'rounded-lg border px-2.5 py-1.5 text-xs transition-colors',
                status === s.value ? 'border-primary bg-primary/10 text-primary' : 'hover:bg-accent'
              )}
            >
              {s.label}
            </button>
          ))}
        </div>
        <Button size='sm' variant='outline' onClick={() => void load()} disabled={loading}>
          <RefreshCw className={cn('mr-1.5 size-3.5', loading && 'animate-spin')} />
          刷新
        </Button>
      </div>

      <div className='grid gap-4 lg:grid-cols-[minmax(0,0.9fr)_minmax(0,1.1fr)]'>
        <div className='rounded-xl border'>
          <div className='border-b px-4 py-3 text-sm font-semibold'>工单列表 · {list.length}</div>
          <div className='max-h-[640px] divide-y overflow-y-auto'>
            {loading ? (
              <div className='text-muted-foreground px-4 py-12 text-center text-sm'>加载中…</div>
            ) : list.length === 0 ? (
              <div className='text-muted-foreground px-4 py-12 text-center text-sm'>暂无工单</div>
            ) : (
              list.map((t) => (
                <button
                  key={t.id}
                  type='button'
                  onClick={() => void open(t.id)}
                  className={cn(
                    'block w-full px-4 py-3 text-left transition-colors hover:bg-accent/60',
                    activeId === t.id && 'bg-accent/70'
                  )}
                >
                  <div className='flex items-start justify-between gap-2'>
                    <div className='min-w-0'>
                      <div className='flex items-center gap-1.5'>
                        <span className='font-mono text-xs text-muted-foreground'>#{t.id}</span>
                        <span className='truncate text-sm font-medium'>{t.subject}</span>
                      </div>
                      <div className='text-muted-foreground mt-1 flex flex-wrap gap-x-2 text-[11px]'>
                        <span>{t.username || `用户#${t.user_id}`}</span>
                        <span>{t.category_name || t.category}</span>
                        <span>{fmtTime(t.updated_at)}</span>
                      </div>
                    </div>
                    <span className={cn('shrink-0 rounded-full px-2 py-0.5 text-[11px] font-medium', STATUS_STYLE[t.status] || STATUS_STYLE.closed)}>
                      {STATUS_LABEL[t.status] || t.status}
                    </span>
                  </div>
                </button>
              ))
            )}
          </div>
        </div>

        <div className='rounded-xl border'>
          {!activeId ? (
            <div className='text-muted-foreground px-4 py-20 text-center text-sm'>从左侧选择一个工单查看详情</div>
          ) : detailLoading || !detail ? (
            <div className='text-muted-foreground px-4 py-20 text-center text-sm'>加载中…</div>
          ) : (
            <div>
              <div className='flex flex-wrap items-start justify-between gap-3 border-b px-4 py-3'>
                <div className='min-w-0'>
                  <div className='flex flex-wrap items-center gap-2'>
                    <span className='font-mono text-xs text-muted-foreground'>#{detail.id}</span>
                    <div className='text-sm font-semibold'>{detail.subject}</div>
                  </div>
                  <div className='text-muted-foreground mt-1 text-[11px]'>
                    {detail.username || `用户#${detail.user_id}`} · {detail.category_name || detail.category} · 创建于 {fmtTime(detail.created_at)}
                  </div>
                </div>
                <div className='flex flex-wrap gap-1.5'>
                  {['open', 'processing', 'resolved', 'closed'].map((s) => (
                    <button
                      key={s}
                      type='button'
                      disabled={updating || detail.status === s}
                      onClick={() => void changeStatus(s)}
                      className={cn(
                        'rounded-md border px-2 py-1 text-[11px] transition-colors disabled:opacity-60',
                        detail.status === s ? 'border-primary bg-primary/10 text-primary' : 'hover:bg-accent'
                      )}
                    >
                      {STATUS_LABEL[s]}
                    </button>
                  ))}
                </div>
              </div>
              <div className='max-h-[420px] space-y-2.5 overflow-y-auto p-4'>
                {(detail.messages || []).map((m) => (
                  <div
                    key={m.id}
                    className={cn(
                      'rounded-lg border p-3',
                      m.author === 'admin' ? 'border-primary/20 bg-primary/[0.04]' : 'bg-background/40'
                    )}
                  >
                    <div className='text-muted-foreground flex items-center justify-between text-[11px]'>
                      <span className='font-medium text-foreground'>{m.author === 'admin' ? '客服 / 管理员' : `用户 ${detail.username || `#${detail.user_id}`}`}</span>
                      <span>{fmtTime(m.created_at)}</span>
                    </div>
                    <div className='mt-1.5 whitespace-pre-wrap break-words text-sm leading-6'>{m.content}</div>
                  </div>
                ))}
              </div>
              {detail.status === 'closed' ? (
                <div className='text-muted-foreground border-t px-4 py-4 text-center text-xs'>
                  工单已关闭；将状态切回「待处理」或「处理中」后才能继续回复。
                </div>
              ) : (
                <div className='border-t p-4'>
                  <textarea
                    value={reply}
                    onChange={(e) => setReply(e.target.value)}
                    rows={3}
                    maxLength={5000}
                    placeholder='输入回复内容…'
                    className='bg-background w-full rounded-md border px-3 py-2 text-sm leading-relaxed'
                  />
                  <div className='mt-2 flex justify-end'>
                    <Button size='sm' disabled={sending || !reply.trim()} onClick={() => void sendReply()}>
                      {sending ? <Loader2 className='mr-1.5 size-3.5 animate-spin' /> : <Send className='mr-1.5 size-3.5' />}
                      发送回复
                    </Button>
                  </div>
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
