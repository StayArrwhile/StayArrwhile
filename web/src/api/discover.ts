import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type DiscoverIndex = Schemas['DiscoverIndex']
export type DiscoverRow = Schemas['DiscoverRow']
export type DiscoverRowPage = Schemas['DiscoverRowPage']
export type DiscoverItem = Schemas['DiscoverItem']
export type DiscoverGenre = Schemas['DiscoverGenre']
export type DiscoverStudio = Schemas['DiscoverStudio']
export type DiscoverKind = 'all' | 'film' | 'series'

export const discoverKeys = {
  all: ['discover'] as const,
  index: (kind: DiscoverKind) => ['discover', 'index', kind] as const,
  row: (id: string) => ['discover', 'row', id] as const,
  title: (kind: string, tmdbId: number) => ['discover', 'title', kind, tmdbId] as const,
}

/** Discover's rows for a tab (F2). TMDB lists are cached on the server too. */
export const discoverIndexQuery = (kind: DiscoverKind) =>
  queryOptions({
    queryKey: discoverKeys.index(kind),
    queryFn: () => unwrap(api.GET('/discover', { params: { query: { kind } } })),
    staleTime: 5 * 60_000,
  })

/** One row, page by page (nextPage 0 is the end). */
export const discoverRowQuery = (id: string) =>
  infiniteQueryOptions({
    queryKey: discoverKeys.row(id),
    queryFn: ({ pageParam }) =>
      unwrap(api.GET('/discover/rows/{row}', { params: { path: { row: id }, query: { page: pageParam } } })),
    initialPageParam: 1,
    getNextPageParam: (last: DiscoverRowPage) => (last.nextPage > 0 ? last.nextPage : undefined),
    staleTime: 5 * 60_000,
  })
