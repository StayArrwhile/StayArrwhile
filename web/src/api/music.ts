import { queryOptions, useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { stateOf } from './ownerAsked'
import { filmKeys } from './films'

// Phase 8: artists, albums, MusicBrainz lookups and metadata profiles.

export type ArtistRow = Schemas['ArtistRow']
export type ArtistDetail = Schemas['ArtistDetail']
export type AlbumCard = Schemas['AlbumCard']
export type AlbumDetail = Schemas['AlbumDetail']
export type TrackRow = Schemas['TrackRow']
export type ArtistLookup = Schemas['ArtistLookup']
export type MetadataProfile = Schemas['MetadataProfile']
export type AlbumMatch = Schemas['AlbumMatch']

export const musicKeys = {
  all: ['music'] as const,
  list: ['music', 'list'] as const,
  artist: (id: number) => ['music', 'artist', id] as const,
  album: (id: number) => ['music', 'album', id] as const,
  history: (id: number) => ['music', 'history', id] as const,
  releases: (id: number) => ['music', 'releases', id] as const,
  lookup: (term: string) => ['music', 'lookup', term] as const,
  metadata: ['music', 'metadata-profiles'] as const,
  qualities: ['music', 'qualities'] as const,
  status: ['music', 'status'] as const,
}

/** The cover of an album, from the local cache. */
export function coverUrl(base: string, albumId: number, size: 250 | 500 = 250) {
  return `${base}/api/v1/music/albums/${albumId}/cover${size === 500 ? '?size=500' : ''}`
}

export const artistsQuery = queryOptions({
  queryKey: musicKeys.list,
  queryFn: () => unwrap(api.GET('/music/artists')),
  staleTime: 30_000,
})

export const artistQuery = (id: number) =>
  queryOptions({
    queryKey: musicKeys.artist(id),
    queryFn: () => unwrap(api.GET('/music/artists/{id}', { params: { path: { id } } })),
    // While track lists and covers arrive (one MusicBrainz request a second).
    refetchInterval: (q) => (q.state.data?.refreshing || q.state.data?.fetching ? 2000 : false),
  })

export const albumQuery = (id: number | null) =>
  queryOptions({
    queryKey: musicKeys.album(id ?? 0),
    queryFn: () => unwrap(api.GET('/music/albums/{id}', { params: { path: { id: id ?? 0 } } })),
    enabled: id !== null && id > 0,
  })

export const artistHistoryQuery = (id: number) =>
  queryOptions({
    queryKey: musicKeys.history(id),
    queryFn: () => unwrap(api.GET('/music/artists/{id}/history', { params: { path: { id } } })),
  })

/** Manual search for an album; runs only when asked. */
export const albumReleasesQuery = (id: number | null) =>
  queryOptions({
    queryKey: musicKeys.releases(id ?? 0),
    queryFn: () => unwrap(api.GET('/music/albums/{id}/releases', { params: { path: { id: id ?? 0 } } })),
    enabled: id !== null,
    staleTime: 10 * 60_000,
    gcTime: 30 * 60_000,
  })

/** MusicBrainz artist search; only when asked (one request a second). */
export const lookupArtistsQuery = (term: string) =>
  queryOptions({
    queryKey: musicKeys.lookup(term),
    queryFn: () => unwrap(api.GET('/music/lookup', { params: { query: { term } } })),
    enabled: term.trim().length > 0,
    staleTime: 10 * 60_000,
    retry: false,
  })

export const metadataProfilesQuery = queryOptions({
  queryKey: musicKeys.metadata,
  queryFn: () => unwrap(api.GET('/music/metadata-profiles')),
  staleTime: 60_000,
})

export const musicQualitiesQuery = queryOptions({
  queryKey: musicKeys.qualities,
  queryFn: () => unwrap(api.GET('/music/qualities')),
  staleTime: Infinity,
})

/** Music quality profiles (Lossless, …). */
export const musicProfilesQuery = queryOptions({
  queryKey: ['profiles', 'music'] as const,
  queryFn: () => unwrap(api.GET('/profiles', { params: { query: { kind: 'music' } } })),
  staleTime: 60_000,
})

export const musicStatusQuery = queryOptions({
  queryKey: musicKeys.status,
  queryFn: () => unwrap(api.GET('/music/status')),
  staleTime: 10_000,
})

function useInvalidateMusic() {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries(stateOf(musicKeys.all))
    void qc.invalidateQueries({ queryKey: ['forecast'] })
    void qc.invalidateQueries({ queryKey: ['overview'] })
    void qc.invalidateQueries({ queryKey: ['summary'] })
  }
}

/**
 * Marks an artist just added as in the library in the MusicBrainz lookups
 * already shown (Add artist, Found on disk's Match to…), without asking
 * MusicBrainz again: refreshes leave lookups alone (160 W-1).
 */
export function markArtistAdded(qc: QueryClient, mbid: string, artistId: number) {
  qc.setQueriesData<Schemas['ArtistLookup'][]>({ queryKey: ['music', 'lookup'] }, (old) =>
    old?.map((a) => (a.mbid === mbid ? { ...a, artistId } : a)),
  )
}

export function useAddArtist() {
  const done = useInvalidateMusic()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['AddArtistInput']) => unwrap(api.POST('/music/artists', { body })),
    onSuccess: (a, body) => {
      qc.setQueryData(musicKeys.artist(a.id), a)
      markArtistAdded(qc, body.mbid, a.id)
      void qc.invalidateQueries({ queryKey: ['search'] })
      done()
    },
  })
}

export function useUpdateArtist(id: number) {
  const done = useInvalidateMusic()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['UpdateArtistInput']) =>
      unwrap(api.PUT('/music/artists/{id}', { params: { path: { id } }, body })),
    onSuccess: (a) => {
      qc.setQueryData(musicKeys.artist(id), a)
      done()
    },
  })
}

export function useDeleteArtist() {
  const done = useInvalidateMusic()
  return useMutation({
    mutationFn: (id: number) => unwrap(api.DELETE('/music/artists/{id}', { params: { path: { id } } })),
    onSuccess: () => done(),
  })
}

export function useUpdateAlbum(artistId: number) {
  const qc = useQueryClient()
  const done = useInvalidateMusic()
  return useMutation({
    mutationFn: (v: { id: number; monitored?: boolean; releaseId?: number }) =>
      unwrap(
        api.PUT('/music/albums/{id}', {
          params: { path: { id: v.id } },
          body: { monitored: v.monitored, releaseId: v.releaseId },
        }),
      ),
    onSuccess: (al) => {
      qc.setQueryData(musicKeys.album(al.id), al)
      void qc.invalidateQueries({ queryKey: musicKeys.artist(artistId) })
      done()
    },
  })
}

export function useSearchAlbum() {
  return useMutation({
    mutationFn: (id: number) => unwrap(api.POST('/music/albums/{id}/search', { params: { path: { id } } })),
  })
}

export function useSearchArtist() {
  return useMutation({
    mutationFn: (id: number) => unwrap(api.POST('/music/artists/{id}/search', { params: { path: { id } } })),
  })
}

export function useRefreshArtist() {
  return useMutation({
    mutationFn: (id: number) => unwrap(api.POST('/music/artists/{id}/refresh', { params: { path: { id } } })),
  })
}

export function useGrabAlbum(id: number, artistId: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['GrabInput']) =>
      unwrap(api.POST('/music/albums/{id}/releases/grab', { params: { path: { id } }, body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: musicKeys.album(id) })
      void qc.invalidateQueries({ queryKey: musicKeys.artist(artistId) })
      void qc.invalidateQueries({ queryKey: filmKeys.queue })
    },
  })
}

export function useSaveMetadataProfile() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { id?: number; name: string; types: Schemas['MetadataProfileInput']['types'] }) =>
      v.id
        ? unwrap(
            api.PUT('/music/metadata-profiles/{id}', {
              params: { path: { id: v.id } },
              body: { name: v.name, types: v.types },
            }),
          )
        : unwrap(api.POST('/music/metadata-profiles', { body: { name: v.name, types: v.types } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: musicKeys.metadata }),
  })
}

export function useDeleteMetadataProfile() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: number) =>
      unwrap(api.DELETE('/music/metadata-profiles/{id}', { params: { path: { id } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: musicKeys.metadata }),
  })
}

/** "4:22" for a length in ms; "1:02:03" past an hour. */
export function trackLength(ms: number): string {
  const s = Math.round(ms / 1000)
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const sec = String(s % 60).padStart(2, '0')
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${sec}` : `${m}:${sec}`
}

export type WantedAlbum = Schemas['WantedAlbum']

/** Every monitored, released album not fully on disk (Music · Missing
 * albums; field-notes item 18). */
export const wantedAlbumsQuery = queryOptions({
  queryKey: ['music', 'wanted'] as const,
  queryFn: () => unwrap(api.GET('/music/albums/wanted')),
})
