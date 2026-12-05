import type { PageTab } from '@/components/v2'

/**
 * One address per title (v0.3.2, F25 decision 3): /title/film/812001, by
 * TMDB id, whether the library has it or not. Its tabs have their own
 * addresses: /title/film/812001/releases.
 */
export type TitleKind = 'film' | 'series'

/** The tabs. `overview` (a film) and `episodes` (a series) are the page itself. */
export type TitleTab = 'overview' | 'episodes' | 'cast' | 'releases' | 'subtitles' | 'history'

const tabsOf: Record<TitleKind, TitleTab[]> = {
  film: ['overview', 'releases', 'subtitles', 'history'],
  series: ['episodes', 'cast', 'releases', 'subtitles', 'history'],
}

/** The owner's tools: tabs only owners and admins get. */
const tools: TitleTab[] = ['releases', 'subtitles', 'history']

const labels: Record<TitleTab, string> = {
  overview: 'Overview',
  episodes: 'Episodes',
  cast: 'Cast and details',
  releases: 'Releases',
  subtitles: 'Subtitles',
  history: 'History',
}

/** The tab a title opens on. */
export function baseTab(kind: TitleKind): TitleTab {
  return kind === 'series' ? 'episodes' : 'overview'
}

/** A tab from an address, or the base tab when it names none this kind has. */
export function tabOf(kind: TitleKind, tab: string | undefined): TitleTab {
  return tab && (tabsOf[kind] as string[]).includes(tab) ? (tab as TitleTab) : baseTab(kind)
}

/**
 * The tabs a viewer gets. The owner's tools come after a hairline and only
 * for a title the library has; the household gets the reading tabs alone,
 * and no tab bar at all when there is only one (a film).
 */
export function tabsFor(kind: TitleKind, admin: boolean, inLibrary: boolean): PageTab<TitleTab>[] {
  const out: PageTab<TitleTab>[] = []
  let divided = false
  for (const t of tabsOf[kind]) {
    const tool = tools.includes(t)
    if (tool && (!admin || !inLibrary)) continue
    out.push({ value: t, label: labels[t], divide: tool && !divided })
    if (tool) divided = true
  }
  return out.length > 1 ? out : []
}

/** "/title/film/812001", "/title/film/812001/releases". */
export function titlePath(kind: string, tmdbId: number, tab?: TitleTab): string {
  const base = `/title/${kind}/${tmdbId}`
  return tab && tab !== 'overview' && tab !== 'episodes' ? `${base}/${tab}` : base
}

/** "/title/film/812001" (or the pre-v0.3.2 "/discover/title/film/812001") → { kind, tmdbId }. */
export function parseTitlePath(href: string): { kind: TitleKind; tmdbId: number } | null {
  const m = /^(?:\/discover)?\/title\/(film|series)\/(\d{1,9})(?:\/[a-z]+)?$/.exec(href)
  return m ? { kind: m[1] as TitleKind, tmdbId: Number(m[2]) } : null
}
