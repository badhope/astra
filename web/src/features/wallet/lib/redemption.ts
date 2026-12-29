// Astra customization: redemption-code helpers.
// Cards issued by the Astra store are `ASTRA` + 20/21/24/30 uppercase alphanumerics
// (25, 26, 29 or 35 chars). Customers often paste the whole card text, so we
// extract the key from a blob; we never re-extract on every keystroke.

const KEY_LENGTHS = [35, 29, 26, 25]

/**
 * Pull the first well-formed key out of a pasted blob. Lengths are tried
 * longest-first so a 32-char code never gets cut down to a 26-char prefix.
 * Returns the trimmed original when nothing matches (non-ASTRA codes pass through).
 */
export function extractRedemptionKey(raw: string): string {
  const compact = (raw ?? '').toUpperCase().replaceAll(/\s+/g, '')
  for (const len of KEY_LENGTHS) {
    let from = compact.indexOf('ASTRA')
    while (from !== -1) {
      const candidate = compact.slice(from, from + len)
      if (candidate.length === len && /^ASTRA[A-Z0-9]+$/.test(candidate)) {
        return candidate
      }
      from = compact.indexOf('ASTRA', from + 1)
    }
  }
  return (raw ?? '').trim()
}

export const REDEMPTION_KEY_LENGTHS = KEY_LENGTHS
