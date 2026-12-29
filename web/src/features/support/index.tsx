// Astra: 客服工单。登录用户可提交/查看/回复自己的工单；管理员在后台「工单」页处理。
import {
  ArrowLeft,
  CheckCircle2,
  Clock3,
  LifeBuoy,
  Loader2,
  MessageSquarePlus,
  Send,
  ShieldCheck,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { toast } from 'sonner'

import { PublicLayout } from '@/components/layout/components/public-layout'
import { PageTransition } from '@/components/page-transition'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

type Ticket = {
  id: number
  subject: string
  category: string
  category_name?: string
  status: string
  status_name?: string
  created_at: number
  updated_at: number
  last_reply_at?: number
  last_reply_by?: string
  closed_at?: number
  messages?: TicketMessage[]
}
type TicketMessage = {
  id: number
  author: string
  content: string
  created_at: number
}

const CATEGORIES = [
  { value: 'payment', label: '充值与订单' },
  { value: 'api', label: 'API 与模型' },
  { value: 'account', label: '账号与登录' },
  { value: 'bug', label: '功能异常' },
  { value: 'other', label: '其他问题' },
]

const STATUS_STYLE: Record<string, string> = {
  open: 'bg-sky-500/10 text-sky-700 dark:text-sky-400',
  processing: 'bg-amber-500/10 text-amber-700 dark:text-amber-400',
  resolved: 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400',
  closed: 'bg-muted text-muted-foreground',
}
const STATUS_LABEL: Record<string, string> = {
  open: '待处理',
  processing: '处理中',
  resolved: '已解决',
  closed: '已关闭',
}

function unwrap(res: any) {
  const body = res?.data ?? res
  return body?.data ?? body
}
function errText(e: any, fallback: string) {
  return e?.response?.data?.message || e?.response?.data?.data || e?.message || fallback
}
function fmtTime(sec?: number) {
  if (!sec) return '—'
  const d = new Date(sec * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

export function SupportPage() {
  const user = useAuthStore((s) => s.auth.user)
  const [tickets, setTickets] = useState<Ticket[]>([])
  const [loading, setLoading] = useState(true)
  const [view, setView] = useState<'list' | 'new' | 'detail'>('list')
  const [detail, setDetail] = useState<Ticket | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)

  const [subject, setSubject] = useState('')
  const [category, setCategory] = useState('payment')
  const [content, setContent] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [reply, setReply] = useState('')
  const [replying, setReplying] = useState(false)

  const loadTickets = useCallback(async () => {
    if (!user?.id) {
      setLoading(false)
      return
    }
    setLoading(true)
    try {
      const res = await api.get('/api/astra/tickets')
      const list = unwrap(res)
      setTickets(Array.isArray(list) ? list : [])
    } catch (e) {
      toast.error(errText(e, '读取工单列表失败'))
    } finally {
      setLoading(false)
    }
  }, [user?.id])

  useEffect(() => {
    void loadTickets()
  }, [loadTickets])

  const openTicket = async (id: number) => {
    setView('detail')
    setDetailLoading(true)
    try {
      const res = await api.get(`/api/astra/tickets/${id}`)
      setDetail(unwrap(res) as Ticket)
    } catch (e) {
      toast.error(errText(e, '读取工单详情失败'))
      setView('list')
    } finally {
      setDetailLoading(false)
    }
  }

  const createTicket = async () => {
    if (!subject.trim()) {
      toast.error('请填写工单标题')
      return
    }
    if (!content.trim()) {
      toast.error('请描述遇到的问题')
      return
    }
    setSubmitting(true)
    try {
      const res = await api.post('/api/astra/tickets', {
        subject: subject.trim(),
        category,
        content: content.trim(),
      })
      const body = res?.data ?? res
      if (body?.success === false) {
        toast.error(body?.message || '提交工单失败')
        return
      }
      const created = unwrap(res) as Ticket
      toast.success('工单已提交，客服会尽快回复')
      setSubject('')
      setContent('')
      setCategory('payment')
      setDetail(created)
      setView('detail')
      void loadTickets()
    } catch (e) {
      toast.error(errText(e, '提交工单失败'))
    } finally {
      setSubmitting(false)
    }
  }

  const sendReply = async () => {
    if (!detail || !reply.trim()) return
    setReplying(true)
    try {
      const res = await api.post(`/api/astra/tickets/${detail.id}/reply`, { content: reply.trim() })
      const body = res?.data ?? res
      if (body?.success === false) {
        toast.error(body?.message || '回复失败')
        return
      }
      setDetail(unwrap(res) as Ticket)
      setReply('')
      void loadTickets()
    } catch (e) {
      toast.error(errText(e, '回复失败'))
    } finally {
      setReplying(false)
    }
  }

  return (
    <PublicLayout showMainContainer={false}>
      <PageTransition className='cosmic-card cosmic-doc-sheet mx-auto mt-2 w-full max-w-[1000px] px-4 pb-10 pt-20 sm:mt-6 sm:px-7 sm:pt-11 lg:px-9'>
        <header className='mb-6 flex items-start justify-between gap-3 border-b border-border/60 pb-5'>
          <div className='min-w-0 flex-1 space-y-2'>
            <div className='flex flex-wrap items-center gap-2 text-[11px] font-semibold tracking-[0.12em] text-primary uppercase'>
              <span>ASTRA SUPPORT</span>
              <span className='h-1 w-1 rounded-full bg-primary/40' />
              <span className='text-muted-foreground/70'>工单</span>
            </div>
            <h1 className='text-2xl font-bold tracking-tight text-[var(--cos-ink)] sm:text-[32px] sm:leading-tight'>
              客服工单
            </h1>
            <p className='max-w-2xl text-sm leading-6 text-muted-foreground text-pretty'>
              充值到账、订单查询、Key 与接口异常都可以在这里留言；管理员回复会直接出现在工单里。
            </p>
          </div>
          <Link
            to='/'
            className='inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-border/60 bg-card/70 px-3 py-1.5 text-xs text-muted-foreground shadow-sm transition-colors hover:border-primary/35 hover:text-foreground'
          >
            <ArrowLeft className='size-4' />
            返回首页
          </Link>
        </header>

        {!user?.id ? (
          <div className='rounded-2xl border border-border/60 bg-card/70 p-6 text-center shadow-sm sm:p-10'>
            <LifeBuoy className='mx-auto size-8 text-primary' />
            <div className='mt-3 text-lg font-semibold'>登录后提交工单</div>
            <p className='mx-auto mt-1.5 max-w-md text-sm leading-6 text-muted-foreground'>
              为了核对账户和充值订单，工单需要登录后提交；工单记录会绑定到你的账号，方便随时查看处理进度。
            </p>
            <div className='mt-4 flex flex-wrap justify-center gap-2'>
              <Link
                to='/sign-in'
                className='inline-flex items-center rounded-lg bg-primary px-4 py-2 text-sm font-medium text-primary-foreground shadow-sm transition-colors hover:bg-primary/90'
              >
                去登录
              </Link>
              <Link
                to='/help'
                className='inline-flex items-center rounded-lg border border-border bg-card px-4 py-2 text-sm transition-colors hover:bg-accent'
              >
                先看帮助中心
              </Link>
            </div>
          </div>
        ) : view === 'list' ? (
          <div className='space-y-4'>
            <div className='flex items-center justify-between gap-3'>
              <div className='text-sm text-muted-foreground'>
                {tickets.length > 0 ? `我的工单 · ${tickets.length} 个` : '还没有提交过工单'}
              </div>
              <Button size='sm' onClick={() => setView('new')}>
                <MessageSquarePlus className='mr-1.5 size-4' />
                新建工单
              </Button>
            </div>
            {loading ? (
              <div className='text-muted-foreground py-14 text-center text-sm'>加载中…</div>
            ) : tickets.length === 0 ? (
              <div className='rounded-2xl border border-border/60 bg-card/70 p-8 text-center shadow-sm'>
                <LifeBuoy className='mx-auto size-7 text-muted-foreground/70' />
                <div className='mt-3 text-base font-medium'>需要帮助时，提交一个工单</div>
                <p className='mx-auto mt-1.5 max-w-md text-xs leading-5 text-muted-foreground'>
                  写清楚问题、时间、订单号或报错信息，可以更快定位；紧急问题也可以到 QQ 群联系管理员。
                </p>
                <Button size='sm' className='mt-4' onClick={() => setView('new')}>
                  新建工单
                </Button>
              </div>
            ) : (
              <div className='space-y-2.5'>
                {tickets.map((t) => (
                  <button
                    key={t.id}
                    type='button'
                    onClick={() => void openTicket(t.id)}
                    className='block w-full rounded-2xl border border-border/60 bg-card/70 p-4 text-left shadow-sm transition-colors hover:border-primary/40 hover:bg-card'
                  >
                    <div className='flex flex-wrap items-start justify-between gap-2'>
                      <div className='flex min-w-0 items-center gap-2'>
                        <span className='font-mono text-xs text-muted-foreground'>#{t.id}</span>
                        <span className='truncate text-sm font-medium'>{t.subject}</span>
                      </div>
                      <span className={cn('shrink-0 rounded-full px-2 py-0.5 text-[11px] font-medium', STATUS_STYLE[t.status] || STATUS_STYLE.closed)}>
                        {STATUS_LABEL[t.status] || t.status_name || t.status}
                      </span>
                    </div>
                    <div className='mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground'>
                      <span>{t.category_name || t.category}</span>
                      <span>创建 {fmtTime(t.created_at)}</span>
                      <span>更新 {fmtTime(t.updated_at)}</span>
                      <span>{t.last_reply_by === 'admin' ? '客服已回复' : '等待客服回复'}</span>
                    </div>
                  </button>
                ))}
              </div>
            )}
          </div>
        ) : view === 'new' ? (
          <div className='rounded-2xl border border-border/60 bg-card/70 p-4 shadow-sm sm:p-6'>
            <div className='flex items-center justify-between gap-2'>
              <div className='text-base font-semibold'>新建工单</div>
              <button type='button' onClick={() => setView('list')} className='text-xs text-muted-foreground hover:text-foreground'>
                返回列表
              </button>
            </div>
            <div className='mt-4 space-y-4'>
              <div>
                <label className='mb-1.5 block text-xs font-medium'>问题类型</label>
                <div className='flex flex-wrap gap-2'>
                  {CATEGORIES.map((c) => (
                    <button
                      key={c.value}
                      type='button'
                      onClick={() => setCategory(c.value)}
                      className={cn(
                        'rounded-lg border px-3 py-1.5 text-xs transition-colors',
                        category === c.value
                          ? 'border-primary bg-primary/10 text-primary'
                          : 'hover:border-primary/40 hover:bg-primary/5'
                      )}
                    >
                      {c.label}
                    </button>
                  ))}
                </div>
              </div>
              <div>
                <label className='mb-1.5 block text-xs font-medium'>标题</label>
                <Input
                  value={subject}
                  onChange={(e) => setSubject(e.target.value)}
                  maxLength={120}
                  placeholder='一句话说明问题，例如：支付宝充值 50 元未到账'
                />
              </div>
              <div>
                <label className='mb-1.5 block text-xs font-medium'>问题描述</label>
                <textarea
                  value={content}
                  onChange={(e) => setContent(e.target.value)}
                  rows={7}
                  maxLength={5000}
                  placeholder='请写明发生时间、订单号、模型名、报错内容或操作步骤；不要粘贴完整 API Key。'
                  className='bg-background w-full rounded-md border px-3 py-2 text-sm leading-relaxed'
                />
                <div className='mt-1 text-right text-[11px] text-muted-foreground'>{content.length} / 5000</div>
              </div>
              <div className='flex items-center justify-between gap-3'>
                <div className='flex items-start gap-1.5 text-[11px] leading-4 text-muted-foreground'>
                  <ShieldCheck className='mt-0.5 size-3.5 shrink-0' />
                  请勿提交密码、完整 API Key 或支付验证码。
                </div>
                <Button onClick={() => void createTicket()} disabled={submitting}>
                  {submitting ? <Loader2 className='mr-1.5 size-4 animate-spin' /> : null}
                  提交工单
                </Button>
              </div>
            </div>
          </div>
        ) : (
          <div className='space-y-4'>
            <button
              type='button'
              onClick={() => {
                setView('list')
                setDetail(null)
                void loadTickets()
              }}
              className='inline-flex items-center gap-1.5 text-xs text-muted-foreground hover:text-foreground'
            >
              <ArrowLeft className='size-3.5' />
              返回工单列表
            </button>
            {detailLoading || !detail ? (
              <div className='text-muted-foreground py-14 text-center text-sm'>加载中…</div>
            ) : (
              <div className='rounded-2xl border border-border/60 bg-card/70 shadow-sm'>
                <div className='border-b border-border/60 p-4 sm:p-5'>
                  <div className='flex flex-wrap items-start justify-between gap-2'>
                    <div className='min-w-0'>
                      <div className='flex flex-wrap items-center gap-2'>
                        <span className='font-mono text-xs text-muted-foreground'>#{detail.id}</span>
                        <h2 className='text-base font-semibold'>{detail.subject}</h2>
                      </div>
                      <div className='mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground'>
                        <span>{detail.category_name || detail.category}</span>
                        <span>创建 {fmtTime(detail.created_at)}</span>
                      </div>
                    </div>
                    <span className={cn('shrink-0 rounded-full px-2.5 py-1 text-xs font-medium', STATUS_STYLE[detail.status] || STATUS_STYLE.closed)}>
                      {STATUS_LABEL[detail.status] || detail.status_name || detail.status}
                    </span>
                  </div>
                </div>
                <div className='space-y-3 p-4 sm:p-5'>
                  {(detail.messages || []).map((m) => (
                    <div
                      key={m.id}
                      className={cn(
                        'rounded-xl border p-3.5',
                        m.author === 'admin'
                          ? 'border-primary/20 bg-primary/[0.04]'
                          : 'border-border/60 bg-background/40'
                      )}
                    >
                      <div className='flex items-center justify-between gap-2 text-[11px] text-muted-foreground'>
                        <span className='inline-flex items-center gap-1.5 font-medium text-foreground'>
                          {m.author === 'admin' ? <CheckCircle2 className='size-3.5 text-primary' /> : <Clock3 className='size-3.5' />}
                          {m.author === 'admin' ? '客服回复' : '我'}
                        </span>
                        <span>{fmtTime(m.created_at)}</span>
                      </div>
                      <div className='mt-2 whitespace-pre-wrap break-words text-sm leading-6'>{m.content}</div>
                    </div>
                  ))}
                </div>
                {detail.status === 'closed' ? (
                  <div className='border-t border-border/60 p-4 text-center text-xs text-muted-foreground sm:p-5'>
                    该工单已关闭。如果问题仍未解决，请新建一个工单。
                  </div>
                ) : (
                  <div className='border-t border-border/60 p-4 sm:p-5'>
                    <textarea
                      value={reply}
                      onChange={(e) => setReply(e.target.value)}
                      rows={3}
                      maxLength={5000}
                      placeholder='补充说明或回复客服…'
                      className='bg-background w-full rounded-md border px-3 py-2 text-sm leading-relaxed'
                    />
                    <div className='mt-2 flex justify-end'>
                      <Button size='sm' onClick={() => void sendReply()} disabled={replying || !reply.trim()}>
                        {replying ? <Loader2 className='mr-1.5 size-4 animate-spin' /> : <Send className='mr-1.5 size-3.5' />}
                        发送回复
                      </Button>
                    </div>
                  </div>
                )}
              </div>
            )}
          </div>
        )}
      </PageTransition>
    </PublicLayout>
  )
}
