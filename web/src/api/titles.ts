import { queryOptions } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type TitleDetail = Schemas['TitleDetail']
export type TitlePerson = Schemas['TitlePerson']
export type TitleCollection = Schemas['TitleCollection']
export type FileCopy = Schemas['FileCopy']
export type PersonPage = Schemas['PersonPage']
export type PersonTitle = Schemas['PersonTitle']
export type CollectionPage = Schemas['CollectionPage']
export type AddOptions = Schemas['AddOptions']
export type AddChoice = Schemas['AddChoice']
export type TitleKind = 'film' | 'series'

// Under 'discover', so everything that refreshes Discover (a request made,
// approved or withdrawn; a live event) refreshes an open title too.
export const titleKeys = {
  all: ['discover', 'title-page'] as const,
  title: (kind: string, tmdbId: number) => ['discover', 'title-page', kind, tmdbId] as const,
  person: (id: number) => ['discover', 'person', id] as const,
  collection: (id: number) => ['discover', 'collection', id] as const,
  addOptions: (kind: string) => ['requests', 'add-options', kind] as const,
}

/** A title's page (v0.3.2): one answer, in the library or not. */
export const titleQuery = (kind: TitleKind, tmdbId: number) =>
  queryOptions({
    queryKey: titleKeys.title(kind, tmdbId),
    queryFn: () => unwrap(api.GET('/titles/{kind}/{tmdbId}', { params: { path: { kind, tmdbId } } })),
    staleTime: 60_000,
  })

export const personQuery = (id: number) =>
  queryOptions({
    queryKey: titleKeys.person(id),
    queryFn: () => unwrap(api.GET('/people/{id}', { params: { path: { id } } })),
    staleTime: 5 * 60_000,
  })

export const collectionQuery = (id: number) =>
  queryOptions({
    queryKey: titleKeys.collection(id),
    queryFn: () => unwrap(api.GET('/collections/{id}', { params: { path: { id } } })),
    staleTime: 5 * 60_000,
  })

/** What "Add with…" offers the signed-in account for a kind (item 56). */
export const addOptionsQuery = (kind: TitleKind) =>
  queryOptions({
    queryKey: titleKeys.addOptions(kind),
    queryFn: () => unwrap(api.GET('/requests/add-options', { params: { query: { kind } } })),
    staleTime: 30_000,
  })
