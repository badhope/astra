import { afterEach, describe, expect, it, vi } from 'vitest'

import { openExternalUrl, resolveExternalHttpUrl } from './open-external-url'

describe('resolveExternalHttpUrl', () => {
  it('keeps http and https URLs', () => {
    expect(resolveExternalHttpUrl('https://example.com/pay?x=1')).toBe(
      'https://example.com/pay?x=1'
    )
    expect(resolveExternalHttpUrl('http://example.com/')).toBe(
      'http://example.com/'
    )
  })

  it('resolves relative URLs against the current origin', () => {
    expect(resolveExternalHttpUrl('/wallet')).toBe(
      `${window.location.origin}/wallet`
    )
  })

  it('rejects unsafe or empty values', () => {
    expect(resolveExternalHttpUrl('javascript:alert(1)')).toBeNull()
    expect(resolveExternalHttpUrl('data:text/html,<script>alert(1)</script>')).toBeNull()
    expect(resolveExternalHttpUrl('   ')).toBeNull()
    expect(resolveExternalHttpUrl(null)).toBeNull()
  })
})

describe('openExternalUrl', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('opens validated URLs in a new tab without opener access', () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    expect(openExternalUrl('https://example.com/pay')).toBe(true)
    expect(open).toHaveBeenCalledWith(
      'https://example.com/pay',
      '_blank',
      'noopener,noreferrer'
    )
  })

  it('does not open unsafe URLs', () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    expect(openExternalUrl('javascript:alert(1)')).toBe(false)
    expect(open).not.toHaveBeenCalled()
  })
})