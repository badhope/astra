import type { Attachment } from './types'

export const ATTACHMENT_ACCEPT =
  'image/*,.txt,.md,.markdown,.json,.csv,.tsv,.log,.py,.js,.ts,.tsx,.jsx,.html,.css,.xml,.yaml,.yml,.toml,.ini,.sh,.sql,.go,.java,.c,.cpp,.h,.rs,.rb,.php,.vue,.svelte,.pdf,.docx,.xlsx,.pptx'

const TEXT_EXT =
  /\.(txt|md|markdown|json|csv|tsv|log|py|js|ts|tsx|jsx|html|css|xml|yaml|yml|toml|ini|sh|sql|go|java|c|cpp|h|rs|rb|php|vue|svelte|conf|env)$/i

const MAX_TEXT = 300000
const MAX_BYTES = 8 * 1024 * 1024
const MAX_DOC_BYTES = 20 * 1024 * 1024

function newId(): string {
  return Math.random().toString(36).slice(2, 10) + Date.now().toString(36)
}

function capText(text: string): string {
  const clean = text.replace(/\u0000/g, '').replace(/\r\n/g, '\n').trim()
  return clean.length > MAX_TEXT ? clean.slice(0, MAX_TEXT) + '\n…（内容过长已截断）' : clean
}

function xmlDoc(text: string): Document {
  return new DOMParser().parseFromString(text, 'application/xml')
}

async function parseDocx(buf: ArrayBuffer): Promise<string> {
  const mod = (await import('mammoth')) as unknown as { default?: unknown; extractRawText?: (o: { arrayBuffer: ArrayBuffer }) => Promise<{ value: string }> }
  const mammoth = (mod.default || mod) as { extractRawText: (o: { arrayBuffer: ArrayBuffer }) => Promise<{ value: string }> }
  const res = await mammoth.extractRawText({ arrayBuffer: buf })
  return res.value || ''
}

async function parsePdf(buf: ArrayBuffer): Promise<string> {
  const mod = (await import('pdfjs-dist')) as unknown as {
    GlobalWorkerOptions: { workerSrc: string }
    getDocument: (o: Record<string, unknown>) => { promise: Promise<{ numPages: number; getPage: (n: number) => Promise<{ getTextContent: () => Promise<{ items: Array<{ str?: string; hasEOL?: boolean }> }> }> }> }
  }
  const pdfjs = (mod as unknown as { default?: typeof mod }).default || mod
  try {
    const workerMod = (await import('pdfjs-dist/build/pdf.worker.min.mjs?url')) as unknown as { default?: string }
    const workerSrc = workerMod.default || (workerMod as unknown as string)
    if (workerSrc) pdfjs.GlobalWorkerOptions.workerSrc = String(workerSrc)
  } catch {
    // 如果打包器没有产出 worker 资源，pdfjs 会在主线程尝试解析；失败时向上抛错。
  }
  const doc = await pdfjs.getDocument({ data: new Uint8Array(buf), isEvalSupported: false, useSystemFonts: true }).promise
  const out: string[] = []
  let total = 0
  const pages = Math.min(doc.numPages, 120)
  for (let i = 1; i <= pages; i++) {
    const page = await doc.getPage(i)
    const tc = await page.getTextContent()
    let line = ''
    const lines: string[] = []
    for (const item of tc.items) {
      const s = item.str || ''
      line += s
      if (item.hasEOL) {
        lines.push(line.trim())
        line = ''
      }
    }
    if (line.trim()) lines.push(line.trim())
    const chunk = lines.filter(Boolean).join('\n')
    if (chunk) {
      out.push(`【第 ${i} 页】\n${chunk}`)
      total += chunk.length
      if (total > MAX_TEXT) break
    }
  }
  return out.join('\n\n')
}

function colToIndex(ref: string): number {
  let n = 0
  for (const ch of ref.toUpperCase()) {
    if (ch < 'A' || ch > 'Z') break
    n = n * 26 + (ch.charCodeAt(0) - 64)
  }
  return Math.max(0, n - 1)
}

async function parseXlsx(buf: ArrayBuffer): Promise<string> {
  const JSZipMod = (await import('jszip')) as unknown as { default?: unknown }
  const JSZip = (JSZipMod.default || JSZipMod) as { loadAsync: (b: ArrayBuffer) => Promise<{ files: Record<string, unknown>; file: (n: string) => { async: (t: string) => Promise<string> } | null }> }
  const zip = await JSZip.loadAsync(buf)
  const sharedXml = zip.file('xl/sharedStrings.xml')
  const shared: string[] = []
  if (sharedXml) {
    const sx = xmlDoc(await sharedXml.async('string'))
    for (const si of Array.from(sx.getElementsByTagName('si'))) {
      shared.push(Array.from(si.getElementsByTagName('t')).map((t) => t.textContent || '').join(''))
    }
  }
  const names = Object.keys(zip.files)
  const sheets = names
    .filter((n) => /^xl\/worksheets\/sheet\d+\.xml$/.test(n))
    .sort((a, b) => Number((a.match(/sheet(\d+)/) || [])[1] || 0) - Number((b.match(/sheet(\d+)/) || [])[1] || 0))
  let total = 0
  const parts: string[] = []
  for (const name of sheets) {
    const f = zip.file(name)
    if (!f) continue
    const doc = xmlDoc(await f.async('string'))
    const lines: string[] = []
    for (const row of Array.from(doc.getElementsByTagName('row'))) {
      const cells = Array.from(row.getElementsByTagName('c'))
      if (!cells.length) continue
      const vals: string[] = []
      for (const c of cells) {
        const idx = colToIndex(c.getAttribute('r') || '')
        const t = c.getAttribute('t') || ''
        let val = ''
        if (t === 'inlineStr') {
          val = Array.from(c.getElementsByTagName('t')).map((x) => x.textContent || '').join('')
        } else {
          const v = c.getElementsByTagName('v')[0]
          val = v?.textContent || ''
          if (t === 's') val = shared[Number(val)] ?? ''
        }
        if (val === '') continue
        while (vals.length < idx) vals.push('')
        vals[idx] = val.replace(/\s+/g, ' ').trim()
      }
      const line = vals.join('\t').replace(/\t+$/, '')
      if (line.trim()) lines.push(line)
      if (lines.join('\n').length > MAX_TEXT) break
    }
    if (!lines.length) continue
    const sheetNo = (name.match(/sheet(\d+)/) || [])[1] || '?'
    const chunk = `【工作表 ${sheetNo}】\n${lines.join('\n')}`
    parts.push(chunk)
    total += chunk.length
    if (total > MAX_TEXT) break
  }
  return parts.join('\n\n')
}

async function parsePptx(buf: ArrayBuffer): Promise<string> {
  const JSZipMod = (await import('jszip')) as unknown as { default?: unknown }
  const JSZip = (JSZipMod.default || JSZipMod) as { loadAsync: (b: ArrayBuffer) => Promise<{ files: Record<string, unknown>; file: (n: string) => { async: (t: string) => Promise<string> } | null }> }
  const zip = await JSZip.loadAsync(buf)
  const slides = Object.keys(zip.files)
    .filter((n) => /^ppt\/slides\/slide\d+\.xml$/.test(n))
    .sort((a, b) => Number((a.match(/slide(\d+)/) || [])[1] || 0) - Number((b.match(/slide(\d+)/) || [])[1] || 0))
  const out: string[] = []
  let total = 0
  let idx = 0
  for (const name of slides) {
    idx += 1
    const f = zip.file(name)
    if (!f) continue
    const doc = xmlDoc(await f.async('string'))
    const texts = Array.from(doc.getElementsByTagName('a:t')).map((t) => (t.textContent || '').trim()).filter(Boolean)
    if (!texts.length) continue
    const chunk = `【第 ${idx} 页】\n${texts.join('\n')}`
    out.push(chunk)
    total += chunk.length
    if (total > MAX_TEXT) break
  }
  return out.join('\n\n')
}

async function readBlobText(file: File): Promise<string> {
  return file.text().catch(() => '')
}

/** 读取聊天附件：图片保持原样；文档在浏览器本地解析成文本，不上传原始文件。 */
export async function readAttachment(file: File): Promise<Attachment | null> {
  const name = file.name || 'file'
  const lower = name.toLowerCase()

  const imageExt = /\.(jpe?g|png|webp|gif)$/i.test(lower)
  if (file.type.startsWith('image/') || imageExt) {
    const mime = (file.type || '').toLowerCase()
    if (mime && !['image/jpeg', 'image/jpg', 'image/png', 'image/webp', 'image/gif'].includes(mime)) {
      throw new Error('图片仅支持 JPG / PNG / WebP / GIF')
    }
    if (file.size > MAX_BYTES) throw new Error('图片不能超过 8MB')
    const dataUrl = await new Promise<string>((resolve) => {
      const fr = new FileReader()
      fr.onload = () => resolve(String(fr.result || ''))
      fr.onerror = () => resolve('')
      fr.readAsDataURL(file)
    })
    if (!dataUrl) return null
    return { id: newId(), kind: 'image', name, dataUrl, size: file.size }
  }

  if (lower.endsWith('.pdf') || lower.endsWith('.docx') || lower.endsWith('.xlsx') || lower.endsWith('.pptx')) {
    if (file.size > MAX_DOC_BYTES) throw new Error('文档不能超过 20MB')
    const buf = await file.arrayBuffer()
    let text = ''
    let kindLabel = '文档'
    try {
      if (lower.endsWith('.pdf')) {
        kindLabel = 'PDF'
        text = await parsePdf(buf)
      } else if (lower.endsWith('.docx')) {
        kindLabel = 'Word'
        text = await parseDocx(buf)
      } else if (lower.endsWith('.xlsx')) {
        kindLabel = 'Excel'
        text = await parseXlsx(buf)
      } else {
        kindLabel = 'PPT'
        text = await parsePptx(buf)
      }
    } catch (e) {
      throw new Error(`${kindLabel} 解析失败：${(e as Error)?.message || '文件格式异常'}`)
    }
    const capped = capText(text)
    if (!capped || capped.length < 2) throw new Error(`${kindLabel} 没有提取到可读文字（扫描件/纯图片暂不支持）`)
    return { id: newId(), kind: 'text', name, text: capped, size: file.size }
  }

  const textLike = file.type.startsWith('text/') || TEXT_EXT.test(name)
  if (!textLike) return null
  if (file.size > MAX_BYTES) throw new Error('文本文件不能超过 8MB')
  const text = capText(await readBlobText(file))
  if (!text) return null
  return { id: newId(), kind: 'text', name, text, size: file.size }
}