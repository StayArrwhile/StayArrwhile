import type { TitleDetail } from '@/api/titles'
import type { Tone } from '@/components/primitives'

/** A season in the dialog: its switch, what it says, and whether it is locked. */
export interface SeasonRow {
  number: number
  name: string
  /** "9 episodes · from 23 Oct 2026". */
  line: string
  /** Where it stands: "Here", "3 of 8 here", "Asked", "Followed", "Not here". */
  state: string
  tone: Tone
  /** It can't be asked for: the library has it, follows it, or someone asked. */
  locked: boolean
  /** A locked switch shows on when the season is here, followed or asked for. */
  lockedOn: boolean
  episodes: number
}

const dayMonthYear = new Intl.DateTimeFormat('en-GB', {
  day: 'numeric',
  month: 'short',
  year: 'numeric',
  timeZone: 'UTC',
})

function day(date: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(date)
  return m ? dayMonthYear.format(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]))) : ''
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

/**
 * A series' seasons for the dialog, in order. A season the library has
 * all of, follows, or that is part of an open request is locked.
 */
export function seasonRows(t: Pick<TitleDetail, 'seasons'>): SeasonRow[] {
  return t.seasons.map((s) => {
    const full = s.episodes > 0 && s.onDisk >= s.episodes
    const locked = full || s.followed || s.requested
    const state = full
      ? { state: 'Here', tone: 'ok' as Tone }
      : s.requested
        ? { state: 'Asked', tone: 'progress' as Tone }
        : s.onDisk > 0
          ? { state: `${s.onDisk} of ${s.episodes} here`, tone: 'progress' as Tone }
          : s.followed
            ? { state: 'Followed', tone: 'progress' as Tone }
            : { state: 'Not here', tone: 'idle' as Tone }
    const from = day(s.airDate)
    return {
      number: s.number,
      name: s.name || `Season ${s.number}`,
      line: [plural(s.episodes, 'episode', 'episodes'), from ? `from ${from}` : '']
        .filter(Boolean)
        .join(' · '),
      ...state,
      locked,
      lockedOn: locked,
      episodes: s.episodes,
    }
  })
}

/**
 * The button: "Add", "Ask", "Add season 2", "Ask for 3 seasons", "Add for
 * Mia"; "Follow", "Follow season 2" for a title the library already lists.
 */
export function addVerb(
  verb: 'Add' | 'Ask' | 'Follow',
  o: { series: boolean; rows: SeasonRow[]; picked: number[]; whole: boolean; who?: string },
): string {
  let what = ''
  if (o.series && !o.whole && o.picked.length > 0) {
    what =
      o.picked.length === 1
        ? (o.rows.find((r) => r.number === o.picked[0])?.name.toLowerCase() ?? `season ${o.picked[0]}`)
        : `${o.picked.length} seasons`
  }
  if (o.who) return `${verb}${what ? ` ${what}` : ''} for ${o.who}`
  if (!what) return verb
  return verb === 'Ask' ? `Ask for ${what}` : `${verb} ${what}`
}

/** The line beside the buttons: what will happen, in a sentence. */
export function addSummary(o: {
  series: boolean
  rows: SeasonRow[]
  picked: number[]
  future: boolean
  /** No season switched on, Future seasons on. */
  futureOnly?: boolean
  followed: boolean
  looking: boolean
  /** Asking, not adding: nothing happens until the owner or an admin says yes. */
  asking?: boolean
  /** The title is listed in the library already: this follows it. */
  follow?: boolean
}): string {
  const parts: string[] = []
  const n = o.series
    ? o.rows.filter((r) => o.picked.includes(r.number)).reduce((sum, r) => sum + r.episodes, 0)
    : 0
  if (o.asking) {
    const what = n > 0 ? `You’re asking for ${plural(n, 'episode', 'episodes')}. ` : ''
    return `${what}The owner or an admin says yes or no.`
  }
  if (o.futureOnly) return 'Only episodes that haven’t aired yet will be followed.'
  if (o.series) {
    if (n > 0) parts.push(`${plural(n, 'episode', 'episodes')} will be ${o.follow ? 'followed' : 'added'}`)
    if (o.future) parts.push(n > 0 ? 'and new seasons followed' : 'New seasons will be followed')
  }
  let s = parts.join(', ')
  if (s) s += '.'
  if (!o.followed) return `${s ? s + ' ' : ''}It will be listed but not looked for.`
  if (!o.looking) return `${s ? s + ' ' : ''}No search starts now.`
  return s
}
