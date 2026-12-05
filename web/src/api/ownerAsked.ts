import type { Query } from '@tanstack/react-query'

/**
 * The queries the owner asked for by hand: a title's interactive release
 * search (every indexer, each time it runs) and a TMDB or MusicBrainz
 * lookup. Live updates and other changes refresh a section's state, never
 * these: a grab or import used to re-run an open album's search on every
 * indexer (160 W-1). They're keyed ['<section>', 'releases' | 'lookup', …].
 */
export function notOwnerAsked(q: Query): boolean {
  const what = q.queryKey[1]
  return what !== 'releases' && what !== 'lookup'
}

/** Invalidation filters for a section's state, without its searches. */
export const stateOf = (prefix: readonly unknown[]) => ({ queryKey: prefix, predicate: notOwnerAsked })
