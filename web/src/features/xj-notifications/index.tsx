import {
  AlertTriangle,
  Bell,
  Check,
  CheckCheck,
  ChevronRight,
  Inbox,
  Loader2,
  MessageSquare,
  RefreshCw,
  Trash2,
  UserPlus,
  XCircle,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout/components/section-page-layout'
import { Button } from '@/components/ui/button'
import { openExternalUrl } from '@/lib/open-external-url'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import { agentJson } from '@/features/xj-chat/agent-json'

import { PushToggle } from './push-toggle'

type NotificationItem = {
  id: number
  kind: string
  title: string
  content: string
  link: string
  task_id: number
  read_at: number
  created_at: number
}

type NotificationListData = {
  items: NotificationItem[]
  unread_count: number
  has_more: boolean
}

type ReadResult = {
  id?: number
  changed?: boolean
  deleted?: boolean
  updated?: number
  unread_count: number
}

const NOTIFY_EVENT = 'xj-notifications-changed'

const KIND_META: Record<string, { label: string; icon: typeof Bell; tone: string }> = {
  task_done: { label: '任务完成', icon: Check, tone: 'text-emerald-600 bg-emerald-500/10' },
  task_failed: { label: '任务失败', icon: XCircle, tone: 'text-rose-600 bg-rose-500/10' },
  task_stopped: { label: '任务停止', icon: XCircle, tone: 'text-muted-foreground bg-muted' },
  task_approval: { label: '等待审批', icon: AlertTriangle, tone: 'text-amber-600 bg-amber-500/10' },
  task_question: { label: '等待补充', icon: MessageSquare, tone: 'text-sky-600 bg-sky-500/10' },
  task_comment: { label: '任务评论', icon: MessageSquare, tone: 'text-teal-600 bg-teal-500/10' },
  task_mention: { label: '任务 @ 提醒', icon: MessageSquare, tone: 'text-amber-600 bg-amber-500/10' },
  ticket_reply: { label: '工单回复', icon: MessageSquare, tone: 'text-indigo-600 bg-indigo-500/10' },
  team_joined: { label: '团队邀请', icon: UserPlus, tone: 'text-violet-600 bg-violet-500/10' },
  queue_alert: { label: '系统告警', icon: AlertTriangle, tone: 'text-rose-600 bg-rose-500/10' },
  queue_resolved: { label: '告警恢复', icon: CheckCheck, tone: 'text-emerald-600 bg-emerald-500/10' },
}

function notifyBell() {
  window.dispatchEvent(new Event(NOTIFY_EVENT))
}

function relativeTime(ts?: number) {
  if (!ts) return ''
  const mins = Math.max(0, Math.floor(Date.now() / 1000 - ts) / 60)
  if (mins < 1) return '刚刚'
  if (mins < 60) return `${Math.floor(mins)} 分钟前`
  const hours = mins / 60
  if (hours < 24) return `${Math.floor(hours)} 小时前`
  const days = hours / 24
  if (days < 7) return `${Math.floor(days)} 天前`
  const d = new Date(ts * 1000)
  return `${d.getMonth() + 1} 月 ${d.getDate()} 日 ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

function fullTime(ts?: number) {
  if (!ts) return ''
  const d = new Date(ts * 1000)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

export function NotificationBell() {
  const user = useAuthStore((s) => s.auth.user)
  const [unread, setUnread] = useState(0)

  const refresh = useCallback(async () => {
    if (!user?.id) {
      setUnread(0)
      return
    }
    const r = await agentJson<{ unread_count: number }>('/api/xj/notifications/unread-count')
    if (r.ok && r.data) setUnread(Math.max(0, Number(r.data.unread_count || 0)))
  }, [user?.id])

  useEffect(() => {
    if (!user?.id) {
      setUnread(0)
      return
    }
    void refresh()
    const timer = window.setInterval(() => void refresh(), 30000)
    const onFocus = () => void refresh()
    const onChanged = () => void refresh()
    window.addEventListener('focus', onFocus)
    window.addEventListener(NOTIFY_EVENT, onChanged)
    return () => {
      window.clearInterval(timer)
      window.removeEventListener('focus', onFocus)
      window.removeEventListener(NOTIFY_EVENT, onChanged)
    }
  }, [refresh, user?.id])

  if (!user?.id) return null
  return (
    <a
      href='/notifications'
      className={cn('xjv-notify-btn', unread > 0 && 'has-unread')}
      aria-label={unread > 0 ? `通知中心，${unread} 条未读` : '通知中心'}
      title={unread > 0 ? `${unread} 条未读通知` : '通知中心'}
    >
      <Bell className='h-4 w-4' />
      {unread > 0 ? <span className='xjv-notify-badge'>{unread > 99 ? '99+' : unread}</span> : null}
    </a>
  )
}

export function NotificationsPage() {
  const user = useAuthStore((s) => s.auth.user)
  const [items, setItems] = useState<NotificationItem[]>([])
  const [unread, setUnread] = useState(0)
  const [hasMore, setHasMore] = useState(false)
  const [unreadOnly, setUnreadOnly] = useState(false)
  const [loading, setLoading] = useState(true)
  const [loadingMore, setLoadingMore] = useState(false)
  const [markingAll, setMarkingAll] = useState(false)
  const [busyId, setBusyId] = useState<number | null>(null)

  const fetchPage = useCallback(
    async (onlyUnread: boolean, beforeId?: number) => {
      const params = new URLSearchParams({ limit: '20' })
      if (onlyUnread) params.set('unread', '1')
      if (beforeId && beforeId > 0) params.set('before_id', String(beforeId))
      return agentJson<NotificationListData>(`/api/xj/notifications?${params.toString()}`)
    },
    []
  )

  const loadFirst = useCallback(
    async (onlyUnread: boolean) => {
      if (!user?.id) {
        setLoading(false)
        return
      }
      setLoading(true)
      try {
        const r = await fetchPage(onlyUnread)
        if (!r.ok || !r.data) {
          toast.error(r.message || '读取通知失败')
          return
        }
        setItems(Array.isArray(r.data.items) ? r.data.items : [])
        setUnread(Number(r.data.unread_count || 0))
        setHasMore(Boolean(r.data.has_more))
      } finally {
        setLoading(false)
      }
    },
    [fetchPage, user?.id]
  )

  useEffect(() => {
    void loadFirst(unreadOnly)
  }, [loadFirst, unreadOnly])

  const loadMore = async () => {
    if (!items.length || loadingMore) return
    setLoadingMore(true)
    try {
      const r = await fetchPage(unreadOnly, items.at(-1)?.id)
      if (!r.ok || !r.data) {
        toast.error(r.message || '加载更多通知失败')
        return
      }
      const incoming = Array.isArray(r.data.items) ? r.data.items : []
      setItems((prev) => {
        const seen = new Set(prev.map((x) => x.id))
        return [...prev, ...incoming.filter((x) => !seen.has(x.id))]
      })
      setUnread(Number(r.data.unread_count || 0))
      setHasMore(Boolean(r.data.has_more))
    } finally {
      setLoadingMore(false)
    }
  }

  const markRead = async (item: NotificationItem) => {
    if (item.read_at) return true
    setBusyId(item.id)
    const r = await agentJson<ReadResult>(`/api/xj/notifications/${item.id}/read`, { method: 'POST' })
    setBusyId(null)
    if (!r.ok || !r.data) {
      toast.error(r.message || '标记已读失败')
      return false
    }
    const now = Math.floor(Date.now() / 1000)
    setUnread(Number(r.data.unread_count || 0))
    setItems((prev) => {
      const next = prev.map((x) => (x.id === item.id ? { ...x, read_at: now } : x))
      return unreadOnly ? next.filter((x) => !x.read_at || x.id !== item.id) : next
    })
    notifyBell()
    return true
  }

  const markAllRead = async () => {
    if (markingAll || unread <= 0) return
    setMarkingAll(true)
    const r = await agentJson<ReadResult>('/api/xj/notifications/read-all', { method: 'POST' })
    setMarkingAll(false)
    if (!r.ok || !r.data) {
      toast.error(r.message || '全部已读操作失败')
      return
    }
    const now = Math.floor(Date.now() / 1000)
    setUnread(0)
    setItems((prev) => (unreadOnly ? [] : prev.map((x) => ({ ...x, read_at: x.read_at || now }))))
    setHasMore(unreadOnly ? false : hasMore)
    notifyBell()
    toast.success('全部通知已标为已读')
  }

  const removeItem = async (item: NotificationItem) => {
    if (busyId === item.id) return
    setBusyId(item.id)
    const r = await agentJson<ReadResult>(`/api/xj/notifications/${item.id}`, { method: 'DELETE' })
    setBusyId(null)
    if (!r.ok || !r.data) {
      toast.error(r.message || '删除通知失败')
      return
    }
    setItems((prev) => prev.filter((x) => x.id !== item.id))
    if (typeof r.data.unread_count === 'number') setUnread(Number(r.data.unread_count))
    notifyBell()
  }

  const openItem = async (item: NotificationItem) => {
    if (busyId === item.id) return
    if (!item.read_at) {
      const ok = await markRead(item)
      if (!ok && item.link) return
    }
    if (item.link && !openExternalUrl(item.link, { target: '_self' })) {
      toast.error('通知链接无效')
    }
  }

  if (!user?.id) return null

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>通知中心</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='mx-auto w-full max-w-[920px] px-4 pb-8 pt-4 sm:px-6 sm:pt-6'>
          <header className='flex flex-wrap items-start justify-between gap-3'>
            <div className='min-w-0'>
              <div className='flex items-center gap-2 text-[11px] font-semibold tracking-[0.14em] text-muted-foreground uppercase'>
                <span>ASTRA NOTIFICATIONS</span>
                {unread > 0 ? (
                  <span className='rounded-full bg-[var(--xjv-danger)]/10 px-2 py-0.5 text-[10px] font-semibold tracking-normal text-[var(--xjv-danger)]'>
                    {unread} 条未读
                  </span>
                ) : null}
              </div>
              <h1 className='mt-1.5 text-xl font-semibold tracking-tight sm:text-2xl'>通知中心</h1>
              <p className='mt-1 text-sm leading-6 text-muted-foreground'>
                Agent 任务终态、审批等待、工单回复和系统告警都会汇总在这里，点开即可跳到对应页面。
              </p>
            </div>
            <div className='flex shrink-0 items-center gap-2'>
              <Button
                size='sm'
                variant='outline'
                className='h-8 px-2.5'
                onClick={() => void loadFirst(unreadOnly)}
                disabled={loading}
                aria-label='刷新通知'
              >
                <RefreshCw className={cn('size-4', loading && 'animate-spin')} />
              </Button>
              <Button size='sm' className='h-8' onClick={() => void markAllRead()} disabled={unread <= 0 || markingAll}>
                {markingAll ? <Loader2 className='size-4 animate-spin' /> : <CheckCheck className='size-4' />}
                全部已读
              </Button>
            </div>
          </header>

          <PushToggle />

          <div className='mt-4 flex items-center justify-between gap-2 border-b border-border/60 pb-2'>
            <div className='flex items-center gap-1.5'>
              <button
                type='button'
                onClick={() => setUnreadOnly(false)}
                className={cn(
                  'rounded-full px-3 py-1 text-xs font-medium transition-colors',
                  !unreadOnly ? 'bg-[var(--xjv-ink)] text-[var(--xjv-surface)]' : 'text-muted-foreground hover:bg-muted'
                )}
              >
                全部通知
              </button>
              <button
                type='button'
                onClick={() => setUnreadOnly(true)}
                className={cn(
                  'inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium transition-colors',
                  unreadOnly ? 'bg-[var(--xjv-ink)] text-[var(--xjv-surface)]' : 'text-muted-foreground hover:bg-muted'
                )}
              >
                只看未读
                {unread > 0 ? <span className='rounded-full bg-black/5 px-1.5 text-[10px] dark:bg-white/15'>{unread}</span> : null}
              </button>
            </div>
            <span className='hidden text-[11px] text-muted-foreground sm:inline'>每 30 秒自动刷新未读状态</span>
          </div>

          {loading ? (
            <div className='space-y-2.5 pt-4'>
              {[0, 1, 2].map((i) => (
                <div key={i} className='h-[84px] animate-pulse rounded-2xl border border-border/50 bg-muted/40' />
              ))}
            </div>
          ) : items.length === 0 ? (
            <div className='mt-8 rounded-2xl border border-dashed border-border bg-card/40 px-5 py-14 text-center'>
              <Inbox className='mx-auto size-8 text-muted-foreground/60' />
              <div className='mt-3 text-sm font-medium'>{unreadOnly ? '没有未读通知' : '暂时没有通知'}</div>
              <p className='mx-auto mt-1 max-w-sm text-xs leading-5 text-muted-foreground'>
                {unreadOnly ? '切换到“全部通知”可以回看历史消息。' : 'Agent 任务有进展、工单收到回复时会在这里提醒你。'}
              </p>
            </div>
          ) : (
            <div className='mt-3 space-y-2.5'>
              {items.map((item) => {
                const meta = KIND_META[item.kind] || { label: '系统通知', icon: Bell, tone: 'text-muted-foreground bg-muted' }
                const Icon = meta.icon
                return (
                  <article
                    key={item.id}
                    className={cn(
                      'group relative overflow-hidden rounded-2xl border bg-card/75 shadow-sm transition-colors',
                      item.read_at ? 'border-border/55' : 'border-primary/25 ring-1 ring-primary/5'
                    )}
                  >
                    <div className='flex items-start gap-3 p-3.5 sm:p-4'>
                      <span className={cn('mt-0.5 inline-flex size-9 shrink-0 items-center justify-center rounded-xl', meta.tone)}>
                        <Icon className='size-[17px]' />
                      </span>
                      <div className='min-w-0 flex-1'>
                        <div className='flex flex-wrap items-center gap-x-2 gap-y-1'>
                          {!item.read_at ? <span className='size-1.5 shrink-0 rounded-full bg-[var(--xjv-danger)]' aria-label='未读' /> : null}
                          <span className='text-[11px] font-medium text-muted-foreground'>{meta.label}</span>
                          <span className='text-[11px] text-muted-foreground/70'>·</span>
                          <time className='text-[11px] text-muted-foreground' title={fullTime(item.created_at)}>
                            {relativeTime(item.created_at)}
                          </time>
                        </div>
                        <button
                          type='button'
                          onClick={() => void openItem(item)}
                          className='mt-1 block w-full text-left'
                          disabled={busyId === item.id}
                        >
                          <div className={cn('truncate text-sm', item.read_at ? 'font-medium text-foreground/85' : 'font-semibold text-foreground')}>
                            {item.title}
                          </div>
                          {item.content ? (
                            <p className='mt-1 line-clamp-2 text-xs leading-5 text-muted-foreground'>{item.content}</p>
                          ) : null}
                        </button>
                        <div className='mt-2 flex items-center gap-2'>
                          {item.link ? (
                            <button
                              type='button'
                              onClick={() => void openItem(item)}
                              className='inline-flex items-center gap-0.5 text-xs font-medium text-primary hover:underline'
                            >
                              查看详情
                              <ChevronRight className='size-3.5' />
                            </button>
                          ) : null}
                          {!item.read_at ? (
                            <button
                              type='button'
                              onClick={() => void markRead(item)}
                              disabled={busyId === item.id}
                              className='inline-flex items-center gap-0.5 rounded-full px-2 py-0.5 text-[11px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground'
                            >
                              <Check className='size-3' />
                              标为已读
                            </button>
                          ) : null}
                        </div>
                      </div>
                      <button
                        type='button'
                        onClick={() => void removeItem(item)}
                        disabled={busyId === item.id}
                        className='inline-flex size-8 shrink-0 items-center justify-center rounded-full text-muted-foreground/70 transition-colors hover:bg-destructive/10 hover:text-destructive'
                        aria-label='删除通知'
                        title='删除通知'
                      >
                        {busyId === item.id ? <Loader2 className='size-3.5 animate-spin' /> : <Trash2 className='size-3.5' />}
                      </button>
                    </div>
                  </article>
                )
              })}
              {hasMore ? (
                <div className='pt-2 text-center'>
                  <Button size='sm' variant='outline' onClick={() => void loadMore()} disabled={loadingMore}>
                    {loadingMore ? <Loader2 className='size-4 animate-spin' /> : null}
                    加载更多
                  </Button>
                </div>
              ) : (
                <p className='pt-3 text-center text-[11px] text-muted-foreground'>已经到底了</p>
              )}
            </div>
          )}
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}