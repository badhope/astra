import { useEffect, useState } from 'react'
import { Sparkles } from 'lucide-react'

import { Markdown } from '@/components/ui/markdown'

interface ShareReply {
  model: string
  content: string
  status: string
  error?: string
  durationMs?: number
}
interface ShareTurn {
  userText: string
  createdAt?: number
  attachments?: Array<{ name: string; kind: string }>
  replies: ShareReply[]
}
interface ShareData {
  title: string
  created_at: number
  data: { v?: number; mode?: string; turns?: ShareTurn[] }
}

export function SharedConversation({ slug }: { slug: string }) {
  const [data, setData] = useState<ShareData | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let cancelled = false
    fetch(`/api/astra/share/${  encodeURIComponent(slug)}`)
      .then((r) => r.json())
      .then((j) => {
        if (cancelled) return
        if (j?.success && j.data) setData(j.data as ShareData)
        else setError(j?.message || '分享不存在或已过期')
      })
      .catch(() => {
        if (!cancelled) setError('加载失败，请稍后再试')
      })
    return () => {
      cancelled = true
    }
  }, [slug])

  const turns = data?.data?.turns || []

  return (
    <div className='astra-chat flex min-h-dvh w-full flex-col bg-white text-zinc-900'>
      <header className='sticky top-0 z-10 flex h-12 shrink-0 items-center gap-2 border-b border-zinc-100 bg-white/95 px-4 backdrop-blur'>
        <a href='/' className='flex items-center gap-2 text-sm font-semibold text-zinc-900'>
          <Sparkles className='h-4 w-4' />
          Astra
        </a>
        <span className='rounded-full bg-zinc-100 px-2 py-0.5 text-[10px] text-zinc-500'>只读分享</span>
        <a
          href='/'
          className='ml-auto rounded-lg bg-zinc-900 px-3 py-1.5 text-xs text-white hover:bg-zinc-800'
        >
          去Astra聊聊 →
        </a>
      </header>
      <main className='mx-auto w-full max-w-3xl flex-1 px-4 py-6'>
        {error ? (
          <div className='py-24 text-center'>
            <div className='text-sm text-zinc-500'>{error}</div>
            <a href='/' className='mt-4 inline-block text-xs text-blue-600 hover:underline'>
              返回首页
            </a>
          </div>
        ) : !data ? (
          <div className='py-24 text-center text-xs text-zinc-400'>加载分享内容…</div>
        ) : (
          <>
            <h1 className='mb-1 text-xl font-semibold tracking-tight text-zinc-900'>{data.title}</h1>
            <div className='mb-6 text-[11px] text-zinc-400'>
              分享时间 {new Date(data.created_at * 1000).toLocaleString('zh-CN')} · 内容为分享时的快照，只读
            </div>
            {turns.length === 0 ? (
              <div className='py-16 text-center text-xs text-zinc-400'>这个对话没有内容</div>
            ) : (
              <div className='space-y-7'>
                {turns.map((t, i) => (
                  <div key={i}>
                    <div className='mb-3 flex justify-end'>
                      <div className='max-w-[85%] rounded-2xl rounded-br-md bg-zinc-100 px-3.5 py-2 text-[14px] leading-relaxed whitespace-pre-wrap text-zinc-800'>
                        {t.userText}
                        {t.attachments && t.attachments.length > 0 && (
                          <div className='mt-1.5 flex flex-wrap gap-1'>
                            {t.attachments.map((a, k) => (
                              <span
                                key={k}
                                className='rounded border border-zinc-200 bg-white px-1.5 py-0.5 text-[10px] text-zinc-500'
                              >
                                {a.name}
                              </span>
                            ))}
                          </div>
                        )}
                      </div>
                    </div>
                    <div className='space-y-3'>
                      {t.replies.map((r, k) => (
                        <div key={k} className='rounded-2xl border border-zinc-200 px-4 py-3'>
                          <div className='mb-2 text-[11px] text-zinc-400'>
                            {r.model}
                            {r.durationMs ? ` · ${(r.durationMs / 1000).toFixed(1)}s` : ''}
                          </div>
                          {r.status === 'error' ? (
                            <div className='text-xs text-red-500'>{r.error || '回答失败'}</div>
                          ) : (
                            <div className='prose prose-sm max-w-none text-[14px] leading-relaxed'>
                              <Markdown breaks className='max-w-none'>
                                {r.content || ''}
                              </Markdown>
                            </div>
                          )}
                        </div>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            )}
            <div className='mt-10 border-t border-zinc-100 pt-4 text-center text-[11px] text-zinc-400'>
              由Astra用户分享 · 只读链接，不包含登录信息
            </div>
          </>
        )}
      </main>
    </div>
  )
}
