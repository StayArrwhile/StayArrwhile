import type { FilmFilter, FilmRow, FilmState } from '@/api/films'
import type { CardBadge } from '@/components/v2'
import { atSeaWord, outWord } from '@/features/library/badgeWords'
import { stateInfo } from './filmStatus'

import type { SortDir } from '@/components/primitives'

// Each sort with the direction it starts in. The Sort menu and the table's
// column headings set the same sort, kept in the address (field-notes item 19).
export const sorts: Array<{ value: FilmFilter['sort']; label: string; first: SortDir }> = [
  { value: 'added', label: 'Recently added', first: 'desc' },
  { value: 'title', label: 'Title', first: 'asc' },
  { value: 'year', label: 'Year', first: 'desc' },
  { value: 'rating', label: 'Rating', first: 'desc' },
  { value: 'size', label: 'Size on disk', first: 'desc' },
  { value: 'status', label: 'Status', first: 'asc' },
  { value: 'quality', label: 'Quality', first: 'desc' },
  { value: 'profile', label: 'Profile', first: 'asc' },
]
export const firstDir = (key: string): SortDir => sorts.find((s) => s.value === key)?.first ?? 'asc'
/** "title A–Z", "size on disk, largest first"… for the status line. */
export function sortWords(key: FilmFilter['sort'], dir: SortDir): string {
  const label = sorts.find((s) => s.value === key)?.label.toLowerCase() ?? key
  if (key === 'title' || key === 'profile') return `${label} ${dir === 'asc' ? 'A–Z' : 'Z–A'}`
  if (key === 'added') return dir === 'desc' ? 'recently added' : 'added, oldest first'
  if (key === 'status') return dir === 'asc' ? 'status' : 'status, reversed'
  return `${label}, ${dir === 'desc' ? 'highest first' : 'lowest first'}`
}

export const chips: Array<{ key: FilmState | undefined; label: string }> = [
  { key: undefined, label: 'All' },
  ...(['ondisk', 'downloading', 'wanted', 'upcoming', 'unmonitored'] as const).map((key) => ({
    key,
    label: stateInfo[key].label,
  })),
]

/**
 * A film's corner badge in the grid: its state as a symbol and a word, in
 * the poster badge vocabulary (item 107). The grid is the library's own, so
 * "● Here", the usual case, is quiet.
 */
export function filmBadge(f: FilmRow): CardBadge | undefined {
  const s = stateInfo[f.state]
  if (f.state === 'ondisk') return undefined
  if (f.state === 'downloading') return { tone: 'progress', text: atSeaWord(f.progress) }
  if (f.state === 'upcoming') return { tone: s.tone, text: outWord(f.availableAt), symbol: s.symbol }
  return { tone: s.tone, text: s.label, symbol: s.symbol }
}
