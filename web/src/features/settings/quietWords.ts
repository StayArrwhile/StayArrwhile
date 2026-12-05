import type { NotifySettings } from '@/api/household'

// Quiet hours in minutes past midnight, and where they sit on the
// noon-to-noon strip (field notes item 101).

type Quiet = NotifySettings['quiet']

/** Minutes past midnight that quiet hours start and end. */
export const startOf = (q: Quiet) => q.start * 60 + (q.startMinute ?? 0)
export const endOf = (q: Quiet) => q.end * 60 + (q.endMinute ?? 0)

/** "23:00", "07:30" from minutes past midnight. */
export const hhmm = (m: number) =>
  `${String(Math.floor(m / 60) % 24).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`

/** How long quiet hours last, in minutes (0 when start and end are the same). */
export const quietLength = (from: number, to: number) => (to - from + 1440) % 1440

/** "8 hours", "8½ hours", "30 minutes". */
export function lengthWords(min: number): string {
  if (min < 60) return `${min} minutes`
  const h = Math.floor(min / 60)
  const half = min % 60 >= 30 ? '½' : ''
  return `${h}${half} ${h === 1 && !half ? 'hour' : 'hours'}`
}

/** Whether the minute `now` (past midnight) is inside quiet hours. */
export function inQuiet(from: number, to: number, now: number): boolean {
  if (from === to) return false
  return from < to ? now >= from && now < to : now >= from || now < to
}

/**
 * Where a time sits on the noon-to-noon strip, 0 (12:00) to 1 (the next
 * 12:00). The night is in the middle, so a band across midnight is one
 * unbroken piece.
 */
export const stripAt = (m: number) => (((m - 720 + 1440) % 1440) / 1440) * 100

/** The quiet band's pieces on the strip, as left and width in per cent. */
export function bandPieces(from: number, to: number): Array<{ left: number; width: number }> {
  if (from === to) return []
  const a = stripAt(from)
  const b = stripAt(to)
  if (b > a) return [{ left: a, width: b - a }]
  // A band across noon (09:00–14:00) runs off the right and on at the left.
  return [
    { left: a, width: 100 - a },
    { left: 0, width: b },
  ].filter((p) => p.width > 0)
}
