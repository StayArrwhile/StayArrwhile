/** "just now", "12 min ago", "2 h ago", "3 days ago", or the date. */
export function ago(ms: number, now: number): string {
  if (!ms) return ''
  const s = Math.max(0, (now - ms) / 1000)
  if (s < 90) return 'just now'
  if (s < 3600) return `${Math.round(s / 60)} min ago`
  if (s < 86_400) return `${Math.round(s / 3600)} h ago`
  const d = Math.round(s / 86_400)
  if (d < 14) return `${d} day${d === 1 ? '' : 's'} ago`
  return new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', year: 'numeric' }).format(ms)
}

/** The slide's short line: "Added 2 h ago · WEBDL-1080p". */
export function slideLine(s: { addedAt: number; quality: string; reason: string }, now: number): string {
  const when = ago(s.addedAt, now)
  const head = s.reason === 'imported' ? `Added ${when}` : `In the library since ${when}`
  return s.quality ? `${head} · ${s.quality}` : head
}
