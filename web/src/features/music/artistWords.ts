import type { Schemas } from '@/api/client'
import type { AlbumCard, AlbumDetail, ArtistDetail, TrackRow } from '@/api/music'
import type { Tone } from '@/components/primitives'
import type { CardBadge, PageTab } from '@/components/v2'
import { flightOfQueue, flightWords, type WordsContext } from '@/components/v2/flight'
import { ago } from '@/features/library/bannerWords'
import { formatBytes } from '@/lib/format'

/**
 * The artist and album pages' words (v0.3.3, F25 phase 3): the title
 * pages' words for music. An album that is followed with no files is
 * "▲ Wanted", never "missing"; "followed", never "monitored"; every status
 * is a tone (its symbol) and words. The server's D2 tags ("▲ MISSING",
 * "○ NOT MONITORED") are not shown on these pages.
 */

type QueueItem = Schemas['QueueItem']
type RailCard = Schemas['RailCard']

/** A status: a tone (the symbol follows from it) and its words. */
export interface Standing {
  tone: Tone
  text: string
}

// --- tabs ---

/** The artist page's tabs. `albums` is the page itself. */
export type ArtistTab = 'albums' | 'releases' | 'history'

/** The household gets none: Releases and History are the owner's tools. */
export function artistTabs(admin: boolean): PageTab<ArtistTab>[] {
  if (!admin) return []
  return [
    { value: 'albums', label: 'Albums' },
    { value: 'releases', label: 'Releases', divide: true },
    { value: 'history', label: 'History' },
  ]
}

/** The tab an address names: `?manual=true` (an album's manual search) is Releases. */
export function artistTab(search: { tab?: string; manual?: boolean }, admin: boolean): ArtistTab {
  if (!admin) return 'albums'
  if (search.manual) return 'releases'
  return search.tab === 'releases' || search.tab === 'history' ? search.tab : 'albums'
}

// --- dates and kinds ---

/** "25 Nov" for 2026-11-25, with the year when it isn't this year's ("3 Feb 2027"). */
export function outDay(releaseDate: string, now: number): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(releaseDate)
  if (!m) return ''
  const at = Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]))
  const sameYear = Number(m[1]) === new Date(now).getUTCFullYear()
  return new Intl.DateTimeFormat('en-GB', {
    day: 'numeric',
    month: 'short',
    year: sameYear ? undefined : 'numeric',
    timeZone: 'UTC',
  }).format(at)
}

const kindWords: Record<string, string> = { album: 'album', ep: 'EP', single: 'single' }

/** "album", "EP", "single", else "release". */
export function kindWord(type: string): string {
  return kindWords[type] ?? 'release'
}

// --- the artist ---

const albums = (n: number) => `${n} ${n === 1 ? 'album' : 'albums'}`

/** Where the artist stands, for the pill in the hero. */
export function artistStanding(
  a: Pick<ArtistDetail, 'albumCount' | 'albumsOnDisk' | 'missingCount' | 'monitored' | 'refreshing'> & {
    albums: Array<Pick<AlbumCard, 'state'>>
  },
): Standing {
  const n = a.albumCount
  const here = a.albumsOnDisk
  if (n === 0) {
    return a.refreshing
      ? { tone: 'progress', text: 'Reading MusicBrainz' }
      : { tone: 'idle', text: 'No albums yet' }
  }
  const count = n > 1 && here >= n ? `All ${n} albums here` : `${here} of ${albums(n)} here`
  const atSea = a.albums.filter((x) => x.state === 'downloading').length
  if (!a.monitored) {
    return here > 0 ? { tone: 'ok', text: `${count} · not followed` } : { tone: 'idle', text: 'Not followed' }
  }
  if (atSea > 0) return { tone: 'progress', text: `${count} · ${atSea} at sea` }
  if (a.missingCount > 0) return { tone: 'warn', text: `${count} · ${a.missingCount} wanted` }
  return { tone: here > 0 ? 'ok' : 'idle', text: count }
}

/**
 * The facts under the artist's name, as a film's chips: the years, the
 * genres, what the library holds, and the next release. Three or four;
 * empty ones are left out.
 */
export function artistChips(
  a: Pick<ArtistDetail, 'genres'> & {
    albums: Array<
      Pick<AlbumCard, 'year' | 'state' | 'size' | 'trackFiles' | 'releaseAt' | 'releaseDate' | 'type'>
    >
  },
  now: number,
): string[] {
  const years = a.albums.filter((x) => x.year > 0 && x.state !== 'unreleased').map((x) => x.year)
  const first = Math.min(...years)
  const last = Math.max(...years)
  const span = years.length === 0 ? '' : first === last ? String(first) : `${first} to ${last}`
  const genres = a.genres.slice(0, 2).join(', ')
  const size = a.albums.reduce((s, x) => s + x.size, 0)
  const files = a.albums.reduce((s, x) => s + x.trackFiles, 0)
  const held = size > 0 ? `${formatBytes(size)} in ${files} ${files === 1 ? 'track' : 'tracks'}` : ''
  const next = a.albums
    .filter((x) => x.state === 'unreleased')
    .sort((x, y) => (x.releaseAt || Infinity) - (y.releaseAt || Infinity))[0]
  const day = next ? outDay(next.releaseDate, now) : ''
  return [
    span,
    genres ? genres.charAt(0).toUpperCase() + genres.slice(1) : '',
    held,
    next ? `New ${kindWord(next.type)} ${day || 'soon'}` : '',
  ].filter(Boolean)
}

/** Under the Albums heading: how many are followed, and what happens to new ones. */
export function followLine(
  a: Pick<ArtistDetail, 'monitored' | 'monitoredCount' | 'albumCount' | 'monitorNew'>,
): string {
  if (!a.monitored) return "The artist isn't followed, so nothing is looked for."
  const news =
    a.monitorNew === 'all' ? 'New releases are followed as they come.' : "New releases aren't followed."
  return `${a.monitoredCount} of ${a.albumCount} followed. ${news}`
}

// --- an album ---

/** "2022", "2016 · EP": the year and, when it isn't an album, the kind. */
export function albumYear(a: Pick<AlbumCard, 'year' | 'type'>): string {
  return [a.year > 0 ? String(a.year) : '', a.type !== 'album' ? kindWord(a.type) : '']
    .filter(Boolean)
    .join(' · ')
}

const pct = (p: number) => `${Math.round(Math.max(0, Math.min(1, p)) * 100)}%`

/**
 * An album's corner badge. A download in the live queue is the harbour's
 * flight ("At sea 62%", "Unloading", "Delayed"); without it, the album's
 * own progress.
 */
export function albumBadge(a: AlbumCard, now: number, q?: QueueItem, ctx?: WordsContext): CardBadge {
  switch (a.state) {
    case 'ondisk':
      return { tone: 'ok', text: 'Here' }
    case 'cutoff':
      return { tone: 'warn', text: 'Upgrade wanted' }
    case 'partial':
      return { tone: 'warn', text: 'Partly here' }
    case 'missing':
      return { tone: 'warn', text: 'Wanted' }
    case 'unreleased': {
      const day = outDay(a.releaseDate, now)
      return { tone: 'idle', text: day ? `Out ${day}` : 'Not out yet' }
    }
    case 'downloading': {
      if (q && ctx) {
        const w = flightWords(flightOfQueue(q), ctx)
        return { tone: w.tone, symbol: w.symbol, text: w.pill }
      }
      return { tone: 'progress', text: a.progress !== undefined ? `At sea ${pct(a.progress)}` : 'At sea' }
    }
    case 'blocked':
      return { tone: 'warn', text: 'Needs you' }
    case 'unmonitored':
      return { tone: 'idle', text: 'Not followed' }
  }
  return { tone: 'idle', text: 'Not here' }
}

/** The line under an album's cover: its year, then what it has or when it was looked for. */
export function albumMeta(a: AlbumCard, now: number): string {
  const tracks = a.tracks > 0 ? `${a.tracks} ${a.tracks === 1 ? 'track' : 'tracks'}` : ''
  let what = ''
  switch (a.state) {
    case 'ondisk':
    case 'cutoff':
      what = a.format
      break
    case 'partial':
      what = `${a.trackFiles} of ${tracks}`
      break
    case 'missing':
      what = a.lastSearchAt > 0 ? `searched ${ago(a.lastSearchAt, now)}` : 'not searched yet'
      break
    case 'unreleased':
    case 'unmonitored':
      what = tracks
      break
  }
  return [albumYear(a), what].filter(Boolean).join(' · ')
}

/**
 * Where the chosen album stands, for its pill. Cutoffs and upgrades are
 * the owner's business: the household hears "Here".
 */
export function albumStanding(a: AlbumCard, now: number, owner = true): Standing {
  switch (a.state) {
    case 'ondisk':
      return { tone: 'ok', text: owner ? 'Here · cutoff met' : 'Here' }
    case 'cutoff':
      return owner ? { tone: 'warn', text: 'Here · upgrade wanted' } : { tone: 'ok', text: 'Here' }
    case 'partial':
      return { tone: 'warn', text: `${a.trackFiles} of ${a.tracks} tracks here` }
    case 'missing':
      return { tone: 'warn', text: 'Wanted · not here yet' }
    case 'unreleased': {
      const day = outDay(a.releaseDate, now)
      return { tone: 'idle', text: day ? `Out ${day}` : 'Not out yet' }
    }
    case 'downloading':
      return { tone: 'progress', text: a.progress !== undefined ? `At sea ${pct(a.progress)}` : 'At sea' }
    case 'blocked':
      return owner ? { tone: 'warn', text: 'Needs you' } : { tone: 'warn', text: 'Delayed' }
    case 'unmonitored':
      return { tone: 'idle', text: 'Not followed' }
  }
  return { tone: 'idle', text: 'Not here' }
}

/** The format the album is looked for in ("FLAC 24bit"), when it has no file. */
export function wantedFormat(a: Pick<AlbumDetail, 'facts'>): string {
  const v = a.facts.find((f) => f.k === 'format')?.v ?? ''
  return v.startsWith('wants ') ? v.slice('wants '.length) : ''
}

/**
 * The sentence under the album's pill (owners and admins). The server's
 * sentence, except where it spoke of monitoring or of the album as
 * missing (a wanted album says what the film page says).
 */
export function albumSentence(a: AlbumDetail): string {
  switch (a.state) {
    case 'missing':
      return a.lastSearchAt > 0
        ? 'Nothing that fits has turned up yet. The search for wanted albums tries again on its schedule.'
        : 'Not looked for yet. The missing search looks for it on its schedule, or search now.'
    case 'unmonitored':
      return "It isn't followed, so StayArrwhile won't look for it. Follow it to start looking."
    case 'unreleased': {
      if (!a.monitored) return "It isn't followed, so nothing is looked for on release day."
      const want = wantedFormat(a)
      return `It is looked for on release day and grabbed as soon as ${want ? `a ${want}` : 'a good'} release appears.`
    }
    case 'partial': {
      const left = a.tracks - a.trackFiles
      return `${left} of ${a.tracks} tracks ${left === 1 ? "isn't" : "aren't"} here yet. A complete release is looked for on the schedule.`
    }
  }
  return a.body
}

/** What following the album means, under its switch. */
export function followNote(a: Pick<AlbumCard, 'monitored' | 'state'>, artistFollowed: boolean): string {
  if (!artistFollowed)
    return "The artist isn't followed, so nothing is looked for. Follow the artist in Edit."
  if (!a.monitored) return 'Nothing is looked for.'
  if (a.state === 'unreleased') return 'Looked for on release day.'
  if (a.state === 'ondisk' || a.state === 'cutoff') return 'Upgrades are looked for until the cutoff is met.'
  return 'Looked for until it is here.'
}

export interface AlbumFact {
  label: string
  value: string
  /** A string a machine wrote (a folder): the code face. */
  mono?: boolean
}

/**
 * The chosen album's details, as a list you can read (how many tracks are
 * here is over its track list). The folder is the owner's business; the
 * edition is left out when its select is shown.
 */
export function albumFacts(a: AlbumDetail, o: { owner: boolean; edition: boolean }): AlbumFact[] {
  const fact = (k: string) => {
    const v = a.facts.find((f) => f.k === k)?.v ?? ''
    return v === '—' || v === '0' ? '' : v
  }
  const format = fact('format')
  const want = wantedFormat(a)
  const out: Array<AlbumFact | false> = [
    { label: 'Released', value: fact('released') },
    want
      ? o.owner && a.monitored && { label: 'Looking for', value: want }
      : { label: 'Format', value: format },
    { label: 'Size', value: fact('size') },
    o.edition && { label: 'Edition', value: fact('edition') },
    o.owner && { label: 'Folder', value: fact('path'), mono: true },
  ]
  return out.filter((x): x is AlbumFact => !!x && x.value !== '')
}

/** A track's status, as on an episode's row: ● Here, ▲ Wanted, ◐ At sea, ○ Not out yet. */
export function trackStanding(t: Pick<TrackRow, 'state'>): Standing {
  switch (t.state) {
    case 'ondisk':
      return { tone: 'ok', text: 'Here' }
    case 'cutoff':
      return { tone: 'warn', text: 'Upgrade wanted' }
    case 'missing':
      return { tone: 'warn', text: 'Wanted' }
    case 'unreleased':
      return { tone: 'idle', text: 'Not out yet' }
    case 'downloading':
      return { tone: 'progress', text: 'At sea' }
    case 'unmonitored':
      return { tone: 'idle', text: 'Not followed' }
  }
  return { tone: 'idle', text: 'Not here' }
}

/** "11 of 11 tracks matched", from an album import's history. */
export function trackMatch(data: Record<string, unknown>): string {
  return typeof data.tracks === 'number' && typeof data.of === 'number'
    ? `${data.tracks} of ${data.of} tracks matched`
    : ''
}

// --- also in music ---

/** "/music/7?album=31" → { artistId: 7, albumId: 31 }. */
export function parseAlbumHref(href: string): { artistId: number; albumId: number } | null {
  const m = /^\/music\/(\d+)\?album=(\d+)$/.exec(href)
  return m ? { artistId: Number(m[1]), albumId: Number(m[2]) } : null
}

/**
 * Another album arriving or just in, in the harbour's words: its flight
 * from the live queue when there is one, else from the Overview's tag.
 */
export function alsoBadge(
  c: RailCard,
  recent: boolean,
  q: QueueItem | undefined,
  ctx: WordsContext,
): CardBadge {
  if (recent) return { tone: 'ok', text: 'Here' }
  if (q) {
    const w = flightWords(flightOfQueue(q), ctx)
    return { tone: w.tone, symbol: w.symbol, text: w.pill }
  }
  const tag = c.tag.toUpperCase()
  if (tag.includes('QUEUED')) return { tone: 'idle', text: 'Waiting' }
  if (tag.includes('NEEDS YOU')) return { tone: 'warn', text: 'Delayed' }
  if (tag.includes('PAUSED')) return { tone: 'progress', text: 'At sea · paused' }
  return { tone: 'progress', text: c.progress !== undefined ? `At sea ${pct(c.progress)}` : 'At sea' }
}
