import { confirmAction } from '@/components/ui/confirm-host'
import { AtSign, Loader2, MessageSquare, RefreshCw, Send, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { agentJson } from '@/features/astra-chat/agent-json'

type CommentItem = {
  id: number
  task_id: number
  user_id: number
  user_name: string
  content: string
  created_at: number
  updated_at: number
  can_delete: boolean
}

type MentionCandidate = {
  user_id: number
  name: string
  username: string
  role: string
}

type CommentsData = {
  items: CommentItem[]
  total: number
  has_more: boolean
  can_comment: boolean
  mention_candidates: MentionCandidate[]
}

function fmtCommentTime(ts?: number) {
  if (!ts) return ''
  const d = new Date(ts * 1000)
  const now = new Date()
  const sameYear = d.getFullYear() === now.getFullYear()
  const time = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  if (sameYear) return `${d.getMonth() + 1} 月 ${d.getDate()} 日 ${time}`
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${time}`
}

const ROLE_LABEL: Record<string, string> = {
  owner: '所有者',
  admin: '管理员',
  member: '成员',
  viewer: '只读',
}

function initialOf(name: string) {
  const trimmed = (name || '').trim()
  if (!trimmed) return '?'
  return [...trimmed][0].toUpperCase()
}

export function TaskCommentsPanel({
  taskId,
  onToast,
  onCountChange,
}: {
  taskId: number
  onToast: (msg: string) => void
  onCountChange?: (total: number) => void
}) {
  const [items, setItems] = useState<CommentItem[]>([])
  const [total, setTotal] = useState(0)
  const [hasMore, setHasMore] = useState(false)
  const [canComment, setCanComment] = useState(false)
  const [candidates, setCandidates] = useState<MentionCandidate[]>([])
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [content, setContent] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [deletingId, setDeletingId] = useState<number | null>(null)
  const [error, setError] = useState('')
  const listRef = useRef<HTMLDivElement | null>(null)
  const inputRef = useRef<HTMLTextAreaElement | null>(null)

  const reportTotal = useCallback(
    (n: number) => {
      setTotal(n)
      onCountChange?.(n)
    },
    [onCountChange]
  )

  const mergeLatest = useCallback(
    (incoming: CommentItem[]) => {
      setItems((prev) => {
        if (!prev.length) return incoming
        const newest = incoming.at(-1)?.id || 0
        const oldest = incoming[0]?.id || 0
        const untouchedNewer = prev.filter((p) => p.id > newest)
        const older = prev.filter((p) => p.id < oldest)
        return [...older, ...incoming, ...untouchedNewer]
      })
    },
    []
  )

  const fetchLatest = useCallback(
    async (silent = false) => {
      if (!taskId) return
      if (silent) setRefreshing(true)
      else setLoading(true)
      try {
        const r = await agentJson<CommentsData>(`/api/astra/agent/tasks/${taskId}/comments?limit=50`)
        if (!r.ok || !r.data) {
          setError(r.message || '读取评论失败')
          return
        }
        setError('')
        mergeLatest(Array.isArray(r.data.items) ? r.data.items : [])
        setHasMore(Boolean(r.data.has_more))
        setCanComment(Boolean(r.data.can_comment))
        setCandidates(Array.isArray(r.data.mention_candidates) ? r.data.mention_candidates : [])
        reportTotal(Number(r.data.total || 0))
      } finally {
        setLoading(false)
        setRefreshing(false)
      }
    },
    [mergeLatest, reportTotal, taskId]
  )

  useEffect(() => {
    void fetchLatest(false)
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') void fetchLatest(true)
    }, 20000)
    return () => window.clearInterval(timer)
  }, [fetchLatest])

  const loadMore = async () => {
    if (!items.length || loadingMore) return
    setLoadingMore(true)
    try {
      const r = await agentJson<CommentsData>(
        `/api/astra/agent/tasks/${taskId}/comments?limit=50&before_id=${items[0].id}`
      )
      if (!r.ok || !r.data) {
        onToast(r.message || '加载更早评论失败')
        return
      }
      const incoming = Array.isArray(r.data.items) ? r.data.items : []
      setItems((prev) => {
        const seen = new Set(prev.map((x) => x.id))
        return [...incoming.filter((x) => !seen.has(x.id)), ...prev]
      })
      setHasMore(Boolean(r.data.has_more))
      reportTotal(Number(r.data.total || 0))
    } finally {
      setLoadingMore(false)
    }
  }

  const insertMention = (name: string) => {
    setContent((prev) => {
      const spacer = prev && !/\s$/.test(prev) ? ' ' : ''
      return `${prev}${spacer}@${name} `
    })
    window.setTimeout(() => {
      const el = inputRef.current
      if (!el) return
      el.focus()
      el.selectionStart = el.value.length
      el.selectionEnd = el.value.length
    }, 0)
  }

  const submit = async () => {
    if (submitting || !canComment) return
    const text = content.trim()
    if (!text) {
      onToast('评论内容不能为空')
      return
    }
    setSubmitting(true)
    try {
      const r = await agentJson<{ comment: CommentItem; total: number; mentioned_count: number }>(
        `/api/astra/agent/tasks/${taskId}/comments`,
        { method: 'POST', body: JSON.stringify({ content: text }) }
      )
      if (!r.ok || !r.data?.comment) {
        onToast(r.message || '发表评论失败')
        return
      }
      const saved = r.data.comment
      setItems((prev) => (prev.some((x) => x.id === saved.id) ? prev : [...prev, saved]))
      reportTotal(Number(r.data.total || total + 1))
      setContent('')
      if (r.data.mentioned_count > 0) onToast(`评论已发表，已提醒 ${r.data.mentioned_count} 位成员`)
      else onToast('评论已发表')
      window.setTimeout(() => {
        listRef.current?.scrollTo({ top: listRef.current.scrollHeight, behavior: 'smooth' })
      }, 50)
    } finally {
      setSubmitting(false)
    }
  }

  const remove = async (item: CommentItem) => {
    if (deletingId || !item.can_delete) return
    if (!(await confirmAction({ title: '删除评论', description: '删除这条评论？删除后无法恢复。', confirmLabel: '删除' }))) return
    setDeletingId(item.id)
    try {
      const r = await agentJson<{ total: number }>(`/api/astra/agent/tasks/${taskId}/comments/${item.id}`, {
        method: 'DELETE',
      })
      if (!r.ok || !r.data) {
        onToast(r.message || '删除评论失败')
        return
      }
      setItems((prev) => prev.filter((x) => x.id !== item.id))
      reportTotal(Number(r.data.total || Math.max(0, total - 1)))
      onToast('评论已删除')
    } finally {
      setDeletingId(null)
    }
  }

  return (
    <div className='astra-v-agent-comments flex max-h-[60vh] min-h-[360px] flex-col'>
      <div className='mb-2 flex items-center justify-between gap-2'>
        <div className='flex items-center gap-1.5 text-xs text-muted-foreground'>
          <MessageSquare className='size-3.5' />
          <span>
            {total > 0 ? `${total} 条评论` : '团队协作评论'}
            {candidates.length > 0 ? ' · 支持 @ 提醒成员' : ''}
          </span>
        </div>
        <button
          type='button'
          className='inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground disabled:opacity-50'
          onClick={() => void fetchLatest(true)}
          disabled={refreshing || loading}
        >
          <RefreshCw className={cn('size-3', refreshing && 'animate-spin')} />
          刷新
        </button>
      </div>

      <div ref={listRef} className='min-h-0 flex-1 space-y-2.5 overflow-y-auto pr-0.5'>
        {hasMore ? (
          <div className='flex justify-center'>
            <button
              type='button'
              className='rounded-full border border-border/70 px-3 py-1 text-[11px] text-muted-foreground transition-colors hover:bg-muted disabled:opacity-50'
              onClick={() => void loadMore()}
              disabled={loadingMore}
            >
              {loadingMore ? '加载中…' : '加载更早评论'}
            </button>
          </div>
        ) : null}
        {loading ? (
          <div className='space-y-2'>
            {[0, 1].map((i) => (
              <div key={i} className='h-16 animate-pulse rounded-xl border border-border/50 bg-muted/40' />
            ))}
          </div>
        ) : error ? (
          <div className='rounded-xl border border-[var(--astra-v-danger)]/25 bg-[var(--astra-v-danger)]/5 px-3 py-2 text-xs text-[var(--astra-v-danger)]'>
            {error}
          </div>
        ) : items.length === 0 ? (
          <div className='rounded-xl border border-dashed border-border/70 px-4 py-8 text-center'>
            <MessageSquare className='mx-auto size-6 text-muted-foreground/50' />
            <div className='mt-2 text-xs font-medium'>还没有评论</div>
            <p className='mx-auto mt-1 max-w-sm text-[11px] leading-5 text-muted-foreground'>
              {candidates.length > 0
                ? '写下任务进展、验收意见或疑问，使用 @成员 可以直接提醒对方查看。'
                : '这是个人任务；团队项目中的任务可以在评论里 @成员 协作。'}
            </p>
          </div>
        ) : (
          items.map((item) => (
            <article key={item.id} className='group rounded-xl border border-border/60 bg-background/55 px-3 py-2.5'>
              <div className='flex items-start gap-2.5'>
                <span className='mt-0.5 inline-flex size-7 shrink-0 items-center justify-center rounded-full bg-[var(--astra-v-ink)]/8 text-[11px] font-semibold text-[var(--astra-v-ink)]'>
                  {initialOf(item.user_name)}
                </span>
                <div className='min-w-0 flex-1'>
                  <div className='flex flex-wrap items-center gap-x-2 gap-y-0.5'>
                    <span className='text-xs font-semibold'>{item.user_name}</span>
                    <time className='text-[10px] text-muted-foreground'>{fmtCommentTime(item.created_at)}</time>
                    {item.can_delete ? (
                      <button
                        type='button'
                        className='ml-auto inline-flex items-center gap-1 rounded px-1 py-0.5 text-[10px] text-muted-foreground/70 opacity-70 transition-colors hover:bg-[var(--astra-v-danger)]/10 hover:text-[var(--astra-v-danger)] group-hover:opacity-100'
                        onClick={() => void remove(item)}
                        disabled={deletingId === item.id}
                        title='删除评论'
                      >
                        {deletingId === item.id ? <Loader2 className='size-3 animate-spin' /> : <Trash2 className='size-3' />}
                        删除
                      </button>
                    ) : null}
                  </div>
                  <div className='mt-1 whitespace-pre-wrap break-words text-sm leading-6 text-foreground/90'>{item.content}</div>
                </div>
              </div>
            </article>
          ))
        )}
      </div>

      {canComment ? (
        <div className='mt-3 border-t border-border/60 pt-2.5'>
          {candidates.length > 0 ? (
            <div className='mb-2 flex flex-wrap items-center gap-1.5'>
              <span className='inline-flex items-center gap-1 text-[11px] text-muted-foreground'>
                <AtSign className='size-3' />
                提醒成员
              </span>
              {candidates.map((c) => (
                <button
                  key={c.user_id}
                  type='button'
                  className='rounded-full border border-border/70 bg-card px-2 py-0.5 text-[11px] text-foreground/80 transition-colors hover:border-primary/40 hover:bg-primary/5'
                  onClick={() => insertMention(c.name)}
                  title={`${c.name}${c.username ? ` (@${c.username})` : ''} · ${ROLE_LABEL[c.role] || c.role}`}
                >
                  @{c.name}
                </button>
              ))}
            </div>
          ) : null}
          <textarea
            ref={inputRef}
            value={content}
            onChange={(e) => setContent(e.target.value)}
            onKeyDown={(e) => {
              if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                e.preventDefault()
                void submit()
              }
            }}
            rows={3}
            maxLength={2000}
            placeholder='写下进展、验收意见或疑问；@成员 可提醒对方，Ctrl/⌘ + Enter 发送'
            className='w-full resize-y rounded-xl border border-border/70 bg-background px-3 py-2 text-sm leading-6 outline-none transition-colors placeholder:text-muted-foreground/60 focus:border-primary/50 focus:ring-2 focus:ring-primary/10'
            disabled={submitting}
          />
          <div className='mt-2 flex items-center justify-between gap-2'>
            <span className='text-[10px] text-muted-foreground'>{content.trim().length}/2000</span>
            <Button size='sm' className='h-8' onClick={() => void submit()} disabled={submitting || !content.trim()}>
              {submitting ? <Loader2 className='size-4 animate-spin' /> : <Send className='size-3.5' />}
              发表评论
            </Button>
          </div>
        </div>
      ) : (
        <div className='mt-3 rounded-lg border border-border/60 bg-muted/30 px-3 py-2 text-[11px] text-muted-foreground'>
          当前账号在该项目中为只读角色，可以查看评论但不能发表或删除。
        </div>
      )}
    </div>
  )
}