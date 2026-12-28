/** 从用户长期记忆中挑出与当前输入最相关的一组，控制注入预算，避免旧记忆挤占上下文。 */
export function selectRelevantMemories(memories: string[], query: string, maxChars = 2000): string[] {
  const items = memories
    .map((content) => content.trim())
    .filter(Boolean)
    .map((content, index) => ({ content, index, score: memoryScore(content, query) }))
    .sort((a, b) => b.score - a.score || b.index - a.index)
  const picked: string[] = []
  let total = 0
  for (const item of items) {
    const clipped = [...item.content].slice(0, 200).join('')
    const size = [...clipped].length
    if (picked.length > 0 && total + size > maxChars) continue
    picked.push(clipped)
    total += size
    if (total >= maxChars) break
  }
  return picked
}

function memoryTerms(text: string): string[] {
  const lower = text.toLowerCase()
  const terms = new Set<string>()
  for (const m of lower.matchAll(/[a-z0-9_]{2,}/g)) terms.add(m[0])
  const cjk = Array.from(lower.matchAll(/[\u3400-\u9fff]{2,}/g), (m) => m[0])
  for (const run of cjk) {
    const chars = [...run]
    for (let i = 0; i < chars.length - 1; i++) terms.add(chars[i] + chars[i + 1])
  }
  return [...terms]
}

function memoryScore(content: string, query: string): number {
  const q = query.trim().toLowerCase()
  if (!q) return 0
  const text = content.toLowerCase()
  let score = text.includes(q) ? 8 : 0
  for (const term of memoryTerms(q)) {
    if (text.includes(term)) score += Math.min(6, [...term].length)
  }
  return score
}
