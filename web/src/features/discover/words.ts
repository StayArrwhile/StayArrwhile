import type { Tone } from '@/components/primitives'
import { badgeWord } from '@/features/library/badgeWords'

/** What a title is to the household (requests.Describe on the server). */
export type TitleState = 'available' | 'downloading' | 'requested' | 'coming' | 'missing'

interface Stateful {
  state: TitleState
  progress: number
  /** Release or first air date, YYYY-MM-DD ('' when unknown). */
  date?: string
  request?: { status: string } | null
}

const months = ['JAN', 'FEB', 'MAR', 'APR', 'MAY', 'JUN', 'JUL', 'AUG', 'SEP', 'OCT', 'NOV', 'DEC']

/** "12 DEC" for 2026-12-12; '' for anything else. */
export function shortDate(date: string | undefined): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(date ?? '')
  if (!m) return ''
  const month = months[Number(m[2]) - 1]
  return month ? `${Number(m[3])} ${month}` : ''
}

/** Today as YYYY-MM-DD (the server's clock, in UTC, like TMDB's dates). */
export function isoDay(ms: number): string {
  return new Date(ms).toISOString().slice(0, 10)
}

/** Out later than today: a film or series that hasn't been released yet. */
export function unreleased(date: string | undefined, today: string): boolean {
  return !!date && /^\d{4}-\d{2}-\d{2}/.test(date) && date.slice(0, 10) > today
}

/**
 * The poster's corner tag: a symbol and a short word (DESIGN-SYSTEM §1:
 * never colour alone). ● in the library, ◐ on its way or asked for,
 * ○ not here (with the release date when it isn't out yet).
 */
export function stateTag(it: Stateful, today: string): { text: string; tone: Tone } {
  switch (it.state) {
    case 'available':
      return { text: '● IN LIBRARY', tone: 'ok' }
    case 'downloading':
      return { text: `◐ ${Math.round((it.progress || 0) * 100)}%`, tone: 'progress' }
    case 'requested':
      return { text: '◐ ASKED', tone: 'progress' }
    case 'coming':
      return { text: '◐ ON ITS WAY', tone: 'progress' }
  }
  return unreleased(it.date, today)
    ? { text: `○ OUT ${shortDate(it.date)}`, tone: 'idle' }
    : { text: '○ NOT HERE', tone: 'idle' }
}

/** The state in a few words, for the detail panel. */
export function stateWords(it: Stateful, today: string): string {
  switch (it.state) {
    case 'available':
      return 'In the library, ready to watch'
    case 'downloading':
      return `At sea, ${Math.round((it.progress || 0) * 100)}% done`
    case 'requested':
      return it.request?.status === 'pending' ? 'Asked for · waiting for approval' : 'Asked for · approved'
    case 'coming':
      return 'In the library · being searched for'
  }
  return unreleased(it.date, today)
    ? `Not out yet · out ${shortDate(it.date).toLowerCase()}`
    : 'Not in the library'
}

/** "2026 · ★ 7.4" under the poster ('' parts left out). */
export function factsLine(year: number, rating: number): string {
  const parts: string[] = []
  if (year > 0) parts.push(String(year))
  if (rating > 0) parts.push(`★ ${rating.toFixed(1)}`)
  return parts.join(' · ')
}

/** "2 h 40 min", "52 min" ('' for 0). */
export function runtimeWords(min: number): string {
  if (!min || min <= 0) return ''
  const h = Math.floor(min / 60)
  const m = min % 60
  if (h === 0) return `${m} min`
  return m === 0 ? `${h} h` : `${h} h ${m} min`
}

/** The asking verb: "Add" for accounts whose requests are approved at once (owner's choice, F2). */
export function askVerb(autoApprove: boolean): 'Add' | 'Ask' {
  return autoApprove ? 'Add' : 'Ask'
}

/** "film-812010" ↔ { kind, tmdbId }: the detail panel's address. */
export function titleKey(kind: string, tmdbId: number): string {
  return `${kind}-${tmdbId}`
}

export function parseTitleKey(key: string | undefined): { kind: 'film' | 'series'; tmdbId: number } | null {
  const m = /^(film|series)-(\d{1,9})$/.exec(key ?? '')
  if (!m) return null
  return { kind: m[1] as 'film' | 'series', tmdbId: Number(m[2]) }
}

export interface Quota {
  kind: string
  limit: number
  used: number
  periodDays: number
  resetsAt: number
}

/** An allowance's period in words: "this week", "this month", "today". */
export function periodWords(days: number): string {
  if (days === 7) return 'this week'
  if (days === 1) return 'today'
  if (days === 30 || days === 31) return 'this month'
  return `in these ${days} days`
}

/** Asks left of a kind (-1: no limit). */
export function asksLeft(quotas: Quota[] | undefined, kind: string): number {
  const q = quotas?.find((x) => x.kind === kind)
  if (!q || q.limit < 0) return -1
  return Math.max(0, q.limit - q.used)
}

/**
 * The quota line at the top of Discover: "3 films and 2 series left to ask
 * for this week", or "no limit" (owners and admins are never limited).
 */
export function quotaLine(quotas: Quota[] | undefined, unlimited: boolean): string {
  if (unlimited || !quotas) return 'no limit'
  const parts: string[] = []
  let period = 0
  for (const [kind, one, many] of [
    ['film', 'film', 'films'],
    ['series', 'series', 'series'],
  ] as const) {
    const q = quotas.find((x) => x.kind === kind)
    if (!q || q.limit < 0) continue
    const left = Math.max(0, q.limit - q.used)
    parts.push(`${left} ${left === 1 ? one : many}`)
    period = period || q.periodDays
  }
  if (parts.length === 0) return 'no limit'
  return `${parts.join(' and ')} left to ask for ${periodWords(period)}`
}

const resetDay = new Intl.DateTimeFormat('en-GB', { weekday: 'short', day: 'numeric', month: 'short' })

/**
 * A member's film asks, at the end of their Requests page's sentence, in
 * their allowance's own period and reset (138 W2-6: it always said "this
 * week" and "back on Monday"): ", and 2 of 3 asks left this week." or
 * ", and no asks left this month: they come back on Tue 1 Dec."
 */
export function asksLine(q: Quota | undefined): string {
  if (!q || q.limit < 0) return '.'
  const left = Math.max(0, q.limit - q.used)
  const period = periodWords(q.periodDays)
  if (left > 0) return `, and ${left} of ${q.limit} asks left ${period}.`
  return `, and no asks left ${period}: they come back on ${resetDay.format(q.resetsAt)}.`
}

/** "None left until Mon 23 Nov" when a kind's quota is used up. */
export function noneLeftWords(
  quotas: Quota[] | undefined,
  kind: string,
  unlimited: boolean,
): string | undefined {
  if (unlimited) return undefined
  const q = quotas?.find((x) => x.kind === kind)
  if (!q || q.limit < 0 || q.used < q.limit) return undefined
  const day = new Intl.DateTimeFormat('en-GB', { weekday: 'short', day: 'numeric', month: 'short' }).format(
    q.resetsAt,
  )
  return `None left until ${day}`
}

/**
 * The page of a title the library has. Since v0.3.2 that is the title's
 * own page (/title/film/812001), the same one Details opens.
 */
export function libraryHref(it: { kind: string; itemId: number; tmdbId?: number }): string | undefined {
  if (!it.itemId) return undefined
  if (it.tmdbId) return `/title/${it.kind === 'series' ? 'series' : 'film'}/${it.tmdbId}`
  return `/${it.kind === 'series' ? 'series' : 'films'}/${it.itemId}`
}

const dayMonth = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', timeZone: 'UTC' })

function dateOf(date: string | undefined): number | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(date ?? '')
  return m ? Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])) : undefined
}

/**
 * A poster's corner badge in version 2 (v0.3.0): a tone and words in
 * sentence case, in the harbour's words; the card adds the symbol.
 * ● Here, ◐ At sea / Asked (approved), ▲ Wanted (followed, no file yet:
 * one word and one shape with Films, v0.3.3), ○ Asked (waiting for a yes) /
 * Not here or its date. The words are the poster badge vocabulary (item
 * 107, library/badgeWords.ts); Discover mixes in titles the library doesn't
 * have, so "● Here" is said here.
 */
export function stateBadge(it: Stateful, today: string): { tone: Tone; text: string; symbol?: string } {
  switch (it.state) {
    case 'available':
      return { tone: 'ok', text: badgeWord.here }
    case 'downloading':
      return { tone: 'progress', text: `At sea ${Math.round((it.progress || 0) * 100)}%` }
    case 'requested':
      // ○ while it waits for a yes, ◐ once it is approved and on its way.
      return { tone: it.request?.status === 'pending' ? 'idle' : 'progress', text: 'Asked' }
    case 'coming':
      return { tone: 'warn', text: 'Wanted' }
  }
  const at = unreleased(it.date, today) ? dateOf(it.date) : undefined
  return at !== undefined
    ? { tone: 'idle', text: `Out ${dayMonth.format(at)}` }
    : { tone: 'idle', text: 'Not here' }
}
