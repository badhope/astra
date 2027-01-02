export type ArtifactCanvasKind = 'html' | 'svg'

const PREVIEW_CSP = [
  "default-src 'none'",
  "img-src data: blob: https: http:",
  "media-src data: blob: https: http:",
  "style-src 'unsafe-inline'",
  "font-src data: https: http:",
  "script-src 'none'",
  "connect-src 'none'",
  "frame-src 'none'",
  "object-src 'none'",
  "base-uri 'none'",
  "form-action 'none'",
].join('; ')

const BASE_STYLE = `
  :root { color-scheme: light dark; }
  html, body { margin: 0; min-height: 100%; }
  body {
    min-height: 100vh;
    box-sizing: border-box;
    font-family: ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif;
    background: #ffffff;
    color: #111318;
  }
  @media (prefers-color-scheme: dark) {
    body { background: #141518; color: #f2f4f7; }
  }
  .astra-canvas-svg {
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
  }
  .astra-canvas-svg svg { max-width: 100%; height: auto; }
`

/** Detect files that benefit from a live visual canvas instead of only a code block. */
export function artifactCanvasKind(name: string): ArtifactCanvasKind | null {
  const lower = name.trim().toLowerCase()
  if (lower.endsWith('.html') || lower.endsWith('.htm')) return 'html'
  if (lower.endsWith('.svg')) return 'svg'
  return null
}

function injectIntoHead(html: string, tags: string): string {
  const head = /<head(?:\s[^>]*)?>/i.exec(html)
  if (head) {
    const index = head.index + head[0].length
    return `${html.slice(0, index)}${tags}${html.slice(index)}`
  }
  return `<head>${tags}</head>${html}`
}

/**
 * Build a self-contained document for a sandboxed iframe.
 *
 * The iframe itself is rendered with an empty sandbox attribute (no scripts, no
 * same-origin access). The CSP is defence in depth: it also blocks scripts,
 * network fetches, frames and form submissions inside the preview.
 */
export function buildArtifactCanvasDoc(name: string, text: string): string {
  const kind = artifactCanvasKind(name)
  const meta = `<meta http-equiv="Content-Security-Policy" content="${PREVIEW_CSP}"><meta name="viewport" content="width=device-width, initial-scale=1"><style>${BASE_STYLE}</style>`
  if (kind === 'svg') {
    const svg = text.trim()
    return `<!doctype html><html><head>${meta}</head><body><div class="astra-canvas-svg">${svg}</div></body></html>`
  }
  const source = text.trim()
  if (/<html[\s>]/i.test(source) || /<!doctype\s+html/i.test(source)) {
    return injectIntoHead(source, meta)
  }
  return `<!doctype html><html><head>${meta}</head><body>${source}</body></html>`
}
