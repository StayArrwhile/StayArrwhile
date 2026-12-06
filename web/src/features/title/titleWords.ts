import type { FilmDetail } from '@/api/films'
import type { Episode, SeriesDetail } from '@/api/series'
import type { FileCopy, TitleDetail } from '@/api/titles'
import type { Tone } from '@/components/primitives'
import type { CopyChip, CopyFact, SeasonCard } from '@/components/v2'
import { runtimeWords, unreleased } from '@/features/discover/words'
import { formatBytes } from '@/lib/format'

/** A status: a tone (the symbol follows from it) and its words. */
export interface Standing {
  tone: Tone
  text: string
}

export interface Clock {
  now: number
  timeZone: string
  clock24: boolean
}

const fmt = (tz: string, o: Intl.DateTimeFormatOptions) =>
  new Intl.DateTimeFormat('en-GB', { ...o, timeZone: tz })

function utcDay(date: string | undefined): number | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(date ?? '')
  return m ? Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])) : undefined
}

/** "12 January 2024" for 2024-01-12; '' for anything else. */
export function longDate(date: string | undefined): string {
  const at = utcDay(date)
  return at === undefined ? '' : fmt('UTC', { day: 'numeric', month: 'long', year: 'numeric' }).format(at)
}

/** "26 Nov" for 2026-11-26. */
export function shortDay(date: string | undefined): string {
  const at = utcDay(date)
  return at === undefined ? '' : fmt('UTC', { day: 'numeric', month: 'short' }).format(at)
}

/**
 * "Fri 20 Nov, 10:58": a moment, in the server's time zone. In another
 * year than this one it says which: "Wed 1 Jan 2025, 20:00".
 */
export function stamp(ms: number, c: Clock): string {
  if (!ms) return ''
  const year = (at: number) => fmt(c.timeZone, { year: 'numeric' }).format(at)
  const d = fmt(c.timeZone, {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
    year: year(ms) === year(c.now) ? undefined : 'numeric',
  })
    .format(ms)
    // With a year, en-GB writes "Wed, 1 Jan 2025": one comma is enough.
    .replace(',', '')
  const t = fmt(c.timeZone, { hour: '2-digit', minute: '2-digit', hour12: !c.clock24 }).format(ms)
  return `${d}, ${t}`
}

const dayKey = (ms: number, tz: string) =>
  fmt(tz, { year: 'numeric', month: '2-digit', day: '2-digit' }).format(ms)

/** The facts under a hero's title, for chips. Empty ones are left out. */
export function metaFacts(t: TitleDetail): string[] {
  const series = t.kind === 'series'
  let years = t.year > 0 ? String(t.year) : ''
  if (series && years) {
    const last = Number((t.lastAired ?? '').slice(0, 4))
    const over = /ended|cancel/i.test(t.status)
    years = over ? (last > t.year ? `${t.year} to ${last}` : years) : `${t.year} to now`
  }
  return [
    years,
    t.certification,
    runtimeWords(t.runtime),
    t.genres.slice(0, 2).join(', '),
    t.rating > 0 ? `★ ${t.rating.toFixed(1)}` : '',
    series ? t.network : '',
  ].filter(Boolean)
}

/**
 * Where a title stands, for the pill in its hero, in the harbour's words.
 * The library's own detail (for those who may load it) says more than the
 * household's state does: wanted, not out yet, not followed.
 */
export function heroStanding(
  t: TitleDetail,
  today: string,
  lib?: { film?: FilmDetail; series?: SeriesDetail },
  /** Owners and admins also hear what is wanted, upgraded or at sea. */
  owner = true,
): Standing {
  if (!owner) {
    // Upgrades, cutoffs and what is wanted are the owner's business.
    if (lib?.film?.file) return { tone: 'ok', text: 'In your library' }
    if (lib?.series) {
      const s = lib.series
      const word = { continuing: 'Airing', ended: 'Ended', upcoming: 'Not out yet' }[s.status]
      return s.onDisk > 0 ? { tone: 'ok', text: `${word} · in your library` } : { tone: 'idle', text: word }
    }
  } else if (t.kind === 'series' && lib?.series) {
    const s = lib.series
    const word = { continuing: 'Airing', ended: 'Ended', upcoming: 'Not out yet' }[s.status]
    if (!s.monitored && s.onDisk === 0) return { tone: 'idle', text: `${word} · not followed` }
    if (s.queue.length > 0) return { tone: 'progress', text: `${word} · ${s.queue.length} at sea` }
    if (s.missing > 0) return { tone: 'warn', text: `${word} · ${s.missing} wanted` }
    if (s.status === 'continuing') return { tone: 'progress', text: word }
    return { tone: s.onDisk > 0 ? 'ok' : 'idle', text: s.onDisk > 0 ? `${word} · in your library` : word }
  }
  if (owner && t.kind === 'film' && lib?.film) {
    const f = lib.film
    switch (f.state) {
      case 'ondisk':
        return {
          tone: 'ok',
          text: f.cutoffMet ? 'In your library · cutoff met' : 'In your library · upgrade wanted',
        }
      case 'wanted':
        return { tone: 'warn', text: f.file ? 'In your library · upgrade wanted' : 'Wanted · not here yet' }
      case 'upcoming':
        return { tone: 'idle', text: 'Not out yet' }
      case 'unmonitored':
        return { tone: 'idle', text: f.file ? 'In your library · not followed' : 'Not followed' }
      case 'downloading':
        break
    }
  }
  switch (t.state) {
    case 'available':
      return { tone: 'ok', text: 'In your library' }
    case 'downloading':
      return { tone: 'progress', text: `At sea · ${Math.round((t.progress || 0) * 100)}%` }
    case 'requested':
      return t.request?.status === 'pending'
        ? { tone: 'idle', text: 'Asked · waiting for a yes' }
        : { tone: 'progress', text: 'Asked · approved' }
    case 'coming':
      return { tone: 'warn', text: 'Wanted · not here yet' }
  }
  return unreleased(t.date, today)
    ? { tone: 'idle', text: `Out ${shortDay(t.date)}` }
    : { tone: 'idle', text: 'Not here' }
}

// --- your copy ---

/** The household's copy has the watching facts only; the rest is left out by the server. */
export function isFullCopy(c: FileCopy): boolean {
  return c.fileName !== '' || c.folder !== ''
}

/** What the file is, as chips: resolution, source, codec, HDR, audio, languages, subtitles. */
export function copyChips(c: FileCopy, wanted: string[] = []): CopyChip[] {
  const out: CopyChip[] = []
  const add = (text: string, tone?: Tone) => {
    if (text && !out.some((x) => x.text === text)) out.push({ text, tone })
  }
  add(c.resolution)
  // v0.4.5: the release name says the picture isn't what its label says.
  if (c.upscaled) add('Upscaled from a lower resolution', 'warn')
  if (c.interpolated) add('Interpolated to a higher frame rate', 'warn')
  add(c.source)
  add(c.videoCodec)
  c.hdr.forEach((h) => add(h))
  add(c.audio)
  c.languages.forEach((l) => add(l))
  const subs = new Map<string, string>()
  for (const s of c.subtitles) {
    if (!s.language) continue
    // A forced-only track isn't "English subtitles".
    const full = !s.forced
    if (full || !subs.has(s.language)) subs.set(s.language, full ? '' : ' (forced only)')
  }
  for (const [lang, note] of subs) add(`${lang} subtitles${note}`, 'ok')
  for (const lang of wanted) {
    if (!subs.has(lang) || subs.get(lang) !== '') add(`${lang} subtitles wanted`, 'warn')
  }
  return out
}

/** The short list under the chips. The file's name and folder are in the code face. */
export function copyFacts(c: FileCopy, clock: Clock): CopyFact[] {
  const out: CopyFact[] = []
  if (c.size > 0) out.push({ label: 'Size', value: formatBytes(c.size) })
  if (c.runtimeS > 0) out.push({ label: 'Length', value: runtimeWords(Math.round(c.runtimeS / 60)) })
  if (!isFullCopy(c)) return out
  if (c.releaseGroup) out.push({ label: 'Release group', value: c.releaseGroup })
  const when = stamp(c.importedAt, clock)
  if (when) out.push({ label: 'Imported', value: c.importedFrom ? `${when} · from ${c.importedFrom}` : when })
  if (c.fileName) out.push({ label: 'File', value: c.fileName, mono: true, wide: true })
  if (c.folder) out.push({ label: 'Folder', value: c.folder, mono: true, wide: true, copy: true })
  return out
}

/** Where the facts came from, when not from the file itself. */
export function copySource(c: FileCopy): Standing | undefined {
  if (c.factsFrom === 'file') return undefined
  if (c.factsFrom === 'import') {
    // The household isn't told where a file came from (the server leaves it
    // out), and without the app's name the line says nothing.
    if (c.importedFrom !== 'Radarr' && c.importedFrom !== 'Sonarr') return undefined
    return {
      tone: 'idle',
      text: `As ${c.importedFrom} read it. StayArrwhile reads the file itself in the background.`,
    }
  }
  if (c.probeError) {
    return {
      tone: 'warn',
      text: `The file couldn't be read (${c.probeError}), so these are from the release name.`,
    }
  }
  return { tone: 'idle', text: "From the release name. The file itself hasn't been read yet." }
}

/** The verdict in words, with the sentence beside it. */
export function copyVerdict(c: FileCopy, cutoff: string | undefined): { verdict: Standing; note: string } {
  if (c.cutoffMet) {
    return {
      verdict: { tone: 'ok', text: 'Cutoff met' },
      note: 'The best this profile asks for. Nothing more to look for.',
    }
  }
  // The copy can have the cutoff's quality and still be below the cutoff:
  // then it is the score that falls short, and the sentence says so. It
  // never names the quality the copy already has as the thing looked for.
  const note = !cutoff
    ? 'Still looking for a better copy.'
    : cutoff === c.quality
      ? `Still looking for a better-scoring ${cutoff}.`
      : `Still looking for ${cutoff}.`
  return { verdict: { tone: 'warn', text: 'Below the cutoff' }, note }
}

// --- series ---

/** The seasons in the order they are shown: 1, 2, 3 … then Specials. */
export function seasonOrder<T extends { number: number }>(seasons: T[]): T[] {
  return [...seasons].sort((a, b) => (a.number === 0 ? 1 : b.number === 0 ? -1 : a.number - b.number))
}

export function seasonName(number: number): string {
  return number === 0 ? 'Specials' : `Season ${number}`
}

/**
 * The season a series opens on: the newest one that has an episode here or
 * aired, never Specials unless that is all there is.
 */
export function openingSeason(seasons: SeriesDetail['seasons']): number {
  const real = seasons.filter((s) => s.number > 0)
  const withSomething = [...real].reverse().find((s) => s.onDisk > 0 || s.episodes - s.unaired > 0)
  return withSomething?.number ?? real.at(-1)?.number ?? seasons[0]?.number ?? 1
}

/** A season as its card: a count in words, where it stands, and how much is here. */
export function seasonCard(s: SeriesDetail['seasons'][number], moving = 0): SeasonCard {
  const aired = s.episodes - s.unaired
  let state: Standing
  if (s.episodes > 0 && s.onDisk >= s.episodes) state = { tone: 'ok', text: 'complete' }
  else if (moving > 0) state = { tone: 'progress', text: `${moving} at sea` }
  else if (!s.monitored && s.onDisk === 0) state = { tone: 'idle', text: 'not followed' }
  else if (s.missing > 0) state = { tone: 'warn', text: `${s.missing} wanted` }
  else if (s.unaired > 0 && aired > 0) state = { tone: 'progress', text: 'airing' }
  else if (s.unaired > 0) state = { tone: 'idle', text: 'not out yet' }
  else state = { tone: s.onDisk > 0 ? 'ok' : 'idle', text: s.onDisk > 0 ? 'here' : 'none here' }
  return {
    number: s.number,
    name: seasonName(s.number),
    count: `${s.onDisk} of ${s.episodes}`,
    state: state.text,
    tone: state.tone,
    progress: s.episodes > 0 ? s.onDisk / s.episodes : 0,
  }
}

/** "3 here · 1 at sea · 4 to come" for a season's heading. */
export function seasonSummary(eps: Episode[]): string {
  const n = (state: Episode['state'][]) => eps.filter((e) => state.includes(e.state)).length
  const parts = [
    [n(['ondisk']), 'here'],
    [n(['downloading']), 'at sea'],
    [n(['wanted']), 'wanted'],
    [n(['unaired', 'armed']), 'to come'],
    [n(['unmonitored']), 'not followed'],
  ] as const
  return parts
    .filter(([count]) => count > 0)
    .map(([count, word]) => `${count} ${word}`)
    .join(' · ')
}

/** When an episode airs or aired: "23 October", "Tonight at 21:00", "Friday 27 November". */
export function episodeDay(e: Pick<Episode, 'airDateUtc'>, c: Clock, short = false): string {
  if (!e.airDateUtc) return 'No date yet'
  const at = e.airDateUtc
  const time = fmt(c.timeZone, { hour: '2-digit', minute: '2-digit', hour12: !c.clock24 }).format(at)
  if (dayKey(at, c.timeZone) === dayKey(c.now, c.timeZone)) {
    const hour = Number(fmt(c.timeZone, { hour: '2-digit', hour12: false }).format(at))
    return `${hour >= 18 ? 'Tonight' : 'Today'} at ${time}`
  }
  const sameYear =
    fmt(c.timeZone, { year: 'numeric' }).format(at) === fmt(c.timeZone, { year: 'numeric' }).format(c.now)
  const soon = at > c.now && at - c.now < 14 * 86_400_000
  return fmt(c.timeZone, {
    ...(soon ? { weekday: short ? ('short' as const) : ('long' as const) } : {}),
    day: 'numeric',
    month: short ? 'short' : 'long',
    ...(sameYear ? {} : { year: 'numeric' as const }),
  }).format(at)
}

/** "In 7 days", "Tomorrow", "Airs tonight" for an episode still to come. */
export function airsIn(at: number, c: Clock): string {
  if (!at) return 'No date yet'
  const days = Math.round(
    (Date.parse(dayKey(at, c.timeZone).split('/').reverse().join('-')) -
      Date.parse(dayKey(c.now, c.timeZone).split('/').reverse().join('-'))) /
      86_400_000,
  )
  if (days <= 0) {
    const hour = Number(fmt(c.timeZone, { hour: '2-digit', hour12: false }).format(at))
    return hour >= 18 ? 'Airs tonight' : 'Airs today'
  }
  if (days === 1) return 'Airs tomorrow'
  return `In ${days} days`
}

/** Where an episode stands: ● Here, ◐ At sea 62%, ◐ Unloading, ▲ Wanted, ○ In 7 days, ○ Not followed. */
export function episodeStanding(e: Episode, c: Clock): Standing {
  switch (e.state) {
    case 'ondisk':
      return { tone: 'ok', text: 'Here' }
    case 'downloading': {
      const d = e.download
      if (d?.status === 'importing' || d?.status === 'completed')
        return { tone: 'progress', text: 'Unloading' }
      if (d?.status === 'blocked') return { tone: 'warn', text: 'Needs you' }
      return { tone: 'progress', text: `At sea ${Math.round((d?.progress ?? 0) * 100)}%` }
    }
    case 'wanted':
      return { tone: 'warn', text: 'Wanted' }
    case 'unmonitored':
      return { tone: 'idle', text: 'Not followed' }
    case 'armed':
    case 'unaired':
      return { tone: 'idle', text: airsIn(e.airDateUtc, c) }
  }
}

/** "23 Oct · 52 min" under an episode's title (short months since item 103). */
export function episodeLine(e: Episode, c: Clock): string {
  return [episodeDay(e, c, true), e.runtime > 0 ? `${e.runtime} min` : ''].filter(Boolean).join(' · ')
}

/** "S2E5" from "S02E05". */
export function shortEpisode(label: string): string {
  const m = /^S(\d+)E(\d+)/i.exec(label)
  return m ? `S${Number(m[1])}E${Number(m[2])}` : label
}
