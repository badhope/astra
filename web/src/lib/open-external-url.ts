/**
 * Resolve a URL that is safe to navigate to from the app: only http(s) is
 * allowed, relative URLs resolve against the current origin, and anything
 * else (javascript:, data:, malformed input) returns null.
 */
export function resolveExternalHttpUrl(
  raw: string | null | undefined
): string | null {
  if (typeof raw !== 'string') return null
  const value = raw.trim()
  if (!value) return null
  try {
    const parsed = new URL(value, window.location.origin)
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
      return null
    }
    return parsed.toString()
  } catch {
    return null
  }
}

/**
 * Open a validated http(s) URL. External tabs always request
 * noopener,noreferrer so the opened page cannot reach back via window.opener.
 */
export function openExternalUrl(
  raw: string | null | undefined,
  options?: { target?: '_blank' | '_self' }
): boolean {
  const href = resolveExternalHttpUrl(raw)
  if (!href) return false
  if (options?.target === '_self') {
    window.location.assign(href)
    return true
  }
  // With noopener browsers return null even when the tab opened; the useful
  // signal here is whether the URL passed validation.
  window.open(href, '_blank', 'noopener,noreferrer')
  return true
}
