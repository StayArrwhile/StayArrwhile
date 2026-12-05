import type { Tone } from '@/components/primitives'
import type { FoundItem, FoundList } from '@/api/found'
import { qualityWords } from '@/lib/qualityWords'

/**
 * How sure the suggested match is, as a symbol and a word (item 97). An
 * artist folder has no suggestion: Add takes the artist MusicBrainz has by
 * the folder's name (item 105).
 */
export function matchTone(
  it: Pick<FoundItem, 'matchTmdbId' | 'confidence'> & Partial<Pick<FoundItem, 'kind'>>,
): { tone: Tone; words: string } {
  if (it.kind === 'music') return { tone: 'idle', words: 'Matched by name when added' }
  if (!it.matchTmdbId) return { tone: 'idle', words: 'No match yet' }
  if (it.confidence >= 90) return { tone: 'ok', words: 'Sure match' }
  if (it.confidence >= 50) return { tone: 'warn', words: 'Likely match' }
  return { tone: 'idle', words: 'Unsure match' }
}

/** The page's opening sentence. */
export function foundLede(list: Pick<FoundList, 'mode' | 'newCount'>): string {
  if (list.mode === 'off') return 'Looking for them is off. Turn it on under Files and naming.'
  if (list.newCount === 0) return 'Nothing new: everything in your root folders is in the library.'
  const n = list.newCount
  return `${n === 1 ? '1 title is' : `${n} titles are`} in your root folders but not in the library.`
}

/** What the folder or file holds, the quality in plain words: "4K web · 14.6 GB · loose in the root folder". */
export function foundFacts(
  it: Pick<FoundItem, 'quality' | 'size' | 'files' | 'loose' | 'kind'>,
  bytes: (n: number) => string,
): string {
  const parts: string[] = []
  if (it.quality && it.quality !== 'Unknown') parts.push(qualityWords(it.quality))
  parts.push(bytes(it.size))
  if (it.loose) parts.push('loose in the root folder')
  else if (it.files > 1) parts.push(`${it.files} ${it.kind === 'music' ? 'tracks' : 'files'}`)
  return parts.join(' · ')
}

/** Which albums an added artist follows (item 105), the default first. */
export const foundMonitorChoices: Array<{ value: 'existing' | 'all' | 'none'; label: string }> = [
  { value: 'existing', label: 'The albums on disk' },
  { value: 'all', label: 'Every album' },
  { value: 'none', label: 'None for now' },
]

/** A MusicBrainz artist in Match to…: "Group · GB · since 1998 · the Bristol band". */
export function artistFacts(a: {
  type: string
  country: string
  begin: string
  disambiguation: string
}): string {
  const parts: string[] = []
  if (a.type) parts.push(a.type)
  if (a.country) parts.push(a.country)
  if (a.begin) parts.push(`since ${a.begin.slice(0, 4)}`)
  if (a.disambiguation) parts.push(a.disambiguation)
  return parts.join(' · ')
}

/** "Northlight (2024)". */
export function matchName(it: Pick<FoundItem, 'matchTitle' | 'matchYear'>): string {
  return it.matchYear ? `${it.matchTitle} (${it.matchYear})` : it.matchTitle
}
