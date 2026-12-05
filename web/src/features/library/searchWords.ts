import { ago } from './bannerWords'

/** "in 12 min", "in 4 h", "in 2 days", or "soon" when it is due. */
export function until(ms: number, now: number): string {
  const s = (ms - now) / 1000
  if (s < 90) return 'soon'
  if (s < 3600) return `in ${Math.round(s / 60)} min`
  if (s < 86_400) return `in ${Math.round(s / 3600)} h`
  const d = Math.round(s / 86_400)
  return `in ${d} day${d === 1 ? '' : 's'}`
}

/**
 * What a wanted title's searches look like (field-notes item 17):
 * "searched 2 h ago · next search in 4 h", "not searched yet · next search
 * soon", or "searched 3 days ago · scheduled search is off".
 */
export function searchDetail(last: number, next: number, now: number): string {
  const head = last ? `searched ${ago(last, now)}` : 'not searched yet'
  const tail = next ? `next search ${until(next, now)}` : 'scheduled search is off'
  return `${head} · ${tail}`
}
