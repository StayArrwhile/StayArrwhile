import type { FilmRow, FilmState } from '@/api/films'
import type { Tone } from '@/components/primitives'
import { formatBytes } from '@/lib/format'

/**
 * Every film state with its symbol, word and tone (never colour alone), in
 * the poster badge vocabulary (item 107, badgeWords.ts).
 */
export const stateInfo: Record<FilmState, { label: string; tone: Tone; symbol: string }> = {
  ondisk: { label: 'Here', tone: 'ok', symbol: '●' },
  downloading: { label: 'At sea', tone: 'progress', symbol: '◐' },
  wanted: { label: 'Wanted', tone: 'warn', symbol: '▲' },
  upcoming: { label: 'Not out yet', tone: 'idle', symbol: '○' },
  unmonitored: { label: 'Not followed', tone: 'idle', symbol: '○' },
}

export const qualityName = (id: number, qualities?: Array<{ id: number; name: string }>) =>
  qualities?.find((q) => q.id === id)?.name ?? ''

const dayFmt = new Intl.DateTimeFormat('en-GB', {
  weekday: 'short',
  day: 'numeric',
  month: 'short',
  timeZone: 'UTC',
})

/** The mono line under a poster. For a wanted film, search says when it
 * was searched (field-notes item 17: it used to say "searching" always). */
export function statusLine(f: FilmRow, quality: string, profile: string, search?: string): string {
  switch (f.state) {
    case 'ondisk':
      return `${quality || 'on disk'} · ${formatBytes(f.fileSize)}${f.misfit ? " · ▲ doesn't fit" : ''}`
    case 'downloading':
      return f.downloadStatus === 'blocked'
        ? 'import needs you'
        : f.downloadStatus === 'completed' || f.downloadStatus === 'importing'
          ? 'importing'
          : `downloading · ${profile}`
    case 'wanted':
      return search ?? (f.lastSearchAt ? `${profile} · wanted` : `${profile} · not searched yet`)
    case 'upcoming':
      return f.digitalRelease ? `digital ${dayFmt.format(new Date(f.digitalRelease))}` : 'not released yet'
    default:
      return 'not monitored'
  }
}

/**
 * The tone of a history event. A download the autopilot rescued (removed,
 * blocklisted and searched again, v0.4.0) is ▲, not ✕: nothing is wrong
 * that it didn't deal with. So is one refused at its real size (v0.4.5).
 */
export function historyTone(e: string, data?: Record<string, unknown>): Tone {
  if (e === 'failed' && (data?.rescue === true || data?.refused === 'size')) return 'warn'
  switch (e) {
    case 'imported':
    case 'upgraded':
    case 'subtitle':
      return 'ok'
    case 'grabbed':
      return 'progress'
    case 'failed':
      return 'error'
    case 'blocked':
    case 'deleted':
      return 'warn'
  }
  return 'idle'
}

/**
 * A history event in words (v0.3.3: one list for a title's History tab and
 * Activity's Lately). An import docks; a held-up import is "Held up", as on
 * the harbour board.
 */
export const eventWords: Record<string, string> = {
  grabbed: 'Grabbed',
  imported: 'Docked',
  upgraded: 'Upgraded',
  failed: 'Failed',
  deleted: 'Removed',
  renamed: 'Renamed',
  blocked: 'Held up',
  subtitle: 'Subtitle',
  ignored: 'Ignored',
  migrated: 'Brought over',
  changed: 'Changed',
}

/**
 * A history row in words. A release grabbed after an earlier download of it
 * was removed or failed is "Grabbed again" (v0.4.0, item 69); one the
 * autopilot removed because it stalled is "Rescued" (F8), and one it
 * removed because its profile refuses its real size is "Refused" (v0.4.5).
 */
export function eventWord(h: { event: string; data?: Record<string, unknown> }): string {
  if (h.event === 'grabbed' && h.data?.again === true) return 'Grabbed again'
  if (h.event === 'failed' && h.data?.rescue === true) return 'Rescued'
  if (h.event === 'failed' && h.data?.refused === 'size') return 'Refused'
  return eventWords[h.event] ?? h.event
}
