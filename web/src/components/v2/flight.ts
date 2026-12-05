import type { Schemas } from '@/api/client'
import type { Tone } from '@/components/primitives'
import { formatBytes, formatClock } from '@/lib/format'

/**
 * One title in flight (v0.3.3, F25 phase 3): the same shape wherever it
 * appears. The server decides the state (internal/downloads/harbour.go);
 * this module is the only place its words are made, and FlightCard the only
 * component that shows them, so a download reads the same on Home, the
 * status tray, Activity, Requests and its title's page.
 */
export type Flight = Schemas['Flight']
export type FlightState = Flight['state']
type QueueItem = Schemas['QueueItem']

/** The harbour's word for each state, with its symbol and tone. */
export const harbour: Record<FlightState, { word: string; symbol: string; tone: Tone }> = {
  waiting: { word: 'Waiting', symbol: '○', tone: 'idle' },
  inflight: { word: 'At sea', symbol: '◐', tone: 'progress' },
  taxiing: { word: 'Unloading', symbol: '◐', tone: 'progress' },
  delayed: { word: 'Delayed', symbol: '▲', tone: 'warn' },
  landed: { word: 'Docked', symbol: '●', tone: 'ok' },
  lost: { word: 'Lost', symbol: '✕', tone: 'error' },
}

/** "40 s", "12 min", "1 h 5 min", "about 2 days". */
export function leftWords(s: number): string {
  if (s < 60) return `${Math.max(1, Math.round(s))} s`
  const m = Math.round(s / 60)
  if (m < 60) return `${m} min`
  const h = Math.floor(m / 60)
  if (h < 48) return m % 60 ? `${h} h ${m % 60} min` : `${h} h`
  return `about ${Math.round(h / 24)} days`
}

export interface FlightWords {
  tone: Tone
  symbol: string
  /** The harbour word: Waiting, At sea, Unloading, Delayed, Docked, Lost. */
  word: string
  /** What the pill says: "At sea 62%", "Unloading 40%", "At sea · paused". */
  pill: string
  /** One line of what is happening: "4.1 of 6.6 GB · 12 min left", or the reason. */
  line: string
  /** 0–1 when there is a progress to draw. */
  progress?: number
  /**
   * The flight has docked: that is an event, so the card says it in its line
   * ("Docked today 09:05 · 2160p") and shows no pill (item 107, as posters).
   */
  event?: boolean
}

export interface WordsContext {
  timeZone: string
  clock24?: boolean
  /** Now (ms), for "today" and "yesterday" (the shell's clock; Date.now() when missing). */
  now?: number
}

const dayOf = (ms: number, tz: string) =>
  new Intl.DateTimeFormat('en-CA', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    timeZone: tz,
  }).format(ms)

/**
 * When it docked, with its day (item 92): "today 14:56", "yesterday 22:20",
 * "Wed 22:20". The board keeps a title for a day, so a card from before
 * midnight says so; the time alone read as today.
 */
export function dockedWhen(at: number, ctx: WordsContext): string {
  const now = ctx.now ?? Date.now()
  const time = formatClock(at, ctx.timeZone, ctx.clock24 ?? true)
  const day = dayOf(at, ctx.timeZone)
  if (day === dayOf(now, ctx.timeZone)) return `today ${time}`
  if (day === dayOf(now - 86_400_000, ctx.timeZone)) return `yesterday ${time}`
  const wd = new Intl.DateTimeFormat('en-GB', { weekday: 'short', timeZone: ctx.timeZone }).format(at)
  return `${wd} ${time}`
}

const pct = (p: number) => `${Math.round(Math.max(0, Math.min(1, p)) * 100)}%`

/** A flight in words. Every place that shows a flight uses this. */
export function flightWords(f: Flight, ctx: WordsContext): FlightWords {
  const h = harbour[f.state] ?? harbour.inflight
  const base = { tone: h.tone, symbol: h.symbol, word: h.word }
  const p = typeof f.progress === 'number' ? f.progress : undefined
  const reason = f.reason ?? ''
  switch (f.state) {
    case 'inflight': {
      if (f.paused) return { ...base, pill: 'At sea · paused', line: sizeLine(f, p) || 'Paused', progress: p }
      const parts = [sizeLine(f, p)]
      if (f.etaS && f.etaS > 0) parts.push(`${leftWords(f.etaS)} left`)
      return {
        ...base,
        pill: p !== undefined ? `At sea ${pct(p)}` : 'At sea',
        line: reason || parts.filter(Boolean).join(' · ') || 'On its way',
        progress: p,
      }
    }
    case 'taxiing': {
      const parts = ['Placing the files']
      if (p !== undefined && f.size) parts.push(`${formatBytes(f.size * p)} of ${formatBytes(f.size)}`)
      if (f.etaS && f.etaS > 0) parts.push(`${leftWords(f.etaS)} left`)
      return {
        ...base,
        pill: p !== undefined ? `Unloading ${pct(p)}` : 'Unloading',
        line: reason || parts.join(' · '),
        progress: p,
      }
    }
    case 'waiting': {
      const until = f.until ? `until ${formatClock(f.until, ctx.timeZone, ctx.clock24 ?? true)}` : ''
      return {
        ...base,
        pill: 'Waiting',
        line: [reason, until].filter(Boolean).join(' ') || 'Waiting for its turn',
      }
    }
    case 'delayed':
      return { ...base, pill: 'Delayed', line: reason || 'Held up', progress: p }
    case 'landed': {
      if (f.upgrade) {
        // Item 92: an upgrade isn't a new arrival, and says what it was.
        const at = f.at ? `Upgraded ${dockedWhen(f.at, ctx)}` : 'Upgraded'
        return {
          ...base,
          symbol: '◐',
          word: 'Upgraded',
          pill: `Upgraded · ${f.upgrade}`,
          line: `${at} · ${f.upgrade}`,
          event: true,
        }
      }
      // Docked is an event, said in the line, not a pill (item 107).
      const at = f.at ? `Docked ${dockedWhen(f.at, ctx)}` : 'Docked'
      return {
        ...base,
        pill: 'Docked',
        line: [at, f.quality].filter(Boolean).join(' · '),
        event: true,
      }
    }
    case 'lost':
      return { ...base, pill: 'Lost', line: reason || 'No longer on its way' }
  }
  return { ...base, pill: h.word, line: reason }
}

function sizeLine(f: Flight, p: number | undefined): string {
  if (!f.size) return ''
  const done = p !== undefined ? f.size * p : f.size - (f.sizeLeft ?? 0)
  return `${formatBytes(Math.max(0, done))} of ${formatBytes(f.size)}`
}

/**
 * A queue item as a Flight (Activity, the title page). The server sends
 * the same fields on the harbour board (internal/api/flight.go flightOf);
 * this copies them for the live queue, whose progress arrives over SSE.
 * testdata/flight/cases.json holds the cases both must agree on.
 */
export function flightOfQueue(q: QueueItem): Flight {
  const taxiing = q.state === 'taxiing'
  const imp = q.import
  const f: Flight = {
    state: q.state,
    kind:
      q.itemKind === 'series' || q.itemKind === 'episode'
        ? 'series'
        : q.itemKind === 'album'
          ? 'album'
          : 'film',
    id: q.itemId,
    title: q.itemTitle || q.title,
    href: q.href ?? '',
    size: q.size,
    sizeLeft: q.sizeLeft,
    queueId: q.id,
    score: q.score,
  }
  if (q.tmdbId) f.tmdbId = q.tmdbId
  if (q.posterPath) f.posterPath = q.posterPath
  if (q.label) f.label = q.label
  if (q.quality) f.quality = q.quality
  if (q.client) f.client = q.client
  if (q.indexer) f.indexer = q.indexer
  if (q.title) f.release = q.title
  if (q.reason) f.reason = q.reason
  if (q.status === 'paused') f.paused = true
  if (q.state === 'inflight' || q.state === 'delayed') {
    f.progress = q.progress
    f.etaS = q.etaS
    f.speedBps = q.speedBps
  } else if (taxiing && imp && imp.total > 0) {
    f.progress = imp.bytes / imp.total
    f.etaS = imp.etaS
    f.speedBps = imp.speedBps
  }
  return f
}

/** "Northlight", "Undertow · S02E04", "Glass Weather (album)": a flight's name for a screen reader. */
export function flightName(f: Flight): string {
  return f.label ? `${f.title} · ${f.label}` : f.title
}
