import { describe, expect, it } from 'vitest'

import { sanitizeSvgDocument } from './attachments'

describe('sanitizeSvgDocument', () => {
  it('keeps safe svg shapes and strips active content and external references', () => {
    const doc = sanitizeSvgDocument(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10" onload="alert(1)">
      <script>alert(1)</script>
      <foreignObject><iframe src="https://evil.example/"></iframe></foreignObject>
      <rect width="10" height="10" style="fill:url(https://evil.example/bg.svg)" onclick="alert(2)" />
      <image id="local" href="data:image/png;base64,AAAA" width="1" height="1" />
      <image id="remote" href="https://evil.example/a.png" width="1" height="1" />
      <a id="js" href="javascript:alert(3)"><text>link</text></a>
      <use id="fragment" href="#local" />
      <use id="external-use" href="https://evil.example/sprite.svg#icon" />
      <style>@import url(https://evil.example/x.css); rect { fill: red; }</style>
    </svg>`)

    expect(doc.querySelector('parsererror')).toBeNull()
    expect(doc.querySelector('script, foreignObject, iframe')).toBeNull()
    expect(doc.documentElement.getAttribute('onload')).toBeNull()
    const rect = doc.querySelector('rect')
    expect(rect?.getAttribute('onclick')).toBeNull()
    expect(rect?.getAttribute('style') || '').not.toContain('https://')
    expect(doc.querySelector('#remote')?.getAttribute('href')).toBeNull()
    expect(doc.querySelector('#js')?.getAttribute('href')).toBeNull()
    expect(doc.querySelector('#local')?.getAttribute('href')).toBe('data:image/png;base64,AAAA')
    expect(doc.querySelector('#fragment')?.getAttribute('href')).toBe('#local')
    expect(doc.querySelector('#external-use')?.getAttribute('href')).toBeNull()
    expect(doc.querySelector('style')?.textContent || '').not.toContain('@import')
    expect(doc.querySelector('style')?.textContent || '').not.toContain('https://')
    expect(doc.documentElement.getAttribute('xmlns')).toBe('http://www.w3.org/2000/svg')
  })

  it('adds xmlns for hand-written svg and rejects malformed or non-svg input', () => {
    const doc = sanitizeSvgDocument('<svg viewBox="0 0 24 24"><path d="M0 0h24v24H0z" onclick="alert(1)"/></svg>')
    expect(doc.documentElement.getAttribute('xmlns')).toBe('http://www.w3.org/2000/svg')
    expect(doc.querySelector('path')?.getAttribute('onclick')).toBeNull()
    expect(() => sanitizeSvgDocument('<svg><rect></svg>')).toThrow('SVG 解析失败')
    expect(() => sanitizeSvgDocument('<div>not svg</div>')).toThrow('SVG 解析失败')
  })
})
