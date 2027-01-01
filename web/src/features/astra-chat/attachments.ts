import DOMPurify from 'dompurify'

import type { Attachment } from './types'

export const ATTACHMENT_ACCEPT =
  'image/*,.svg,.txt,.md,.markdown,.json,.csv,.tsv,.log,.py,.js,.ts,.tsx,.jsx,.html,.css,.xml,.yaml,.yml,.toml,.ini,.sh,.sql,.go,.java,.c,.cpp,.h,.rs,.rb,.php,.vue,.svelte,.pdf,.docx,.xlsx,.pptx'

const TEXT_EXT =
  /\.(txt|md|markdown|json|csv|tsv|log|py|js|ts|tsx|jsx|html|css|xml|yaml|yml|toml|ini|sh|sql|go|java|c|cpp|h|rs|rb|php|vue|svelte|conf|env)$/i

const MAX_TEXT = 300000
const MAX_BYTES = 8 * 1024 * 1024
const MAX_DOC_BYTES = 20 * 1024 * 1024
const MAX_IMAGE_EDGE = 2048
const MIN_SVG_EDGE = 1024
const RASTER_IMAGE_TYPES = ['image/jpeg', 'image/jpg', 'image/png', 'image/webp', 'image/gif']

function newId(): string {
  return crypto.randomUUID()
}

function capText(text: string): string {
  const clean = text.replaceAll('\u0000', '').replaceAll('\r\n', '\n').trim()
  return clean.length > MAX_TEXT ? `${clean.slice(0, MAX_TEXT)  }\n…（内容过长已截断）` : clean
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

async function parseXlsx(buf: ArrayBuffer): Promise<string> {
  const mod = (await import('read-excel-file/browser')) as unknown as {
    default: (input: ArrayBuffer) => Promise<Array<{ sheet: string; data: unknown[][] }>>
  }
  const sheets = await mod.default(buf)
  let total = 0
  const parts: string[] = []
  for (const [index, sheet] of sheets.entries()) {
    const lines: string[] = []
    for (const row of sheet.data || []) {
      const vals = (row || []).map((value) => {
        if (value == null) return ''
        if (value instanceof Date) return value.toISOString().slice(0, 10)
        return String(value).replaceAll(/\s+/g, ' ').trim()
      })
      const line = vals.join('\t').replace(/\t+$/, '')
      if (line.trim()) lines.push(line)
      if (lines.join('\n').length > MAX_TEXT) break
    }
    if (!lines.length) continue
    const chunk = `【工作表 ${sheet.sheet || index + 1}】\n${lines.join('\n')}`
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
    const texts = [...doc.querySelectorAll('a:t')].map((t) => (t.textContent || '').trim()).filter(Boolean)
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

function loadImage(src: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const img = new Image()
    img.decoding = 'async'
    img.onload = () => resolve(img)
    img.onerror = () => reject(new Error('图片无法解码'))
    img.src = src
  })
}

function canvasPng(img: HTMLImageElement, width: number, height: number): string {
  const scale = Math.min(1, MAX_IMAGE_EDGE / Math.max(width, height))
  const cw = Math.max(1, Math.round(width * scale))
  const ch = Math.max(1, Math.round(height * scale))
  const canvas = document.createElement('canvas')
  canvas.width = cw
  canvas.height = ch
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('浏览器不支持图片转换')
  ctx.fillStyle = '#ffffff'
  ctx.fillRect(0, 0, cw, ch)
  ctx.drawImage(img, 0, 0, cw, ch)
  return canvas.toDataURL('image/png')
}

/** 用 DOMPurify 的 SVG 白名单原地清洗脚本、事件处理器、foreignObject、SMIL 动画等危险节点/属性；
 *  再保留站内策略要求的二次校验（只允许片段/data 图片引用，样式禁止外链）。 */
export function sanitizeSvgDocument(text: string): Document {
  // 先严格按 XML 解析，保留解析失败报错；缺少 xmlns 的常见手写 SVG 在解析前补全命名空间。
  const source = text.replace(/<svg\b([^>]*)>/i, (tag, attrs: string) => (/\bxmlns\s*=/i.test(attrs) ? tag : `<svg xmlns="http://www.w3.org/2000/svg"${attrs}>`))
  const doc = new DOMParser().parseFromString(source, 'image/svg+xml')
  if (doc.querySelector('parsererror')) throw new Error('SVG 解析失败，文件可能不是有效的 SVG')
  const svg = doc.documentElement
  if (!svg || svg.nodeName.toLowerCase() !== 'svg') throw new Error('SVG 解析失败，缺少 svg 根节点')
  DOMPurify.sanitize(svg, {
    USE_PROFILES: { svg: true, svgFilters: true },
    FORBID_TAGS: ['script', 'foreignObject', 'iframe', 'object', 'embed', 'link', 'meta', 'base'],
    ALLOW_DATA_ATTR: false,
    ADD_TAGS: ['use'],
    IN_PLACE: true,
  })
  if (!svg.getAttribute('xmlns')) svg.setAttribute('xmlns', 'http://www.w3.org/2000/svg')
  for (const el of [svg, ...doc.querySelectorAll('*')]) {
    const tag = (el.localName || el.nodeName).toLowerCase()
    const attrs: Attr[] = []
    for (const attr of el.attributes) attrs.push(attr)
    for (const attr of attrs) {
      const key = attr.name.toLowerCase()
      const val = attr.value.trim()
      if (key.startsWith('on') || /^javascript:/i.test(val)) el.removeAttribute(attr.name)
      else if (key === 'href' || key === 'xlink:href') {
        if (tag === 'use' ? !/^#[^\s]*$/.test(val) : !/^(#|data:image\/)/i.test(val)) el.removeAttribute(attr.name)
      } else if (key === 'style' && /@import|url\(\s*(['"]?)(https?:|\/\/)/i.test(val)) {
        el.setAttribute(attr.name, val.replaceAll(/@import[^;]*;?/gi, '').replaceAll(/url\(\s*(['"]?)(https?:|\/\/)[^)]*\)/gi, 'none'))
      }
    }
  }
  doc.querySelectorAll('style').forEach((node) => {
    if (node.textContent) node.textContent = node.textContent.replaceAll(/@import[^;]*;?/gi, '').replaceAll(/url\(\s*(['"]?)(https?:|\/\/)[^)]*\)/gi, 'none')
  })
  return doc
}

/** 把 SVG 源码清理后用浏览器渲染成 PNG：视觉模型只接受位图，不能直接吃 SVG/XML。 */
async function rasterizeSvg(file: File): Promise<string> {
  const text = await file.text()
  const doc = sanitizeSvgDocument(text)
  const svg = doc.documentElement
  const vb = (svg.getAttribute('viewBox') || '').trim().split(/[\s,]+/).map(Number)
  const hasVb = vb.length === 4 && vb.every(Number.isFinite) && vb[2] > 0 && vb[3] > 0
  const rawW = svg.getAttribute('width') || ''
  const rawH = svg.getAttribute('height') || ''
  const wAttr = /%$/.test(rawW.trim()) ? 0 : parseFloat(rawW)
  const hAttr = /%$/.test(rawH.trim()) ? 0 : parseFloat(rawH)
  let w = wAttr > 0 ? wAttr : (hasVb ? vb[2] : 1024)
  let h = hAttr > 0 ? hAttr : (hasVb ? vb[3] : 1024)
  if (!(w > 0) || !(h > 0)) { w = hasVb ? vb[2] : 1024; h = hasVb ? vb[3] : 1024 }
  svg.setAttribute('width', String(w))
  svg.setAttribute('height', String(h))
  const xml = new XMLSerializer().serializeToString(svg)
  const url = URL.createObjectURL(new Blob([xml], { type: 'image/svg+xml;charset=utf-8' }))
  try {
    const img = await loadImage(url)
    let outW = Math.max(1, Math.round(w))
    let outH = Math.max(1, Math.round(h))
    if (Math.max(outW, outH) < MIN_SVG_EDGE) {
      const up = MIN_SVG_EDGE / Math.max(outW, outH)
      outW = Math.max(1, Math.round(outW * up))
      outH = Math.max(1, Math.round(outH * up))
    }
    return canvasPng(img, outW, outH)
  } finally {
    URL.revokeObjectURL(url)
  }
}

async function transcodeImage(file: File): Promise<string> {
  const url = URL.createObjectURL(file)
  try {
    const img = await loadImage(url)
    const w = img.naturalWidth || img.width
    const h = img.naturalHeight || img.height
    if (!w || !h) throw new Error('图片尺寸无效')
    return canvasPng(img, w, h)
  } finally {
    URL.revokeObjectURL(url)
  }
}

/** 读取聊天附件：常见位图保持原样，SVG 与浏览器可解码的其他图片先转为 PNG；文档在浏览器本地解析成文本。 */
export async function readAttachment(file: File): Promise<Attachment | null> {
  const name = file.name || 'file'
  const lower = name.toLowerCase()
  const mime = (file.type || '').toLowerCase()
  const isSvg = mime === 'image/svg+xml' || /\.svg$/i.test(lower)
  const imageExt = /\.(jpe?g|png|webp|gif)$/i.test(lower)
  if (isSvg || mime.startsWith('image/') || imageExt) {
    if (file.size > MAX_BYTES) throw new Error('图片不能超过 8MB')
    if (isSvg) {
      let dataUrl = ''
      try {
        dataUrl = await rasterizeSvg(file)
      } catch (e) {
        throw new Error(e instanceof Error && e.message.startsWith('SVG') ? e.message : 'SVG 渲染失败，请检查文件内容或另存为 PNG 后重试')
      }
      if (!dataUrl) throw new Error('SVG 渲染失败，请另存为 PNG 后重试')
      return { id: newId(), kind: 'image', name, dataUrl, size: file.size }
    }
    if (!mime || !RASTER_IMAGE_TYPES.includes(mime)) {
      let dataUrl = ''
      try {
        dataUrl = await transcodeImage(file)
      } catch {
        throw new Error('这种图片格式浏览器无法解码，请转为 JPG / PNG / WebP / GIF 或 SVG')
      }
      if (!dataUrl) throw new Error('这种图片格式浏览器无法解码，请转为 JPG / PNG / WebP / GIF 或 SVG')
      return { id: newId(), kind: 'image', name, dataUrl, size: file.size }
    }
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