// 原生 /tools：文件解析 + 网页抓取 + 对话（后端 /api/tools/parse、/api/tools/fetch、/v1/chat/completions）
import { FileText, Globe, Link2, Send, Trash2 } from 'lucide-react'
import { useRef, useState } from 'react'

import { PublicLayout } from '@/components/layout/components/public-layout'
import { PageTransition } from '@/components/page-transition'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'

type Attach = { id: string; name: string; text: string; kind: 'file' | 'web' }
type Msg = { role: 'user' | 'assistant'; content: string }

const MAX_FILE = 8 * 1024 * 1024

export function ToolsPage() {
  const [key, setKey] = useState('')
  const [status, setStatus] = useState('未连接')
  const [models, setModels] = useState<string[]>([])
  const [model, setModel] = useState('')
  const [attaches, setAttaches] = useState<Attach[]>([])
  const [messages, setMessages] = useState<Msg[]>([])
  const [input, setInput] = useState('')
  const [busy, setBusy] = useState(false)
  const [urlInput, setUrlInput] = useState('')
  const [showUrl, setShowUrl] = useState(false)
  const fileRef = useRef<HTMLInputElement>(null)

  const connect = async () => {
    if (!key.trim()) return
    setStatus('连接中…')
    try {
      const r = await fetch('/v1/models', { headers: { Authorization: 'Bearer ' + key.trim() } })
      if (!r.ok) throw new Error('密钥无效')
      const j = await r.json()
      const list: string[] = (j.data || []).map((m: { id: string }) => m.id)
      setModels(list)
      setModel((prev) => prev || list[0] || '')
      setStatus('已连接 · ' + list.length + ' 个模型')
    } catch (e) {
      setStatus(e instanceof Error ? e.message : '连接失败')
    }
  }

  const parseFile = async (f: File) => {
    if (f.size > MAX_FILE) {
      setStatus('文件超过 8MB')
      return
    }
    setStatus('解析中…')
    const dataUrl = await new Promise<string>((res, rej) => {
      const fr = new FileReader()
      fr.onload = () => res(String(fr.result))
      fr.onerror = rej
      fr.readAsDataURL(f)
    })
    const data_b64 = dataUrl.split(',')[1] || ''
    try {
      const r = await fetch('/api/tools/parse', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ filename: f.name, data_b64 }),
      })
      const j = await r.json()
      if (!j.ok) throw new Error(j.error || '解析失败')
      setAttaches((prev) => [...prev, { id: crypto.randomUUID(), name: f.name, text: j.text, kind: 'file' }])
      setStatus('已读取 ' + j.chars + ' 字')
    } catch (e) {
      setStatus(e instanceof Error ? e.message : '解析失败')
    }
  }

  const fetchUrl = async () => {
    if (!urlInput.trim()) return
    setStatus('抓取中…')
    try {
      const r = await fetch('/api/tools/fetch?url=' + encodeURIComponent(urlInput.trim()))
      const j = await r.json()
      if (!j.ok) throw new Error(j.error || '抓取失败')
      setAttaches((prev) => [
        ...prev,
        { id: crypto.randomUUID(), name: urlInput.slice(0, 40), text: '【网页：' + urlInput + '】\n' + j.text, kind: 'web' },
      ])
      setUrlInput('')
      setShowUrl(false)
      setStatus('已抓取 ' + j.chars + ' 字')
    } catch (e) {
      setStatus(e instanceof Error ? e.message : '抓取失败')
    }
  }

  const send = async () => {
    const text = input.trim()
    if (!text && !attaches.length) return
    if (!model) {
      setStatus('请先连接并选择模型')
      return
    }
    const ctx = attaches.map((a) => '【' + (a.kind === 'web' ? '网页' : '文件') + '：' + a.name + '】\n' + a.text).join('\n\n')
    const userContent = ctx ? ctx + '\n\n---\n用户问题：' + (text || '请阅读以上内容并总结') : text
    const next: Msg[] = [...messages, { role: 'user', content: userContent }]
    setMessages(next)
    setInput('')
    setAttaches([])
    setBusy(true)
    setStatus('生成中…')

    try {
      const body = { model, messages: next, stream: true }
      const r = await fetch('/v1/chat/completions', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + key.trim() },
        body: JSON.stringify(body),
      })
      if (!r.ok) {
        let msg = 'HTTP ' + r.status
        try {
          const j = await r.json()
          msg = j?.error?.message || msg
        } catch {
          /* ignore */
        }
        throw new Error(msg)
      }
      setMessages((prev) => [...prev, { role: 'assistant', content: '' }])
      const reader = r.body!.getReader()
      const dec = new TextDecoder()
      let acc = ''
      while (true) {
        const { done, value } = await reader.read()
        if (done) break
        const chunk = dec.decode(value, { stream: true })
        for (const line of chunk.split('\n')) {
          const t = line.trim()
          if (!t.startsWith('data:')) continue
          const payload = t.slice(5).trim()
          if (payload === '[DONE]') continue
          try {
            const j = JSON.parse(payload)
            const delta = j?.choices?.[0]?.delta?.content || ''
            if (delta) {
              acc += delta
              setMessages((prev) => {
                const copy = [...prev]
                copy[copy.length - 1] = { role: 'assistant', content: acc }
                return copy
              })
            }
          } catch {
            /* ignore */
          }
        }
      }
      setStatus('就绪')
    } catch (e) {
      setMessages((prev) => [...prev, { role: 'assistant', content: '出错：' + (e instanceof Error ? e.message : '请求失败') }])
      setStatus('出错')
    } finally {
      setBusy(false)
    }
  }

  return (
    <PublicLayout showMainContainer={false}>
      <PageTransition className='mx-auto flex min-h-[calc(100dvh-64px)] w-full max-w-[900px] flex-col gap-3 px-3 pt-20 pb-8 sm:px-6'>
        <div className='space-y-2'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <h1 className='text-xl font-semibold'>在线工具台</h1>
            <div className='flex flex-wrap items-center gap-2 text-xs'>
              <a className='text-primary font-medium hover:underline' href='/apps'>
                客户端与工具接入（86）→
              </a>
              <a className='text-muted-foreground hover:text-foreground' href='/developer/keys'>
                获取 API 密钥 →
              </a>
            </div>
          </div>
          <p className='text-muted-foreground text-xs'>
            上传 docx / xlsx / pdf / txt，或给一个网址，读到的正文会随问题一起发给模型。文件只在服务端解析，不在本站落盘。
            想在自己的 IDE、聊天客户端或自动化平台里用？进 <a className='underline underline-offset-2' href='/apps'>客户端与工具接入</a> 搜工具名。
          </p>
        </div>

        <Card>
          <CardContent className='flex flex-wrap items-center gap-2 py-3'>
            <Input
              type='password'
              value={key}
              onChange={(e) => setKey(e.target.value)}
              placeholder='粘贴你的 API Key（sk-…）'
              className='h-9 min-w-[220px] flex-1'
            />
            <Button size='sm' onClick={connect}>
              连接
            </Button>
            <select
              className='border-input h-9 max-w-[240px] rounded-md border bg-transparent px-2 text-sm'
              value={model}
              onChange={(e) => setModel(e.target.value)}
            >
              {models.length ? (
                models.map((m) => (
                  <option key={m} value={m}>
                    {m}
                  </option>
                ))
              ) : (
                <option value=''>请先连接</option>
              )}
            </select>
            <span className='text-muted-foreground text-xs'>{status}</span>
          </CardContent>
        </Card>

        {attaches.length ? (
          <div className='flex flex-wrap gap-2'>
            {attaches.map((a) => (
              <span key={a.id} className='bg-muted inline-flex items-center gap-1 rounded-full px-3 py-1 text-xs'>
                {a.kind === 'web' ? <Globe className='size-3' /> : <FileText className='size-3' />}
                {a.name}
                <button
                  className='text-muted-foreground hover:text-foreground ml-1'
                  onClick={() => setAttaches((prev) => prev.filter((x) => x.id !== a.id))}
                >
                  <Trash2 className='size-3' />
                </button>
              </span>
            ))}
          </div>
        ) : null}

        <div className='min-h-0 flex-1 space-y-3 overflow-y-auto rounded-xl border p-3'>
          {messages.length === 0 ? (
            <div className='text-muted-foreground text-sm'>
              你好，我是在线工具台。粘贴密钥连接后，可以上传文档或抓取网页，再让我阅读、总结或回答基于原文的问题。
            </div>
          ) : (
            messages.map((m, i) => (
              <div key={i} className={m.role === 'user' ? 'flex justify-end' : 'flex justify-start'}>
                <div
                  className={
                    'max-w-[85%] rounded-xl px-3 py-2 text-sm whitespace-pre-wrap ' +
                    (m.role === 'user' ? 'bg-primary text-primary-foreground' : 'bg-muted')
                  }
                >
                  {m.content || '…'}
                </div>
              </div>
            ))
          )}
        </div>

        <div className='space-y-2'>
          {showUrl ? (
            <div className='flex gap-2'>
              <Input
                value={urlInput}
                onChange={(e) => setUrlInput(e.target.value)}
                placeholder='https://example.com/article'
                className='h-9 flex-1'
              />
              <Button size='sm' onClick={fetchUrl}>
                <Link2 className='size-4' />
                抓取
              </Button>
            </div>
          ) : null}
          <div className='flex items-end gap-2'>
            <input
              ref={fileRef}
              type='file'
              className='hidden'
              onChange={(e) => {
                const f = e.target.files?.[0]
                if (f) void parseFile(f)
                e.target.value = ''
              }}
            />
            <Button variant='outline' size='icon' title='上传文件' onClick={() => fileRef.current?.click()}>
              <FileText className='size-4' />
            </Button>
            <Button variant='outline' size='icon' title='抓取网页' onClick={() => setShowUrl((v) => !v)}>
              <Globe className='size-4' />
            </Button>
            <Textarea
              value={input}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault()
                  if (!busy) void send()
                }
              }}
              placeholder='输入问题，或上传文件 / 给个网址…'
              className='max-h-32 min-h-[44px] flex-1 resize-none'
            />
            <Button size='icon' disabled={busy} onClick={() => void send()} title='发送'>
              <Send className='size-4' />
            </Button>
          </div>
        </div>
      </PageTransition>
    </PublicLayout>
  )
}
