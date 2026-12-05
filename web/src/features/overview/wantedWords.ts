import type { Overview } from '@/api/series'

export type Pressure = Overview['pressure']

/** "113 missing (78 films · 35 episodes) · 4 below cutoff" (field notes item 5). */
export function wantedCount(p: Pressure): string {
  const parts = [
    [p.wantedFilms ?? 0, 'film', 'films'],
    [p.wantedEpisodes ?? 0, 'episode', 'episodes'],
    [p.wantedAlbums ?? 0, 'album', 'albums'],
  ] as const
  const kinds = parts.filter(([n]) => n > 0).map(([n, one, many]) => `${n} ${n === 1 ? one : many}`)
  const total = parts.reduce((t, [n]) => t + n, 0)
  return `${total} missing${kinds.length ? ` (${kinds.join(' · ')})` : ''} · ${p.cutoffUnmet} below cutoff`
}
