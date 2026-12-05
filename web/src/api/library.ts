import { queryOptions } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type LibraryCard = Schemas['LibraryCard']
export type LibraryRow = Schemas['LibraryRow']
export type LibraryRows = Schemas['LibraryRows']
export type HomeView = Schemas['HomeView']
export type HomeHero = Schemas['HomeHero']
export type LibraryRowsKind = LibraryRows['kind']

export const libraryKeys = {
  rows: (kind: LibraryRowsKind) => ['library', 'rows', kind] as const,
  home: ['home'] as const,
}

/** A library page as rows (v0.3.0): one answer for the whole page, each row capped at 20. */
export const libraryRowsQuery = (kind: LibraryRowsKind) =>
  queryOptions({
    queryKey: libraryKeys.rows(kind),
    queryFn: () => unwrap(api.GET('/library/rows', { params: { query: { kind } } })),
    staleTime: 30_000,
    refetchInterval: 60_000,
  })

/** Home for the household (v0.3.0): the viewer's own, built on the server. */
export const homeQuery = queryOptions({
  queryKey: libraryKeys.home,
  queryFn: () => unwrap(api.GET('/home')),
  staleTime: 30_000,
  refetchInterval: 60_000,
})
