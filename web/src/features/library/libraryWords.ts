import type { LibraryCard, LibraryRowsKind } from '@/api/library'
import type { CardBadge } from '@/components/v2'
import type { Tone } from '@/components/primitives'
import { formatWhen } from '@/lib/format'
import { ago } from './bannerWords'

const n = (x: number) => x.toLocaleString('en-GB')

/** "a, b and c". */
function list(parts: string[]): string {
  if (parts.length <= 1) return parts.join('')
  return `${parts.slice(0, -1).join(', ')} and ${parts.at(-1)}`
}

/**
 * The sentence that opens a library page, in place of the stat tiles
 * (field notes 54): "416 films. 4 are wanted, 1 is at sea and 2 aren't out
 * yet." A sentence wraps on a phone without leaving a hole.
 */
export function librarySentence(kind: LibraryRowsKind, c: Record<string, number>): string {
  const total = c.total ?? 0
  const wanted = c.wanted ?? 0
  const atSea = c.atSea ?? 0
  const upcoming = c.upcoming ?? 0
  // An empty library has its own panel under this, with what to do first.
  const empty = 'Nothing here yet.'
  if (kind === 'film') {
    if (total === 0) return empty
    const head = `${n(total)} ${total === 1 ? 'film' : 'films'}.`
    const parts: string[] = []
    if (wanted > 0) parts.push(`${n(wanted)} ${wanted === 1 ? 'is' : 'are'} wanted`)
    if (atSea > 0) parts.push(`${n(atSea)} ${atSea === 1 ? 'is' : 'are'} at sea`)
    if (upcoming > 0) parts.push(`${n(upcoming)} ${upcoming === 1 ? "isn't" : "aren't"} out yet`)
    return parts.length ? `${head} ${list(parts)}.` : `${head} Nothing is wanted or at sea.`
  }
  if (kind === 'series') {
    if (total === 0) return empty
    const eps = c.episodes ?? 0
    const head = `${n(total)} series, ${n(eps)} ${eps === 1 ? 'episode' : 'episodes'}.`
    const parts: string[] = []
    if (wanted > 0) parts.push(`${n(wanted)} ${wanted === 1 ? 'has' : 'have'} episodes missing`)
    if (atSea > 0) parts.push(`${n(atSea)} ${atSea === 1 ? 'is' : 'are'} at sea`)
    if (upcoming > 0) parts.push(`${n(upcoming)} ${upcoming === 1 ? "hasn't" : "haven't"} started yet`)
    return parts.length ? `${head} ${list(parts)}.` : `${head} Nothing is missing or at sea.`
  }
  if (total === 0) return empty
  const albums = c.albums ?? 0
  const head = `${n(total)} ${total === 1 ? 'artist' : 'artists'}, ${n(albums)} ${albums === 1 ? 'album' : 'albums'}.`
  const parts: string[] = []
  if (wanted > 0) parts.push(`${n(wanted)} ${wanted === 1 ? 'album is' : 'albums are'} wanted`)
  if (atSea > 0) parts.push(`${n(atSea)} ${atSea === 1 ? 'is' : 'are'} at sea`)
  return parts.length ? `${head} ${list(parts)}.` : `${head} Nothing is wanted or at sea.`
}

const tones: Record<LibraryCard['tone'], Tone> = {
  ok: 'ok',
  progress: 'progress',
  warn: 'warn',
  idle: 'idle',
  error: 'error',
}

export interface Clock {
  now: number
  timeZone: string
  clock24: boolean
}

/** When an episode airs, for its badge: "Today 21:00", "Sat 20:00", "Thu 3 Dec 21:00". */
export function airsWord(at: number, clock: Clock): string {
  const when = formatWhen(at, clock.now, clock.timeZone, clock.clock24)
  return /^\d/.test(when) ? `Today ${when}` : when
}

/** A card's corner badge: the server's tone and words; the card adds the symbol. */
export function cardBadge(card: LibraryCard, clock: Clock): CardBadge | undefined {
  if (card.atWord === 'airs' && card.at > 0) return { tone: 'idle', text: airsWord(card.at, clock) }
  return card.badge ? { tone: tones[card.tone], text: card.badge } : undefined
}

/**
 * The line under a card's title: what happened to it and when ("Docked 2 h
 * ago", "Upgraded 13 h ago": an event, never the badge, item 107) or when
 * it was searched, then its facts ("1080p web").
 */
export function cardMeta(card: LibraryCard, clock: Clock): string {
  const parts: string[] = []
  if (card.atWord === 'docked' && card.at > 0) parts.push(`Docked ${ago(card.at, clock.now)}`)
  if (card.atWord === 'upgraded' && card.at > 0) parts.push(`Upgraded ${ago(card.at, clock.now)}`)
  if (card.atWord === 'searched') {
    parts.push(card.at > 0 ? `searched ${ago(card.at, clock.now)}` : 'not searched yet')
  }
  if (card.meta) parts.push(card.meta)
  return parts.join(' · ')
}

const kindWord: Record<LibraryCard['kind'], string> = {
  film: 'film',
  series: 'series',
  artist: 'artist',
  album: 'album',
  collection: 'collection',
}

/** What a screen reader hears after a card's own words: "2024 film". */
export function cardHint(card: LibraryCard): string {
  return card.year > 0 ? `${card.year} ${kindWord[card.kind]}` : kindWord[card.kind]
}
