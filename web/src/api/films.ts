import { keepPreviousData, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { stateOf } from './ownerAsked'

export type FilmRow = Schemas['FilmRow']
export type FilmState = Schemas['FilmState']
export type FilmDetail = Schemas['FilmDetail']
export type Decision = Schemas['Decision']
export type QueueItem = Schemas['QueueItem']
export type Profile = Schemas['Profile']
export type CustomFormat = Schemas['CustomFormat']
export type LookupResult = Schemas['LookupResult']

export const filmKeys = {
  all: ['films'] as const,
  page: (f: FilmFilter) => ['films', 'page', f] as const,
  detail: (id: number) => ['films', 'detail', id] as const,
  history: (id: number) => ['films', 'history', id] as const,
  releases: (id: number) => ['films', 'releases', id] as const,
  lookup: (term: string) => ['films', 'lookup', term] as const,
  search: (q: string) => ['search', q] as const,
  queue: ['queue'] as const,
  history_all: ['history'] as const,
  profiles: ['profiles'] as const,
  qualities: ['qualities'] as const,
  definitions: ['quality-definitions'] as const,
  formats: ['custom-formats'] as const,
  delays: ['delay-profiles'] as const,
  roots: ['root-folders'] as const,
  tags: ['tags'] as const,
  media: ['settings', 'media'] as const,
  tmdb: ['settings', 'tmdb'] as const,
  clients: ['clients'] as const,
  indexers: ['indexers'] as const,
  mappings: ['remote-path-mappings'] as const,
  blocklist: ['blocklist'] as const,
}

export interface FilmFilter {
  state?: FilmState
  sort: 'title' | 'added' | 'year' | 'rating' | 'size' | 'status' | 'quality' | 'profile'
  /** Sort direction; left out, each column starts in its own (item 19). */
  dir?: 'asc' | 'desc'
  search?: string
  profileId?: number
  qualityId?: number
  genre?: string
  /** misfit: only films whose file doesn't fit its profile (v0.4.5). */
  fit?: 'misfit'
}

export const PAGE = 120

export const filmQuery = (id: number) =>
  queryOptions({
    queryKey: filmKeys.detail(id),
    queryFn: () => unwrap(api.GET('/films/{id}', { params: { path: { id } } })),
  })

export const filmHistoryQuery = (id: number) =>
  queryOptions({
    queryKey: filmKeys.history(id),
    queryFn: () => unwrap(api.GET('/films/{id}/history', { params: { path: { id } } })),
  })

/** Manual search: runs only when asked (enabled by the caller). */
export const releasesQuery = (id: number, enabled: boolean) =>
  queryOptions({
    queryKey: filmKeys.releases(id),
    queryFn: () => unwrap(api.GET('/films/{id}/releases', { params: { path: { id } } })),
    enabled,
    staleTime: 10 * 60_000,
    gcTime: 30 * 60_000,
  })

export const commandSearchQuery = (q: string) =>
  queryOptions({
    queryKey: filmKeys.search(q),
    queryFn: ({ signal }) => unwrap(api.GET('/search', { params: { query: { q } }, signal })),
    enabled: q.trim().length >= 2,
    staleTime: 60_000,
    placeholderData: keepPreviousData,
  })

export const queueQuery = queryOptions({
  queryKey: filmKeys.queue,
  queryFn: () => unwrap(api.GET('/queue')),
  refetchInterval: 30_000,
})

export const historyQuery = (limit = 20) =>
  queryOptions({
    queryKey: [...filmKeys.history_all, limit],
    queryFn: () => unwrap(api.GET('/history', { params: { query: { limit } } })),
  })

export const profilesQuery = queryOptions({
  queryKey: filmKeys.profiles,
  queryFn: () => unwrap(api.GET('/profiles')),
})
export const genresQuery = queryOptions({
  queryKey: ['films', 'genres'] as const,
  queryFn: () => unwrap(api.GET('/films/genres')),
  staleTime: 60_000,
})

export const qualitiesQuery = queryOptions({
  queryKey: filmKeys.qualities,
  queryFn: () => unwrap(api.GET('/qualities')),
  staleTime: Infinity,
})
export const formatsQuery = queryOptions({
  queryKey: filmKeys.formats,
  queryFn: () => unwrap(api.GET('/custom-formats')),
})
export const delaysQuery = queryOptions({
  queryKey: filmKeys.delays,
  queryFn: () => unwrap(api.GET('/delay-profiles')),
})
export const definitionsQuery = queryOptions({
  queryKey: filmKeys.definitions,
  queryFn: () => unwrap(api.GET('/quality-definitions')),
})
export const rootFoldersQuery = queryOptions({
  queryKey: filmKeys.roots,
  queryFn: () => unwrap(api.GET('/root-folders')),
})
export const tagsQuery = queryOptions({
  queryKey: filmKeys.tags,
  queryFn: () => unwrap(api.GET('/tags')),
})
export const mediaQuery = queryOptions({
  queryKey: filmKeys.media,
  queryFn: () => unwrap(api.GET('/settings/media-management')),
})
export const tmdbKeyQuery = queryOptions({
  queryKey: filmKeys.tmdb,
  queryFn: () => unwrap(api.GET('/settings/tmdb')),
})
export const clientsQuery = queryOptions({
  queryKey: filmKeys.clients,
  queryFn: () => unwrap(api.GET('/clients')),
})
export const indexersQuery = queryOptions({
  queryKey: filmKeys.indexers,
  queryFn: () => unwrap(api.GET('/indexers')),
})
export const mappingsQuery = queryOptions({
  queryKey: filmKeys.mappings,
  queryFn: () => unwrap(api.GET('/remote-path-mappings')),
})

// ---- mutations ----

export function useAddFilm() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['AddFilmInput']) => unwrap(api.POST('/films', { body })),
    onSuccess: (f) => {
      qc.setQueryData(filmKeys.detail(f.id), f)
      void qc.invalidateQueries(stateOf(filmKeys.all))
      void qc.invalidateQueries({ queryKey: ['search'] })
      void qc.invalidateQueries({ queryKey: ['summary'] })
    },
  })
}

export function useUpdateFilm(id: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['UpdateFilmInput']) =>
      unwrap(api.PUT('/films/{id}', { params: { path: { id } }, body })),
    onSuccess: (f) => {
      qc.setQueryData(filmKeys.detail(id), f)
      void qc.invalidateQueries({ queryKey: ['films', 'page'] })
    },
  })
}

export function useDeleteFilm() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { id: number; deleteFiles: boolean }) =>
      unwrap(
        api.DELETE('/films/{id}', { params: { path: { id: v.id }, query: { deleteFiles: v.deleteFiles } } }),
      ),
    onSuccess: () => {
      void qc.invalidateQueries(stateOf(filmKeys.all))
      void qc.invalidateQueries({ queryKey: ['summary'] })
    },
  })
}

export function useFilmJob(kind: 'search' | 'refresh') {
  return useMutation({
    mutationFn: (id: number) =>
      kind === 'search'
        ? unwrap(api.POST('/films/{id}/search', { params: { path: { id } } }))
        : unwrap(api.POST('/films/{id}/refresh', { params: { path: { id } } })),
  })
}

export function useGrab(id: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['GrabInput']) =>
      unwrap(api.POST('/films/{id}/releases/grab', { params: { path: { id } }, body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: filmKeys.detail(id) })
      void qc.invalidateQueries({ queryKey: filmKeys.queue })
    },
  })
}

/** The ways out of a blocked import that the server runs. */
export type ResolveAction = 'blocklist_search' | 'import_anyway' | 'retry' | 'remove' | 'replace_delete'

export function useResolve() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { id: number; action: ResolveAction }) =>
      unwrap(api.POST('/queue/{id}/resolve', { params: { path: { id: v.id } }, body: { action: v.action } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: filmKeys.queue }),
  })
}

export function useRemoveQueueItem() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { id: number; blocklist?: boolean; search?: boolean }) =>
      unwrap(
        api.DELETE('/queue/{id}', {
          params: { path: { id: v.id }, query: { blocklist: v.blocklist, search: v.search } },
        }),
      ),
    onSuccess: () => void qc.invalidateQueries({ queryKey: filmKeys.queue }),
  })
}

export function useSaveProfile() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (p: Profile) =>
      p.id
        ? unwrap(api.PUT('/profiles/{id}', { params: { path: { id: p.id } }, body: p }))
        : unwrap(api.POST('/profiles', { body: p })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: filmKeys.profiles })
      void qc.invalidateQueries({ queryKey: ['profiles', 'music'] })
    },
  })
}

/** The profiles new films and series get when nothing names one (v0.2.1). */
export const profileDefaultsQuery = queryOptions({
  queryKey: [...filmKeys.profiles, 'defaults'] as const,
  queryFn: () => unwrap(api.GET('/profiles/defaults')),
})

export function useSaveProfileDefaults() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['ProfileDefaults']) => unwrap(api.PUT('/profiles/defaults', { body })),
    onSuccess: (d) => qc.setQueryData(profileDefaultsQuery.queryKey, d),
  })
}

export function useSaveFormat() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (f: CustomFormat) =>
      f.id
        ? unwrap(api.PUT('/custom-formats/{id}', { params: { path: { id: f.id } }, body: f }))
        : unwrap(api.POST('/custom-formats', { body: f })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: filmKeys.formats })
      void qc.invalidateQueries({ queryKey: filmKeys.profiles })
    },
  })
}

export function useDeleteFormat() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => unwrap(api.DELETE('/custom-formats/{id}', { params: { path: { id } } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: filmKeys.formats })
      void qc.invalidateQueries({ queryKey: filmKeys.profiles })
    },
  })
}

export function useImportFormats() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (json: unknown) => unwrap(api.POST('/custom-formats/import', { body: json as never })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: filmKeys.formats })
      void qc.invalidateQueries({ queryKey: filmKeys.profiles })
    },
  })
}

export function useSaveMedia() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['MediaManagementFull']) =>
      unwrap(api.PUT('/settings/media-management', { body })),
    onSuccess: (v) => qc.setQueryData(filmKeys.media, v),
  })
}

export function useSetTMDBKey() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (apiKey: string) => unwrap(api.PUT('/settings/tmdb', { body: { apiKey } })),
    onSuccess: (v) => qc.setQueryData(filmKeys.tmdb, v),
  })
}

/** Poster or backdrop through the local artwork cache. */
export function imageUrl(base: string, size: 'w185' | 'w342' | 'w500' | 'w780' | 'w1280', path?: string) {
  if (!path) return undefined
  return `${base}/api/v1/images/${size}${path}`
}

/** One page (of PAGE films) of the Films grid, fetched by index so the
 * virtualised grid can jump anywhere without loading the pages before. */
export const filmsPageQuery = (f: FilmFilter, page: number) =>
  queryOptions({
    queryKey: [...filmKeys.page(f), page],
    queryFn: () =>
      unwrap(
        api.GET('/films', {
          params: {
            query: {
              state: f.state,
              sort: f.sort,
              dir: f.dir,
              search: f.search || undefined,
              profileId: f.profileId,
              qualityId: f.qualityId,
              genre: f.genre,
              fit: f.fit,
              offset: page * PAGE,
              limit: PAGE,
            },
          },
        }),
      ),
    staleTime: 30_000,
  })

/** Activity's Pause all / Resume all (phase 9). */
export function usePauseAll() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (paused: boolean) => unwrap(api.POST('/queue/pause-all', { body: { paused } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: filmKeys.queue }),
  })
}

export function usePauseQueueItem() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { id: number; paused: boolean }) =>
      unwrap(api.POST('/queue/{id}/pause', { params: { path: { id: v.id } }, body: { paused: v.paused } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: filmKeys.queue }),
  })
}

/** One automatic search for exactly the wanted films, series or albums a
 * list shows, or one of them (field-notes items 17 and 18). */
export function useSearchWanted() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['WantedSearchInput']) => unwrap(api.POST('/search/wanted', { body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['system'] })
    },
  })
}
