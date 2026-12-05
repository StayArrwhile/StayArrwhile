import type { SubtitleTrack } from '@/api/subtitles'

/** Where the profile comes from, in words. */
export function profileWords(a: { source: string; profile?: { name: string } }): string {
  switch (a.source) {
    case 'item':
      return `${a.profile?.name} (this title)`
    case 'quality':
      return `${a.profile?.name} (from the quality profile)`
    case 'default':
      return `${a.profile?.name} (the default)`
  }
  return 'None wanted'
}

/** "en (+cy on S2E1) · synced"-style summary for the facts list. */
export function subtitleSummary(
  files: { tracks: SubtitleTrack[] }[] | undefined,
  profileName?: string,
): string {
  if (!files || files.length === 0) return profileName ? `${profileName} · no files yet` : 'none wanted'
  let have = 0
  let wanted = 0
  let failed = 0
  let noneNeeded = 0
  for (const f of files)
    for (const t of f.tracks) {
      if (!t.wanted) continue
      if (t.state === 'have') have++
      else if (t.state === 'failed') failed++
      else if (t.state === 'none_needed') noneNeeded++
      else wanted++
    }
  const parts = [profileName ?? 'none wanted', `● ${have} have`]
  if (noneNeeded) parts.push(`● ${noneNeeded} none needed`)
  if (wanted) parts.push(`○ ${wanted} wanted`)
  if (failed) parts.push(`▲ ${failed} failed`)
  return parts.join(' · ')
}

/** "−0.42 s", "+3 min 12 s" (as the server writes offsets). */
export function formatOffset(ms: number): string {
  const sign = ms < 0 ? '−' : '+'
  const a = Math.abs(ms)
  if (a >= 60_000) return `${sign}${Math.floor(a / 60_000)} min ${Math.floor((a % 60_000) / 1000)} s`
  return `${sign}${(a / 1000).toFixed(2)} s`
}

const providerNames: Record<string, string> = { opensubtitles: 'OpenSubtitles.com' }

/**
 * The second line of a history row. For a subtitle: "en · OpenSubtitles.com
 * · synced, offset −0.42 s" (D2Series' history); otherwise the quality.
 */
export function historyDetail(h: { event: string; quality: string; data: Record<string, unknown> }): string {
  if (h.event !== 'subtitle') return h.quality
  const d = h.data
  const lang = `${String(d.lang ?? '')}${d.forced ? ' forced' : ''}${d.hi ? ' HI' : ''}`
  const provider = providerNames[String(d.provider ?? '')] ?? String(d.provider ?? '')
  const sync =
    d.sync === 'synced'
      ? `synced, offset ${formatOffset(Number(d.offsetMs ?? 0))}`
      : d.sync === 'failed'
        ? 'kept unsynced'
        : 'not synced'
  return [lang, provider, `score ${String(d.score ?? 0)}`, sync, d.upgrade ? 'upgrade' : '']
    .filter(Boolean)
    .join(' · ')
}

/** "about 4 min", "under a minute", "about 1 h 20 min" (item 58's sync times). */
export function aboutTime(s: number): string {
  if (s < 60) return 'under a minute'
  const m = Math.round(s / 60)
  if (m < 60) return `about ${m} min`
  const h = Math.floor(m / 60)
  return `about ${h} h${m % 60 ? ` ${m % 60} min` : ''}`
}
