import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type SubtitleTrack = Schemas['SubtitleTrack']
export type SubtitleFileState = Schemas['SubtitleFileState']
export type ItemSubtitles = Schemas['ItemSubtitles']
export type SubtitleProfile = Schemas['SubtitleProfile']
export type SubtitleProfileInput = Schemas['SubtitleProfileInput']
export type SubtitleProfiles = Schemas['SubtitleProfiles']
export type SubtitleProvider = Schemas['SubtitleProvider']
export type SubtitleSettings = Schemas['SubtitleSettings']
export type SubtitleCandidate = Schemas['SubtitleCandidate']
export type SubtitleProblem = Schemas['SubtitleProblem']
export type SubtitleActivity = Schemas['SubtitleActivity']

export const subKeys = {
  all: ['subtitles'] as const,
  item: (kind: 'film' | 'series', id: number) => ['subtitles', 'item', kind, id] as const,
  profiles: ['subtitles', 'profiles'] as const,
  providers: ['subtitles', 'providers'] as const,
  settings: ['subtitles', 'settings'] as const,
  activity: ['subtitles', 'activity'] as const,
  candidates: (mediaFileId: number, lang: string) => ['subtitles', 'candidates', mediaFileId, lang] as const,
}

export const itemSubtitlesQuery = (kind: 'film' | 'series', id: number, enabled = true) =>
  queryOptions({
    queryKey: subKeys.item(kind, id),
    queryFn: () => unwrap(api.GET('/subtitles/items/{kind}/{id}', { params: { path: { kind, id } } })),
    enabled,
  })

export const subtitleProfilesQuery = queryOptions({
  queryKey: subKeys.profiles,
  queryFn: () => unwrap(api.GET('/subtitles/profiles')),
})

export const subtitleProvidersQuery = queryOptions({
  queryKey: subKeys.providers,
  queryFn: () => unwrap(api.GET('/subtitles/providers')),
})

export const subtitleSettingsQuery = queryOptions({
  queryKey: subKeys.settings,
  queryFn: () => unwrap(api.GET('/subtitles/settings')),
})

export const subtitleActivityQuery = queryOptions({
  queryKey: subKeys.activity,
  queryFn: () => unwrap(api.GET('/subtitles/activity')),
  refetchInterval: 15_000,
})

export const candidatesQuery = (mediaFileId: number, lang: string, enabled: boolean) =>
  queryOptions({
    queryKey: subKeys.candidates(mediaFileId, lang),
    queryFn: () => unwrap(api.GET('/subtitles/candidates', { params: { query: { mediaFileId, lang } } })),
    enabled,
    staleTime: 60_000,
  })

function useInvalidate() {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: subKeys.all })
    void qc.invalidateQueries({ queryKey: ['system', 'health'] })
  }
}

export function useSearchSubtitles() {
  const done = useInvalidate()
  return useMutation({
    mutationFn: (v: { kind: 'film' | 'series'; id: number }) =>
      unwrap(api.POST('/subtitles/items/{kind}/{id}/search', { params: { path: v } })),
    onSuccess: done,
  })
}

export function useDownloadSubtitle() {
  const done = useInvalidate()
  return useMutation({
    mutationFn: (v: { mediaFileId: number; candidate: SubtitleCandidate }) =>
      unwrap(api.POST('/subtitles/download', { body: v })),
    onSuccess: done,
  })
}

export function useResolveSubtitle() {
  const done = useInvalidate()
  return useMutation({
    mutationFn: (v: { id: number; action: 'retry_sync' | 'keep' | 'replace' }) =>
      unwrap(
        api.POST('/subtitles/files/{id}/resolve', {
          params: { path: { id: v.id } },
          body: { action: v.action },
        }),
      ),
    onSuccess: done,
  })
}

export function useAssignSubtitles() {
  const done = useInvalidate()
  return useMutation({
    mutationFn: (v: {
      targetKind: 'quality_profile' | 'film' | 'series'
      targetId: number
      mode: 'inherit' | 'none' | 'profile'
      profileId?: number
    }) => unwrap(api.PUT('/subtitles/assignments', { body: v })),
    onSuccess: done,
  })
}

export function useSaveSubtitleProfile() {
  const done = useInvalidate()
  return useMutation({
    mutationFn: (v: { id?: number; body: SubtitleProfileInput }) =>
      v.id
        ? unwrap(api.PUT('/subtitles/profiles/{id}', { params: { path: { id: v.id } }, body: v.body }))
        : unwrap(api.POST('/subtitles/profiles', { body: v.body })),
    onSuccess: done,
  })
}

export function useDeleteSubtitleProfile() {
  const done = useInvalidate()
  return useMutation({
    mutationFn: (id: number) => unwrap(api.DELETE('/subtitles/profiles/{id}', { params: { path: { id } } })),
    onSuccess: done,
  })
}

export function useSaveSubtitleSettings() {
  const done = useInvalidate()
  return useMutation({
    mutationFn: (body: Schemas['SubtitleSettingsInput']) => unwrap(api.PUT('/subtitles/settings', { body })),
    onSuccess: done,
  })
}

export function useSaveSubtitleProvider() {
  const done = useInvalidate()
  return useMutation({
    mutationFn: (v: {
      name: string
      enabled: boolean
      username: string
      apiKey?: string
      password?: string
    }) =>
      unwrap(
        api.PUT('/subtitles/providers/{name}', {
          params: { path: { name: v.name } },
          body: { enabled: v.enabled, username: v.username, apiKey: v.apiKey, password: v.password },
        }),
      ),
    onSuccess: done,
  })
}

export function useTestSubtitleProvider() {
  const done = useInvalidate()
  return useMutation({
    mutationFn: (name: string) =>
      unwrap(api.POST('/subtitles/providers/{name}/test', { params: { path: { name } } })),
    onSuccess: done,
  })
}

export function useDeleteSubtitleProvider() {
  const done = useInvalidate()
  return useMutation({
    mutationFn: (name: string) =>
      unwrap(api.DELETE('/subtitles/providers/{name}', { params: { path: { name } } })),
    onSuccess: done,
  })
}

/**
 * The status words for a track: ● have, ● none needed (a forced subtitle
 * with nothing to find, item 115), ○ wanted, ▲ failed, ◐ searching.
 */
export function trackStatus(t: SubtitleTrack): {
  symbol: string
  word: string
  tone: 'ok' | 'idle' | 'warn' | 'progress'
} {
  switch (t.state) {
    case 'have':
      return { symbol: '●', word: 'have', tone: 'ok' }
    case 'failed':
      return { symbol: '▲', word: 'failed', tone: 'warn' }
    case 'searching':
      return { symbol: '◐', word: 'searching', tone: 'progress' }
    case 'none_needed':
      return { symbol: '●', word: 'none needed', tone: 'ok' }
    default:
      return { symbol: '○', word: 'wanted', tone: 'idle' }
  }
}

/** "en", "en forced", "en HI". */
export function trackLabel(t: Pick<SubtitleTrack, 'lang' | 'forced' | 'hi'>): string {
  return [t.lang, t.forced ? 'forced' : '', t.hi ? 'HI' : ''].filter(Boolean).join(' ')
}

/** Activity's Cancel all: every subtitle sync, running or queued (item 58). */
export function useCancelSubtitleSyncs() {
  const done = useInvalidate()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/subtitles/syncs/cancel')),
    onSuccess: () => {
      done()
      void qc.invalidateQueries({ queryKey: ['jobs'] })
    },
  })
}
