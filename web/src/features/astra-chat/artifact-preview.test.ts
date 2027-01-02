import { describe, expect, it } from 'vitest'

import { artifactCanvasKind, buildArtifactCanvasDoc } from './artifact-preview'

describe('artifact canvas preview', () => {
  it('only detects html and svg artifacts', () => {
    expect(artifactCanvasKind('report.html')).toBe('html')
    expect(artifactCanvasKind('demo.HTM')).toBe('html')
    expect(artifactCanvasKind('chart.svg')).toBe('svg')
    expect(artifactCanvasKind('notes.md')).toBeNull()
    expect(artifactCanvasKind('app.tsx')).toBeNull()
  })

  it('injects CSP and base styles into full html documents', () => {
    const source = '<!doctype html><html><head><title>Demo</title></head><body><h1>Hi</h1></body></html>'
    const doc = buildArtifactCanvasDoc('demo.html', source)
    expect(doc).toContain('Content-Security-Policy')
    expect(doc).toContain("script-src 'none'")
    expect(doc).toContain('<title>Demo</title>')
    expect(doc).toContain('<h1>Hi</h1>')
    expect(doc.indexOf('Content-Security-Policy')).toBeLessThan(doc.indexOf('<h1>Hi</h1>'))
  })

  it('wraps html fragments and centers svg documents', () => {
    const html = buildArtifactCanvasDoc('fragment.html', '<button>Click</button>')
    expect(html).toContain('<!doctype html><html><head>')
    expect(html).toContain('<body><button>Click</button></body>')

    const svg = buildArtifactCanvasDoc('chart.svg', '<svg viewBox="0 0 100 100"><circle cx="50" cy="50" r="40"/></svg>')
    expect(svg).toContain('class="astra-canvas-svg"')
    expect(svg).toContain('<circle cx="50" cy="50" r="40"/>')
    expect(svg).toContain("script-src 'none'")
  })
})
