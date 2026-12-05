/**
 * Client-side twin of internal/naming.Render, for live previews while
 * typing. The server renders the authoritative preview on save; the tests
 * below pin both to the same fixtures.
 */
export type NamingValues = Record<string, string | number>

export function renderPattern(pattern: string, values: NamingValues): string {
  const lower = new Map(Object.entries(values).map(([k, v]) => [k.toLowerCase(), v]))
  let out = ''
  let i = 0
  while (i < pattern.length) {
    const open = pattern.indexOf('{', i)
    if (open < 0) {
      out += pattern.slice(i)
      break
    }
    out += pattern.slice(i, open)
    const close = pattern.indexOf('}', open)
    if (close < 0) {
      out += pattern.slice(open)
      break
    }
    const tok = pattern.slice(open + 1, close)
    const [name = '', format] = tok.split(':', 2)
    const v = lower.get(name.trim().toLowerCase())
    if (v === undefined) out += `{${tok}}`
    else if (typeof v === 'number' && format && /^0+$/.test(format))
      out += String(v).padStart(format.length, '0')
    else out += String(v)
    i = close + 1
  }
  return out
}

export const sampleSeries: NamingValues = {
  'Series Title': 'Undertow',
  Year: 2025,
  season: 2,
  episode: 4,
  'Episode Title': 'Harbour Lights',
  'Quality Full': 'WEBDL-1080p',
  'Release Group': 'NTb',
}

export const sampleFilm: NamingValues = {
  'Movie Title': 'Glass Harbour',
  'Release Year': 2025,
  Year: 2025,
  'Quality Full': 'Bluray-1080p',
  'Edition Tags': '',
  'Release Group': 'FLUX',
}

/** Mirrors settings.PatternProblem (plain words, or '' when fine). */
export function patternProblem(p: string): string {
  if (!p.trim()) return 'The pattern can’t be empty.'
  let depth = 0
  for (const ch of p) {
    if (ch === '{') {
      depth++
      if (depth > 1) return 'A token starts inside another token. Close each { with } first.'
    } else if (ch === '}') {
      depth--
      if (depth < 0) return 'There is a } without a matching {.'
    }
  }
  return depth !== 0 ? 'A { is never closed with }.' : ''
}
