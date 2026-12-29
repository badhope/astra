import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  AlertCircle,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  KeyRound,
  Loader2,
  Play,
  Square,
  Terminal,
  Timer,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout/components/section-page-layout'

import { DeveloperSubnav } from './subnav'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { getApiKeys } from '@/features/keys/api'
import { API_KEY_STATUS } from '@/features/keys/constants'
import { resolveKey } from '@/features/keys/key-tools'
import { copyToClipboard as robustCopyText } from '@/lib/copy-to-clipboard'
import { buildTierData,type TierData } from '@/features/astra-chat/tiers'
import { cn } from '@/lib/utils'

const BASE_URL = 'https://astra.badhope.top/v1'
const PRESETS = [
  { label: '自我介绍', prompt: '你好，请用三句话介绍一下你自己。' },
  { label: '改写句子', prompt: '请把下面这句话改得更简洁自然：我们目前正在计划对系统进行一个全面的性能优化，以便能够进一步提升用户的整体使用体验。' },
  { label: 'JSON 抽取', prompt: '请只返回 JSON：列出北京、上海、广州三个城市，每个对象包含 city 和 weather 两个字段，天气用“晴”。' },
]

type Result = {
  ok: boolean
  content?: string
  reasoning?: string
  error?: string
  ms?: number
  ttftMs?: number
  status?: number
  raw?: string
  aborted?: boolean
}

type Lang = 'curl' | 'python' | 'node'

export function DeveloperPlayground() {
  const [tierData, setTierData] = useState<TierData | null>(null)
  const [model, setModel] = useState('')
  const [apiKey, setApiKey] = useState('')
  const [prompt, setPrompt] = useState(PRESETS[0].prompt)
  const [system, setSystem] = useState('')
  const [streamMode, setStreamMode] = useState(true)
  const [loading, setLoading] = useState(false)
  const [result, setResult] = useState<Result | null>(null)
  const [lang, setLang] = useState<Lang>('curl')
  const [copied, setCopied] = useState<Lang | null>(null)
  const abortRef = useRef<AbortController | null>(null)
  const [fillBusy, setFillBusy] = useState(false)

  const keysQuery = useQuery({
    queryKey: ['playground-my-keys'],
    queryFn: async () => {
      const res = await getApiKeys({ p: 1, size: 100 })
      if (!res.success) throw new Error(res.message || 'failed')
      return res.data?.items || []
    },
    staleTime: 30_000,
    retry: false,
  })
  const myKeys = (keysQuery.data || []).filter((k) => k.status === API_KEY_STATUS.ENABLED)

  const fillFromMyKey = async (id: string) => {
    if (!id || fillBusy) return
    setFillBusy(true)
    try {
      const resolved = await resolveKey(Number(id))
      if (!resolved.ok) {
        toast.error(resolved.error)
        return
      }
      setApiKey(resolved.key)
      const row = myKeys.find((k) => String(k.id) === id)
      toast.success(`已填入密钥${row ? `「${row.name}」` : ''}`)
    } finally {
      setFillBusy(false)
    }
  }

  useEffect(() => {
    let alive = true
    buildTierData()
      .then((d) => {
        if (!alive) return
        setTierData(d)
        let requested: string | null = null
        try {
          requested = new URLSearchParams(window.location.search).get('model')
        } catch {
          requested = null
        }
        if (requested) {
          setModel(requested)
        } else {
          const first = d.all.find((m) => !m.free) || d.all[0]
          if (first) setModel(first.model)
        }
      })
      .catch(() => {
        if (alive) toast.error('模型列表加载失败')
      })
    return () => {
      alive = false
      abortRef.current?.abort()
    }
  }, [])

  const models = useMemo(() => {
    const seen = new Set<string>()
    return (tierData?.all || []).filter((m) => {
      if (seen.has(m.model)) return false
      seen.add(m.model)
      return true
    })
  }, [tierData])

  const messages = useMemo(() => {
    const list: Array<{ role: string; content: string }> = []
    if (system.trim()) list.push({ role: 'system', content: system.trim() })
    list.push({ role: 'user', content: prompt.trim() || '你好' })
    return list
  }, [system, prompt])

  const handleSend = async () => {
    const key = apiKey.trim()
    if (!key) {
      toast.error('请先填写 API Key')
      return
    }
    if (!model.trim()) {
      toast.error('请选择或填写模型名')
      return
    }
    if (!prompt.trim()) {
      toast.error('请输入要发送的内容')
      return
    }

    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    setLoading(true)
    setResult(null)
    const started = performance.now()
    let accContent = ''
    let accReasoning = ''
    let firstTokenMs: number | undefined

    try {
      const res = await fetch('/v1/chat/completions', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${key}`,
        },
        body: JSON.stringify({
          model: model.trim(),
          messages,
          stream: streamMode,
        }),
        signal: controller.signal,
      })

      if (!res.ok) {
        const text = await res.text().catch(() => '')
        let json: Record<string, unknown> = {}
        try {
          json = JSON.parse(text) as Record<string, unknown>
        } catch {
          // ignore
        }
        const err =
          (json.error as { message?: string } | undefined)?.message ||
          String(json.message || text.slice(0, 400) || `请求失败（HTTP ${res.status}）`)
        setResult({ ok: false, error: err, ms: Math.round(performance.now() - started), status: res.status, raw: text.slice(0, 4000) })
        return
      }

      if (!streamMode) {
        const text = await res.text()
        let json: Record<string, unknown> = {}
        try {
          json = JSON.parse(text) as Record<string, unknown>
        } catch {
          setResult({ ok: false, error: `接口返回不是合法 JSON：${  text.slice(0, 300)}`, ms: Math.round(performance.now() - started), status: res.status })
          return
        }
        const choices = json.choices as Array<{ message?: { content?: string; reasoning_content?: string } }> | undefined
        const content = choices?.[0]?.message?.content || ''
        const reasoning = choices?.[0]?.message?.reasoning_content || ''
        if (!content && !reasoning) {
          setResult({ ok: false, error: '接口返回成功，但没有解析到回复内容。', ms: Math.round(performance.now() - started), status: res.status, raw: JSON.stringify(json, null, 2).slice(0, 4000) })
          return
        }
        setResult({ ok: true, content, reasoning: reasoning || undefined, ms: Math.round(performance.now() - started), status: res.status, raw: JSON.stringify(json, null, 2).slice(0, 5000) })
        return
      }

      const reader = res.body?.getReader()
      if (!reader) {
        setResult({ ok: false, error: '浏览器不支持流式读取响应体，请关闭「流式输出」后重试。', ms: Math.round(performance.now() - started), status: res.status })
        return
      }
      const decoder = new TextDecoder()
      let buffer = ''
      let raw = ''
      let done = false
      setResult({ ok: true, content: '', ms: 0, status: res.status })

      while (!done) {
        const { value, done: streamDone } = await reader.read()
        if (streamDone) break
        const chunk = decoder.decode(value, { stream: true })
        raw = (raw + chunk).slice(0, 6000)
        buffer += chunk
        const lines = buffer.split(/\r?\n/)
        buffer = lines.pop() || ''
        for (const line of lines) {
          const trimmed = line.trim()
          if (!trimmed.startsWith('data:')) continue
          const data = trimmed.slice(5).trim()
          if (data === '[DONE]') {
            done = true
            break
          }
          try {
            const json = JSON.parse(data) as {
              error?: { message?: string }
              choices?: Array<{ delta?: { content?: string; reasoning_content?: string; reasoning?: string } }>
            }
            if (json.error) {
              setResult({
                ok: false,
                error: json.error.message || '上游返回错误',
                content: accContent || undefined,
                reasoning: accReasoning || undefined,
                ms: Math.round(performance.now() - started),
                status: res.status,
              })
              return
            }
            const delta = json.choices?.[0]?.delta
            const piece = delta?.content || ''
            const rpiece = delta?.reasoning_content || delta?.reasoning || ''
            if (piece || rpiece) {
              if (firstTokenMs === undefined) firstTokenMs = Math.round(performance.now() - started)
              accContent += piece
              accReasoning += rpiece
              setResult({
                ok: true,
                content: accContent,
                reasoning: accReasoning || undefined,
                ttftMs: firstTokenMs,
                ms: Math.round(performance.now() - started),
                status: res.status,
              })
            }
          } catch {
            // 忽略非 JSON 心跳行
          }
        }
      }

      const total = Math.round(performance.now() - started)
      if (!accContent && !accReasoning) {
        setResult({ ok: false, error: '请求成功但没有收到内容，可能上游返回为空或该模型不支持流式。可以关闭「流式输出」再试。', ms: total, status: res.status, raw: raw.slice(0, 3000) })
        return
      }
      setResult({
        ok: true,
        content: accContent,
        reasoning: accReasoning || undefined,
        ttftMs: firstTokenMs,
        ms: total,
        status: res.status,
        raw: raw.slice(0, 4000),
      })
    } catch (e) {
      const aborted = (e as Error)?.name === 'AbortError' || controller.signal.aborted
      const total = Math.round(performance.now() - started)
      if (aborted) {
        setResult(
          accContent || accReasoning
            ? { ok: true, content: accContent, reasoning: accReasoning || undefined, ttftMs: firstTokenMs, ms: total, status: 200, aborted: true }
            : { ok: false, error: '已取消请求', ms: total }
        )
      } else {
        setResult({ ok: false, error: '网络异常，请检查 Base URL 与 Key 后重试。', ms: total })
      }
    } finally {
      setLoading(false)
      if (abortRef.current === controller) abortRef.current = null
    }
  }

  const snippets = useMemo<Record<Lang, string>>(() => {
    const keyMask = apiKey.trim() ? `${apiKey.trim().slice(0, 7)  }…` : 'sk-你的密钥'
    const safeModel = model || '模型名'
    const safeMessages = messages.map((m) => ({ role: m.role, content: m.content.slice(0, 120) }))
    const body = JSON.stringify({ model: safeModel, messages: safeMessages, stream: streamMode })
    const curl = `curl ${BASE_URL}/chat/completions \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer ${keyMask}" \\
  -d '${body.replaceAll("'", "'\\\\''")}'`
    const pyMessages = safeMessages
      .map((m) => `        {"role": "${m.role}", "content": ${JSON.stringify(m.content)}}`)
      .join(',\n')
    const python = `from openai import OpenAI

client = OpenAI(
    api_key="${keyMask}",
    base_url="${BASE_URL}",
)

resp = client.chat.completions.create(
    model="${safeModel}",
    messages=[
${pyMessages}
    ],
    stream=${streamMode ? 'True' : 'False'},
)
${streamMode ? `for chunk in resp:
    piece = chunk.choices[0].delta.content
    if piece:
        print(piece, end="", flush=True)` : `print(resp.choices[0].message.content)`}`
    const nodeMessages = safeMessages
      .map((m) => `    { role: '${m.role}', content: ${JSON.stringify(m.content)} },`)
      .join('\n')
    const node = `import OpenAI from 'openai'

const client = new OpenAI({
  apiKey: '${keyMask}',
  baseURL: '${BASE_URL}',
})

const stream = await client.chat.completions.create({
  model: '${safeModel}',
  messages: [
${nodeMessages}
  ],
  stream: ${streamMode},
})

for await (const chunk of stream) {
  process.stdout.write(chunk.choices[0]?.delta?.content ?? '')
}`
    return { curl, python, node }
  }, [apiKey, model, messages, streamMode])

  const copySnippet = async (which: Lang) => {
    const typedKey = apiKey.trim()
    const text = typedKey
      ? snippets[which].replaceAll(`${typedKey.slice(0, 7)  }…`, typedKey)
      : snippets[which]
    const ok = await robustCopyText(text)
    if (!ok) {
      toast.error('复制失败，请手动选择复制')
      return
    }
    setCopied(which)
    window.setTimeout(() => setCopied((cur) => (cur === which ? null : cur)), 1600)
    toast.success(typedKey ? '已复制代码片段（含完整密钥）' : '已复制代码模板，请先填入 API Key')
  }

  const hasOutput = Boolean(result?.content || result?.reasoning || result?.error)

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>API 调试台</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='x6-page x6-playground'>
          <DeveloperSubnav />
          <section className='x6-card x6-pg-hero'>
            <span className='x6-ico'><Terminal className='h-[18px] w-[18px]' /></span>
            <div className='min-w-0 flex-1'>
              <h1>API 调试台</h1>
              <p>直接向 <code>/v1/chat/completions</code> 发真实请求，不经过站内对话额度；请求按实际 token 从 API Key 所属账户余额扣费。</p>
            </div>
          </section>

          <div className='grid gap-4 lg:grid-cols-[minmax(0,1.05fr)_minmax(0,0.95fr)] lg:items-start'>
            <section className='x6-card min-w-0 space-y-4'>
              <div className='grid gap-1.5'>
                <div className='flex items-center justify-between gap-2'>
                  <Label htmlFor='pg-key'>API Key</Label>
                  {myKeys.length > 0 && (
                    <select
                      aria-label='从我的密钥填入'
                      value=''
                      disabled={fillBusy}
                      onChange={(e) => void fillFromMyKey(e.target.value)}
                      className='h-8 max-w-[190px] rounded-lg border border-border bg-background px-2 text-[11px] text-muted-foreground outline-none'
                    >
                      <option value=''>{fillBusy ? '读取中…' : '从我的密钥填入…'}</option>
                      {myKeys.map((k) => (
                        <option key={k.id} value={k.id}>{k.name}</option>
                      ))}
                    </select>
                  )}
                </div>
                <Input
                  id='pg-key'
                  type='password'
                  value={apiKey}
                  onChange={(e) => setApiKey(e.target.value)}
                  placeholder='sk-... 粘贴你的 API 密钥'
                  className='h-10 font-mono text-xs sm:text-sm'
                  autoComplete='off'
                />
                <p className='text-muted-foreground text-[11px]'>
                  还没有密钥？到<Link to='/developer/keys' className='text-primary mx-1 hover:underline'>API 密钥页</Link>新建，或从右上角直接选一把已启用的密钥。
                </p>
              </div>

              <div className='grid gap-1.5'>
                <Label htmlFor='pg-model'>模型</Label>
                {tierData ? (
                  <>
                    <Input
                      id='pg-model'
                      list='pg-model-options'
                      value={model}
                      onChange={(e) => setModel(e.target.value)}
                      placeholder='输入或选择完整模型名（含后缀）'
                      className='h-10 font-mono text-xs sm:text-sm'
                      autoComplete='off'
                    />
                    <datalist id='pg-model-options'>
                      {models.map((m) => (
                        <option key={m.model} value={m.model}>
                          {m.model}{m.free ? ' · 有免费线路' : ''}
                        </option>
                      ))}
                    </datalist>
                  </>
                ) : (
                  <Skeleton className='h-10 w-full rounded-xl' />
                )}
                <p className='text-muted-foreground text-[11px]'>模型名可从模型广场复制；完整模型名包含后缀，不要自行删减。</p>
              </div>

              <div className='grid gap-1.5'>
                <Label htmlFor='pg-system'>System 提示词（可选）</Label>
                <Input id='pg-system' value={system} onChange={(e) => setSystem(e.target.value)} placeholder='例如：你是一个简洁的中文助手' className='h-10' />
              </div>

              <div className='grid gap-1.5'>
                <div className='flex items-center justify-between gap-2'>
                  <Label htmlFor='pg-prompt'>用户消息</Label>
                  <div className='flex flex-wrap items-center gap-1'>
                    {PRESETS.map((p) => (
                      <button
                        key={p.label}
                        type='button'
                        onClick={() => setPrompt(p.prompt)}
                        className='rounded-full border border-border bg-muted/40 px-2 py-0.5 text-[10px] text-muted-foreground transition-colors hover:border-primary/30 hover:text-foreground'
                      >
                        {p.label}
                      </button>
                    ))}
                  </div>
                </div>
                <textarea
                  id='pg-prompt'
                  rows={4}
                  value={prompt}
                  onChange={(e) => setPrompt(e.target.value)}
                  className='w-full resize-y rounded-xl border border-border bg-background px-3 py-2 text-sm leading-relaxed outline-none focus:border-primary/50'
                />
              </div>

              <div className='flex items-center justify-between gap-3 rounded-2xl border border-border bg-muted/30 px-3.5 py-3'>
                <div>
                  <div className='text-xs font-medium text-foreground'>流式输出（Stream）</div>
                  <div className='mt-0.5 text-[11px] text-muted-foreground'>
                    {streamMode ? '逐字返回，实时显示首字延迟与生成内容' : '等待完整响应后一次性返回，便于查看原始 JSON'}
                  </div>
                </div>
                <button
                  type='button'
                  role='switch'
                  aria-checked={streamMode}
                  onClick={() => setStreamMode((v) => !v)}
                  className={cn(
                    'relative h-6 w-11 shrink-0 rounded-full border transition-colors',
                    streamMode ? 'border-primary bg-primary' : 'border-border bg-muted'
                  )}
                >
                  <span
                    className={cn(
                      'absolute top-0.5 h-[18px] w-[18px] rounded-full bg-white shadow-sm transition-transform',
                      streamMode ? 'translate-x-[21px]' : 'translate-x-[2px]'
                    )}
                  />
                </button>
              </div>

              <div className='flex flex-wrap items-center gap-2'>
                {loading ? (
                  <Button type='button' variant='destructive' onClick={() => abortRef.current?.abort()}>
                    <Square className='h-3.5 w-3.5 fill-current' />
                    停止生成
                  </Button>
                ) : (
                  <Button type='button' onClick={() => void handleSend()} disabled={!tierData}>
                    <Play className='h-4 w-4' />
                    发送请求
                  </Button>
                )}
                <span className='text-[11px] text-muted-foreground'>
                  {streamMode ? '使用 SSE 流式返回' : 'stream: false'}
                </span>
              </div>
            </section>

            <div className='min-w-0 space-y-4'>
              <section className='x6-card p-4 sm:p-5'>
                <div className='mb-3 flex flex-wrap items-center justify-between gap-2'>
                  <h2 className='text-sm font-semibold text-foreground'>响应</h2>
                  <div className='flex flex-wrap items-center gap-1.5'>
                    {result?.ttftMs != null && (
                      <span className='inline-flex items-center gap-1 rounded-full bg-primary/10 px-2 py-1 text-[11px] font-medium text-primary'>
                        <Timer className='h-3 w-3' />
                        首字 {result.ttftMs} ms
                      </span>
                    )}
                    {result?.ms != null && (
                      <span className='inline-flex items-center gap-1 rounded-full bg-muted px-2 py-1 text-[11px] text-muted-foreground'>
                        <Clock className='h-3 w-3' />
                        {result.ms} ms · HTTP {result.status ?? '—'}
                      </span>
                    )}
                  </div>
                </div>

                {loading && !hasOutput ? (
                  <div className='flex items-center gap-2 rounded-2xl bg-muted/40 p-3 text-xs text-muted-foreground'>
                    <Loader2 className='h-4 w-4 animate-spin' />
                    正在等待上游模型回复…
                  </div>
                ) : result ? (
                  result.ok ? (
                    <div className='space-y-2.5'>
                      <div className='flex flex-wrap items-center gap-2 text-xs font-medium text-emerald-600 dark:text-emerald-400'>
                        <CheckCircle2 className='h-4 w-4' />
                        {result.aborted ? '已停止生成（保留已输出内容）' : loading ? '正在生成…' : '请求成功'}
                        {loading && <Loader2 className='h-3.5 w-3.5 animate-spin' />}
                      </div>
                      {result.reasoning && (
                        <details className='rounded-2xl border border-border bg-muted/30 px-3 py-2 text-xs text-muted-foreground'>
                          <summary className='cursor-pointer select-none'>思考过程</summary>
                          <pre className='mt-2 max-h-40 overflow-auto whitespace-pre-wrap break-words font-sans leading-relaxed'>{result.reasoning}</pre>
                        </details>
                      )}
                      <pre className='min-h-[120px] max-h-[400px] overflow-auto whitespace-pre-wrap break-words rounded-2xl bg-muted/40 p-3.5 text-xs leading-relaxed text-foreground'>
                        {result.content || (loading ? '等待首个 token…' : '（没有文本内容）')}
                      </pre>
                      {result.raw && (
                        <details className='rounded-2xl border border-border bg-muted/20 px-3 py-2 text-xs text-muted-foreground'>
                          <summary className='cursor-pointer select-none'>原始响应（截断显示）</summary>
                          <pre className='mt-2 max-h-48 overflow-auto whitespace-pre-wrap break-all font-mono text-[10px] leading-relaxed'>{result.raw}</pre>
                        </details>
                      )}
                    </div>
                  ) : (
                    <div className='space-y-2'>
                      <div className='flex items-center gap-1.5 text-xs font-medium text-red-600 dark:text-red-400'>
                        <AlertCircle className='h-4 w-4' />
                        请求失败
                      </div>
                      <pre className='max-h-[260px] overflow-auto whitespace-pre-wrap break-words rounded-2xl bg-red-50 p-3 text-xs leading-relaxed text-red-700 dark:bg-red-500/10 dark:text-red-300'>
                        {result.error}
                      </pre>
                    </div>
                  )
                ) : (
                  <div className='flex min-h-[120px] flex-col items-center justify-center rounded-2xl bg-muted/30 p-4 text-center text-xs leading-relaxed text-muted-foreground'>
                    <Play className='mb-2 h-5 w-5 text-muted-foreground/50' />
                    填写 Key、选好模型后点击「发送请求」
                    <br />
                    这里会显示流式回复、首字延迟、总耗时与 HTTP 状态。
                  </div>
                )}
              </section>

              <section className='x6-card overflow-hidden p-0 gap-0'>
                <div className='flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3 sm:px-5'>
                  <div className='flex items-center gap-1.5 text-sm font-semibold text-foreground'>
                    <KeyRound className='h-4 w-4 text-primary' />
                    等价请求
                  </div>
                  <div className='flex items-center gap-1.5'>
                    <div className='astra-code-tabs' role='tablist' aria-label='代码语言'>
                      {([
                        { key: 'curl', label: 'cURL' },
                        { key: 'python', label: 'Python' },
                        { key: 'node', label: 'Node.js' },
                      ] as { key: Lang; label: string }[]).map((item) => (
                        <button
                          key={item.key}
                          type='button'
                          role='tab'
                          aria-selected={lang === item.key}
                          data-active={lang === item.key}
                          className='astra-code-tab'
                          onClick={() => setLang(item.key)}
                        >
                          {item.label}
                        </button>
                      ))}
                    </div>
                    <Button type='button' variant='outline' size='sm' className='h-8 rounded-xl px-2.5 text-xs' onClick={() => void copySnippet(lang)}>
                      {copied === lang ? <Check className='h-3.5 w-3.5 text-emerald-600' /> : <Copy className='h-3.5 w-3.5' />}
                      {copied === lang ? '已复制' : '复制'}
                    </Button>
                  </div>
                </div>
                <div className='astra-code-shell !rounded-none !border-0'>
                  <pre className='astra-code max-h-[380px] overflow-auto'>
                    <code>{snippets[lang]}</code>
                  </pre>
                </div>
                <p className='border-t border-border px-4 py-2.5 text-[11px] leading-relaxed text-muted-foreground sm:px-5'>
                  页面显示时密钥打码；复制时会自动带上当前填入的完整 Key，请勿把代码提交到公开仓库。Base URL 固定为 <span className='font-mono'>{BASE_URL}</span>。
                </p>
              </section>
            </div>
          </div>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
