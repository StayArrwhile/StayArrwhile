import type { Episode, SeriesRow } from '@/api/series'
import type { Tone } from '@/components/primitives'

type RowState = SeriesRow['state']
type EpState = Episode['state']

/** Every series state with its symbol, word and tone (never colour alone). */
export const seriesState: Record<RowState, { label: string; tone: Tone; symbol: string }> = {
  ondisk: { label: 'Here', tone: 'ok', symbol: '●' },
  downloading: { label: 'At sea', tone: 'progress', symbol: '◐' },
  wanted: { label: 'Wanted', tone: 'warn', symbol: '▲' },
  upcoming: { label: 'Not out yet', tone: 'idle', symbol: '○' },
  unmonitored: { label: 'Not followed', tone: 'idle', symbol: '○' },
}

/** Episode states, as the episode table shows them. */
export const episodeState: Record<EpState, { label: string; tone: Tone; symbol: string }> = {
  ondisk: { label: 'Here', tone: 'ok', symbol: '●' },
  downloading: { label: 'At sea', tone: 'progress', symbol: '◐' },
  armed: { label: 'Auto-grab armed', tone: 'brass', symbol: '◷' },
  wanted: { label: 'Wanted', tone: 'warn', symbol: '▲' },
  unaired: { label: 'Unaired', tone: 'idle', symbol: '○' },
  unmonitored: { label: 'Not followed', tone: 'idle', symbol: '○' },
}

export const seriesTypeLabel: Record<SeriesRow['seriesType'], string> = {
  standard: 'Standard',
  daily: 'Daily (air-date numbering)',
  anime: 'Anime (absolute numbering)',
}

export const seasonPackLabel: Record<'auto' | 'prefer' | 'episodes', string> = {
  auto: 'Auto: a pack when at least half a season is missing',
  prefer: 'Prefer season packs (wait for them)',
  episodes: 'Episodes only, never packs',
}

export const monitorLabel: Record<string, string> = {
  all: 'All episodes',
  future: 'Future episodes',
  missing: 'Missing episodes',
  existing: 'Existing episodes',
  firstSeason: 'First season',
  latestSeason: 'Latest season',
  none: 'None',
}

/** "S02E05" → "S2E5", the short form the screens use. */
export const shortLabel = (label: string) => label.replace(/S0*(\d+)E0*(\d+)/, 'S$1E$2')
