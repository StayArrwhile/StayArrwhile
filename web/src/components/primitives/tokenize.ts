/** Splits a pattern into literal text and {tokens} for display. */
export function tokenize(pattern: string): Array<{ token: boolean; text: string }> {
  const out: Array<{ token: boolean; text: string }> = []
  const re = /\{[^{}]*\}/g
  let last = 0
  for (const m of pattern.matchAll(re)) {
    if (m.index > last) out.push({ token: false, text: pattern.slice(last, m.index) })
    out.push({ token: true, text: m[0] })
    last = m.index + m[0].length
  }
  if (last < pattern.length) out.push({ token: false, text: pattern.slice(last) })
  return out
}
