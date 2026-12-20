import { getFreshAuthHeaders } from '@/lib/api'

import type { Usage } from './types'

export interface StreamResult {
  ok: boolean
  aborted?: boolean
  error?: string
  code?: string
  status?: number
  /** 是否适合自动切换到下一个候选模型重试 */
  retryable?: boolean
}

export interface StreamOptions {
  isLoggedIn: boolean
  onContent?: (chunk: string) => void
  onReasoning?: (chunk: string) => void
  onUsage?: (usage: Usage) => void
  onFirstToken?: () => void
  connectTimeoutMs?: number
  idleTimeoutMs?: number
  /** 默认走站内 /pg/chat/completions；Agent 独立模式传 /api/xj/agent/provider/chat */
  endpoint?: string
}

const DEFAULT_CONNECT_TIMEOUT_MS = 30_000
const DEFAULT_IDLE_TIMEOUT_MS = 180_000
const ERROR_BODY_LIMIT = 64 * 1024

type TimeoutKind = 'connect' | 'idle'

// 不同上游对缓存的字段名不完全一致，统一归到 prompt_tokens_details.cached_tokens
function normalizeUsage(raw: Record<string, unknown>): Usage {
  const u = raw as Usage & {
    prompt_cache_hit_tokens?: number
    cache_read_input_tokens?: number
  }
  const cached =
    u.prompt_tokens_details?.cached_tokens ??
    u.prompt_cache_hit_tokens ??
    u.cache_read_input_tokens
  const cachedNum = Number(cached)
  return {
    ...u,
    prompt_tokens_details:
      cached != null && Number.isFinite(cachedNum)
        ? { cached_tokens: cachedNum }
        : u.prompt_tokens_details,
  }
}

function extractText(value: unknown): string {
  if (typeof value === 'string') return value
  if (Array.isArray(value)) {
    let out = ''
    for (const part of value) {
      if (typeof part === 'string') {
        out += part
      } else if (part && typeof part === 'object') {
        const text = (part as { text?: unknown }).text
        if (typeof text === 'string') out += text
      }
    }
    return out
  }
  return ''
}

function readApiError(j: unknown): { message: string; code: string } | null {
  if (!j || typeof j !== 'object') return null
  const obj = j as Record<string, unknown>
  const rawErr = obj.error
  if (rawErr) {
    if (typeof rawErr === 'string') {
      return { message: rawErr, code: typeof obj.code === 'string' ? obj.code : '' }
    }
    if (typeof rawErr === 'object') {
      const e = rawErr as Record<string, unknown>
      const message =
        typeof e.message === 'string'
          ? e.message
          : typeof obj.message === 'string'
            ? obj.message
            : '请求失败'
      return { message, code: String(e.code || e.type || obj.code || '') }
    }
  }
  if (obj.success === false) {
    return {
      message: typeof obj.message === 'string' ? obj.message : '请求失败',
      code: String(obj.code || ''),
    }
  }
  return null
}

async function readTextLimited(res: Response, limit = ERROR_BODY_LIMIT): Promise<string> {
  const reader = res.body?.getReader()
  if (!reader) return ''
  const decoder = new TextDecoder()
  let out = ''
  let bytes = 0
  try {
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      if (value) {
        bytes += value.byteLength
        out += decoder.decode(value, { stream: true })
      }
      if (bytes >= limit) {
        try {
          await reader.cancel()
        } catch {
          // ignore
        }
        break
      }
    }
    out += decoder.decode()
  } catch {
    // 读取错误时保留已经拿到的内容
  } finally {
    try {
      reader.releaseLock()
    } catch {
      // ignore
    }
  }
  return out.length > limit ? out.slice(0, limit) : out
}

/**
 * 调用站内对话接口 /pg/chat/completions（流式）。
 * 登录用户带登录态（和官网仪表盘同一套 access token）；游客不带 Authorization，由后端按游客处理。
 */
export function streamChat(
  payload: Record<string, unknown>,
  opts: StreamOptions
): { promise: Promise<StreamResult>; stop: () => void } {
  const controller = new AbortController()
  const connectTimeoutMs = opts.connectTimeoutMs ?? DEFAULT_CONNECT_TIMEOUT_MS
  const idleTimeoutMs = opts.idleTimeoutMs ?? DEFAULT_IDLE_TIMEOUT_MS
  let stopRequested = false

  const promise = (async (): Promise<StreamResult> => {
    let headers: Record<string, string> = { 'Content-Type': 'application/json' }
    if (opts.isLoggedIn) {
      try {
        const authHeaders = await getFreshAuthHeaders()
        headers = { ...authHeaders, ...headers }
      } catch {
        return {
          ok: false,
          status: 401,
          code: 'auth_expired',
          error: '登录状态已过期，请刷新页面重新登录',
          retryable: false,
        }
      }
    }
    if (stopRequested) return { ok: true, aborted: true }

    let connectTimer: ReturnType<typeof setTimeout> | null = null
    let idleTimer: ReturnType<typeof setTimeout> | null = null
    let timeoutKind: TimeoutKind | null = null
    let reader: ReadableStreamDefaultReader<Uint8Array> | null = null

    const clearConnectTimer = () => {
      if (connectTimer != null) {
        clearTimeout(connectTimer)
        connectTimer = null
      }
    }
    const clearIdleTimer = () => {
      if (idleTimer != null) {
        clearTimeout(idleTimer)
        idleTimer = null
      }
    }
    const clearTimers = () => {
      clearConnectTimer()
      clearIdleTimer()
    }
    const armConnectTimer = () => {
      clearConnectTimer()
      connectTimer = setTimeout(() => {
        if (controller.signal.aborted) return
        timeoutKind = 'connect'
        controller.abort()
      }, connectTimeoutMs)
    }
    const armIdleTimer = () => {
      clearIdleTimer()
      idleTimer = setTimeout(() => {
        if (controller.signal.aborted) return
        timeoutKind = 'idle'
        controller.abort()
      }, idleTimeoutMs)
    }
    const timeoutResult = (): StreamResult =>
      timeoutKind === 'connect'
        ? {
            ok: false,
            error: '连接服务器超时，请检查网络后重试',
            code: 'connect_timeout',
            retryable: true,
          }
        : {
            ok: false,
            error: '模型响应超时，请重试',
            code: 'stream_timeout',
            retryable: true,
          }

    try {
      armConnectTimer()
      let res: Response
      try {
        res = await fetch(opts.endpoint || '/pg/chat/completions', {
          method: 'POST',
          headers,
          body: JSON.stringify(payload),
          signal: controller.signal,
        })
      } catch {
        if (stopRequested) return { ok: true, aborted: true }
        if (timeoutKind) return timeoutResult()
        return {
          ok: false,
          error: '网络连接失败，请检查网络后重试',
          code: 'network_error',
          retryable: true,
        }
      } finally {
        clearConnectTimer()
      }

      if (!res.ok) {
        let msg = `请求失败（HTTP ${res.status}）`
        let code = ''
        const errContentType = (res.headers.get('content-type') || '').toLowerCase()
        const text = await readTextLimited(res)
        if (stopRequested) return { ok: true, aborted: true }
        if (text) {
          try {
            const j: unknown = JSON.parse(text)
            const err = readApiError(j)
            if (err) {
              msg = err.message
              code = err.code
            } else if (j && typeof j === 'object') {
              const obj = j as Record<string, unknown>
              if (typeof obj.message === 'string') msg = obj.message
            }
          } catch {
            if (!errContentType.includes('text/html')) {
              msg = text.trim().slice(0, 200) || msg
            }
          }
        }
        const retryable = res.status === 429 || res.status >= 500
        return { ok: false, status: res.status, error: msg, code, retryable }
      }

      let firstTokenMarked = false
      const markFirstToken = () => {
        if (firstTokenMarked) return
        firstTokenMarked = true
        opts.onFirstToken?.()
      }

      const contentType = (res.headers.get('content-type') || '').toLowerCase()
      const isHtml = contentType.includes('text/html')
      const isJson = contentType.includes('application/json') || contentType.includes('+json')

      // 某些网关/错误页会在 HTTP 200 下返回 JSON 或 HTML；这里明确区分，不能当空回复成功。
      if (isHtml) {
        return {
          ok: false,
          status: res.status,
          code: 'invalid_response',
          error: '服务暂时返回了错误页面，请稍后重试',
          retryable: true,
        }
      }

      const applyCompletionPayload = (parsed: unknown): StreamResult => {
        const err = readApiError(parsed)
        if (err) {
          return {
            ok: false,
            status: res.status,
            code: err.code,
            error: err.message,
            retryable: true,
          }
        }
        if (!parsed || typeof parsed !== 'object') {
          return {
            ok: false,
            status: res.status,
            code: 'invalid_response',
            error: '服务返回格式异常，请重试',
            retryable: true,
          }
        }
        const root = parsed as Record<string, unknown>
        const choices = Array.isArray(root.choices) ? root.choices : []
        const first =
          choices[0] && typeof choices[0] === 'object'
            ? (choices[0] as Record<string, unknown>)
            : null
        const message = first?.message
        const delta = first?.delta
        const source =
          message && typeof message === 'object'
            ? (message as Record<string, unknown>)
            : delta && typeof delta === 'object'
              ? (delta as Record<string, unknown>)
              : null
        let gotOutput = false
        if (source) {
          const r = extractText(source.reasoning_content ?? source.reasoning)
          if (r) {
            gotOutput = true
            markFirstToken()
            opts.onReasoning?.(r)
          }
          const c = extractText(source.content)
          if (c) {
            gotOutput = true
            markFirstToken()
            opts.onContent?.(c)
          }
        }
        if (root.usage && typeof root.usage === 'object') {
          opts.onUsage?.(normalizeUsage(root.usage as Record<string, unknown>))
        }
        if (gotOutput) return { ok: true }
        return {
          ok: false,
          status: res.status,
          code: choices.length ? 'empty_response' : 'invalid_response',
          error: choices.length ? '模型没有返回内容，请重试' : '服务返回格式异常，请重试',
          retryable: true,
        }
      }

      if (isJson) {
        const text = await readTextLimited(res, 512 * 1024)
        if (stopRequested) return { ok: true, aborted: true }
        if (!text.trim()) {
          return {
            ok: false,
            status: res.status,
            code: 'empty_response',
            error: '服务返回为空响应，请重试',
            retryable: true,
          }
        }
        try {
          return applyCompletionPayload(JSON.parse(text))
        } catch {
          return {
            ok: false,
            status: res.status,
            code: 'invalid_response',
            error: '服务返回格式异常，请重试',
            retryable: true,
          }
        }
      }

      reader = res.body?.getReader() ?? null
      if (!reader) {
        return {
          ok: false,
          code: 'stream_unsupported',
          error: '当前浏览器不支持流式读取',
          retryable: false,
        }
      }

      const decoder = new TextDecoder()
      let buf = ''
      let rawPrefix = ''
      let parsedAny = false
      let sawOutput = false
      let finishReason = ''
      let eventData: string[] = []

      const appendRaw = (chunk: string) => {
        if (rawPrefix.length >= ERROR_BODY_LIMIT) return
        rawPrefix += chunk
        if (rawPrefix.length > ERROR_BODY_LIMIT) rawPrefix = rawPrefix.slice(0, ERROR_BODY_LIMIT)
      }

      const dispatchEvent = (): StreamResult | null => {
        if (eventData.length === 0) return null
        const data = eventData.join('\n')
        eventData = []
        const trimmed = data.trim()
        if (!trimmed) return null
        if (trimmed === '[DONE]') {
          if (sawOutput) return { ok: true }
          if (finishReason === 'content_filter') {
            return {
              ok: false,
              status: res.status,
              code: 'content_filter',
              error: '内容被安全策略拦截，请调整提问后重试',
              retryable: false,
            }
          }
          return {
            ok: false,
            status: res.status,
            code: 'empty_response',
            error: '模型没有返回内容，请重试',
            retryable: true,
          }
        }
        let parsed: unknown
        try {
          parsed = JSON.parse(trimmed)
        } catch {
          return null
        }
        parsedAny = true
        if (!parsed || typeof parsed !== 'object') return null
        const j = parsed as Record<string, unknown>
        const err = readApiError(j)
        if (err) {
          return { ok: false, code: err.code, error: err.message, retryable: true }
        }
        if (j.usage && typeof j.usage === 'object') {
          opts.onUsage?.(normalizeUsage(j.usage as Record<string, unknown>))
        }
        const choices = Array.isArray(j.choices) ? j.choices : []
        const first =
          choices[0] && typeof choices[0] === 'object'
            ? (choices[0] as Record<string, unknown>)
            : null
        if (!first) return null
        if (typeof first.finish_reason === 'string' && first.finish_reason) {
          finishReason = first.finish_reason
        }
        const delta =
          first.delta && typeof first.delta === 'object'
            ? (first.delta as Record<string, unknown>)
            : null
        if (delta) {
          const r = extractText(delta.reasoning_content ?? delta.reasoning)
          if (r) {
            sawOutput = true
            markFirstToken()
            opts.onReasoning?.(r)
          }
          const c = extractText(delta.content)
          if (c) {
            sawOutput = true
            markFirstToken()
            opts.onContent?.(c)
          }
        }
        return null
      }

      const handleLine = (rawLine: string): StreamResult | null => {
        const line = rawLine.endsWith('\r') ? rawLine.slice(0, -1) : rawLine
        if (line === '') return dispatchEvent()
        if (line.startsWith(':')) return null
        if (line.startsWith('data:')) {
          let value = line.slice(5)
          if (value.startsWith(' ')) value = value.slice(1)
          eventData.push(value)
          return null
        }
        // event:/id:/retry: 等字段不影响 OpenAI 兼容格式的内容解析
        return null
      }

      armIdleTimer()
      for (;;) {
        const { done, value } = await reader.read()
        if (done) break
        armIdleTimer()
        if (!value) continue
        const chunk = decoder.decode(value, { stream: true })
        appendRaw(chunk)
        buf += chunk
        let nl = buf.indexOf('\n')
        while (nl >= 0) {
          const line = buf.slice(0, nl)
          buf = buf.slice(nl + 1)
          const r = handleLine(line)
          if (r) return r
          nl = buf.indexOf('\n')
        }
      }

      const tail = decoder.decode()
      if (tail) {
        appendRaw(tail)
        buf += tail
      }
      if (buf.trim()) {
        const r = handleLine(buf)
        if (r) return r
      }
      const finalEvent = dispatchEvent()
      if (finalEvent) return finalEvent

      if (!parsedAny) {
        if (rawPrefix.trim()) {
          try {
            return applyCompletionPayload(JSON.parse(rawPrefix))
          } catch {
            // 非 JSON 的响应正文（可能是错误页）继续走下面的统一错误
          }
        }
        return {
          ok: false,
          status: res.status,
          code: rawPrefix.trim() ? 'invalid_response' : 'empty_response',
          error: rawPrefix.trim() ? '服务返回了无法解析的内容，请重试' : '服务返回为空响应，请重试',
          retryable: true,
        }
      }

      if (!sawOutput) {
        if (finishReason === 'content_filter') {
          return {
            ok: false,
            status: res.status,
            code: 'content_filter',
            error: '内容被安全策略拦截，请调整提问后重试',
            retryable: false,
          }
        }
        return {
          ok: false,
          status: res.status,
          code: 'empty_response',
          error: '模型没有返回内容，请重试',
          retryable: true,
        }
      }

      // 有些兼容上游会省略 [DONE]；只要确实收到了模型内容就按成功收尾。
      return { ok: true }
    } catch {
      if (stopRequested) return { ok: true, aborted: true }
      if (timeoutKind) return timeoutResult()
      return {
        ok: false,
        error: '连接中断，请重试',
        code: 'network_error',
        retryable: true,
      }
    } finally {
      clearTimers()
      if (reader) {
        try {
          await reader.cancel()
        } catch {
          // ignore
        }
        try {
          reader.releaseLock()
        } catch {
          // ignore
        }
      }
    }
  })()

  return {
    promise,
    stop: () => {
      stopRequested = true
      try {
        controller.abort()
      } catch {
        // ignore
      }
    },
  }
}