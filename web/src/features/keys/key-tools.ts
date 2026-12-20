import { fetchTokenKey } from './api'

export const API_BASE_URL = 'https://xingji.badhope.top/v1'
export const API_ORIGIN = 'https://xingji.badhope.top'

const revealedKeys = new Map<number, string>()

export function fullKey(raw: string): string {
  const value = raw.trim()
  return value.startsWith('sk-') ? value : `sk-${value}`
}

export function getCachedKey(id: number): string | undefined {
  return revealedKeys.get(id)
}

export function rememberKey(id: number, raw: string): string {
  const key = fullKey(raw)
  revealedKeys.set(id, key)
  return key
}

export type ResolveKeyResult =
  | { ok: true; key: string }
  | { ok: false; error: string }

export async function resolveKey(id: number): Promise<ResolveKeyResult> {
  const cached = revealedKeys.get(id)
  if (cached) return { ok: true, key: cached }

  const controller = new AbortController()
  const timer = window.setTimeout(() => controller.abort(), 12_000)
  try {
    const res = await fetchTokenKey(id, controller.signal)
    if (!res.success || !res.data?.key) {
      return { ok: false, error: res.message || '获取完整密钥失败，请稍后重试' }
    }
    return { ok: true, key: rememberKey(id, res.data.key) }
  } catch (error) {
    const aborted =
      (error as { name?: string } | null)?.name === 'CanceledError' ||
      (error as { name?: string } | null)?.name === 'AbortError' ||
      (error as { code?: string } | null)?.code === 'ERR_CANCELED'
    return {
      ok: false,
      error: aborted
        ? '获取密钥超时，请检查网络后重试'
        : '获取完整密钥失败，请检查网络后重试',
    }
  } finally {
    window.clearTimeout(timer)
  }
}

/**
 * Clipboard writes can hang when a browser keeps a permission prompt open.
 * Race a short timeout against the async API, then fall back to the legacy
 * synchronous path so the copy action never leaves the button spinning.
 */
export async function copyText(text: string): Promise<boolean> {
  if (typeof document === 'undefined') return false
  let copied = false
  try {
    if (navigator.clipboard?.writeText && window.isSecureContext) {
      copied = await Promise.race<boolean>([
        navigator.clipboard.writeText(text).then(
          () => true,
          () => false
        ),
        new Promise<boolean>((resolve) => window.setTimeout(() => resolve(false), 1200)),
      ])
    }
  } catch {
    copied = false
  }
  if (copied) return true

  try {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.setAttribute('readonly', '')
    ta.style.position = 'fixed'
    ta.style.top = '0'
    ta.style.left = '0'
    ta.style.opacity = '0'
    ta.style.pointerEvents = 'none'
    document.body.appendChild(ta)
    ta.focus()
    ta.select()
    ta.setSelectionRange(0, text.length)
    const ok = document.execCommand('copy')
    document.body.removeChild(ta)
    return ok
  } catch {
    return false
  }
}

export function buildCurl(model: string, key: string) {
  const modelName = model.trim() || '从模型广场复制的完整模型名'
  return `curl ${API_BASE_URL}/chat/completions \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer ${key}" \\
  -d '{
    "model": "${modelName}",
    "messages": [{"role":"user","content":"你好"}],
    "stream": true
  }'`
}

export function buildPython(model: string, key: string) {
  const modelName = model.trim() || '从模型广场复制的完整模型名'
  return `from openai import OpenAI

client = OpenAI(
    api_key="${key}",
    base_url="${API_BASE_URL}",
)

resp = client.chat.completions.create(
    model="${modelName}",
    messages=[{"role": "user", "content": "你好"}],
)
print(resp.choices[0].message.content)`
}

export function buildJs(model: string, key: string) {
  const modelName = model.trim() || '从模型广场复制的完整模型名'
  return `import OpenAI from 'openai'

const client = new OpenAI({
  apiKey: '${key}',
  baseURL: '${API_BASE_URL}',
})

const res = await client.chat.completions.create({
  model: '${modelName}',
  messages: [{ role: 'user', content: '你好' }],
})
console.log(res.choices[0].message.content)`
}

export function buildAccessText(model: string, key: string) {
  return `Base URL: ${API_BASE_URL}
API Key: ${key}
Model: ${model.trim() || '从模型广场复制完整模型名'}`
}
