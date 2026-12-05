import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { stateOf } from './ownerAsked'
import { filmKeys } from './films'

export type SeriesRow = Schemas['SeriesRow']
export type SeriesDetail = Schemas['SeriesDetail']
export type Episode = Schemas['Episode']
export type SeriesLookup = Schemas['SeriesLookupResult']
export type MonitorOption = Schemas['MonitorOption']
export type Forecast = Schemas['Forecast']
export type ForecastItem = Schemas['ForecastItem']
export type StormWarning = Schemas['StormWarning']
export type Overview = Schemas['Overview']

export const seriesKeys = {
  all: ['series'] as const,
  list: ['series', 'list'] as const,
  detail: (id: number) => ['series', 'detail', id] as const,
  episodes: (id: number) => ['series', 'episodes', id] as const,
  history: (id: number) => ['series', 'history', id] as const,
  releases: (id: number, what: string) => ['series', 'releases', id, what] as const,
  forecast: (from: string) => ['forecast', from] as const,
  feed: ['forecast', 'feed'] as const,
  overview: ['overview'] as const,
}

export const seriesListQuery = queryOptions({
  queryKey: seriesKeys.list,
  queryFn: () => unwrap(api.GET('/series')),
  staleTime: 30_000,
})

export const seriesQuery = (id: number) =>
  queryOptions({
    queryKey: seriesKeys.detail(id),
    queryFn: () => unwrap(api.GET('/series/{id}', { params: { path: { id } } })),
  })

export const episodesQuery = (id: number) =>
  queryOptions({
    queryKey: seriesKeys.episodes(id),
    queryFn: () => unwrap(api.GET('/series/{id}/episodes', { params: { path: { id } } })),
  })

export const seriesHistoryQuery = (id: number) =>
  queryOptions({
    queryKey: seriesKeys.history(id),
    queryFn: () => unwrap(api.GET('/series/{id}/history', { params: { path: { id } } })),
  })

/** Manual search for an episode or a season; runs only when asked. */
export const seriesReleasesQuery = (id: number, what: { season?: number; episodeId?: number } | null) =>
  queryOptions({
    queryKey: seriesKeys.releases(id, what ? `${what.season ?? ''}:${what.episodeId ?? ''}` : 'none'),
    queryFn: () =>
      unwrap(
        api.GET('/series/{id}/releases', {
          params: { path: { id }, query: { season: what?.season, episodeId: what?.episodeId } },
        }),
      ),
    enabled: what !== null,
    staleTime: 10 * 60_000,
    gcTime: 30 * 60_000,
  })

export const forecastQuery = (from?: string) =>
  queryOptions({
    queryKey: seriesKeys.forecast(from ?? 'today'),
    queryFn: () => unwrap(api.GET('/forecast', { params: { query: { from } } })),
    staleTime: 60_000,
  })

export const feedQuery = queryOptions({
  queryKey: seriesKeys.feed,
  queryFn: () => unwrap(api.GET('/forecast/feed')),
  staleTime: Infinity,
})

/** The Overview's This week numbers (F3, v0.2.2); refreshed with the Overview. */
export const overviewWeekQuery = queryOptions({
  queryKey: [...seriesKeys.overview, 'week'] as const,
  queryFn: () => unwrap(api.GET('/overview/week')),
  staleTime: 60_000,
})

export const overviewQuery = queryOptions({
  queryKey: seriesKeys.overview,
  queryFn: () => unwrap(api.GET('/overview')),
  staleTime: 15_000,
})

function useInvalidateSeries() {
  const qc = useQueryClient()
  return (id?: number) => {
    void qc.invalidateQueries(stateOf(seriesKeys.all))
    void qc.invalidateQueries({ queryKey: ['forecast'] })
    void qc.invalidateQueries({ queryKey: seriesKeys.overview })
    void qc.invalidateQueries({ queryKey: ['summary'] })
    if (id) void qc.invalidateQueries({ queryKey: seriesKeys.detail(id) })
  }
}

export function useAddSeries() {
  const done = useInvalidateSeries()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['AddSeriesInput']) => unwrap(api.POST('/series', { body })),
    onSuccess: (s) => {
      qc.setQueryData(seriesKeys.detail(s.id), s)
      void qc.invalidateQueries({ queryKey: ['search'] })
      done()
    },
  })
}

export function useUpdateSeries(id: number) {
  const done = useInvalidateSeries()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['UpdateSeriesInput']) =>
      unwrap(api.PUT('/series/{id}', { params: { path: { id } }, body })),
    onSuccess: (s) => {
      qc.setQueryData(seriesKeys.detail(id), s)
      done(id)
    },
  })
}

export function useDeleteSeries() {
  const done = useInvalidateSeries()
  return useMutation({
    mutationFn: (v: { id: number; deleteFiles: boolean }) =>
      unwrap(
        api.DELETE('/series/{id}', { params: { path: { id: v.id }, query: { deleteFiles: v.deleteFiles } } }),
      ),
    onSuccess: () => done(),
  })
}

export function useMonitorSeries(id: number) {
  const done = useInvalidateSeries()
  return useMutation({
    mutationFn: (monitor: MonitorOption) =>
      unwrap(api.POST('/series/{id}/monitor', { params: { path: { id } }, body: { monitor } })),
    onSuccess: () => done(id),
  })
}

export function useSetEpisodeMonitored(seriesId: number) {
  const done = useInvalidateSeries()
  return useMutation({
    mutationFn: (v: { id: number; monitored: boolean }) =>
      unwrap(api.PUT('/episodes/{id}', { params: { path: { id: v.id } }, body: { monitored: v.monitored } })),
    onSuccess: () => done(seriesId),
  })
}

export function useSeriesSearch(id: number) {
  return useMutation({
    mutationFn: (body: { season?: number; episodeIds?: number[] }) =>
      unwrap(api.POST('/series/{id}/search', { params: { path: { id } }, body })),
  })
}

/** Follows (or stops following) one season of a series. */
export function useFollowSeason(id: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { season: number; on: boolean }) =>
      unwrap(
        api.PUT('/series/{id}/seasons/{season}', {
          params: { path: { id, season: v.season } },
          body: { monitored: v.on },
        }),
      ),
    onSuccess: () => void qc.invalidateQueries(stateOf(seriesKeys.all)),
  })
}

export function useRefreshSeries() {
  return useMutation({
    mutationFn: (id: number) => unwrap(api.POST('/series/{id}/refresh', { params: { path: { id } } })),
  })
}

export function useGrabSeries(id: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['GrabInput']) =>
      unwrap(api.POST('/series/{id}/releases/grab', { params: { path: { id } }, body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: seriesKeys.detail(id) })
      void qc.invalidateQueries({ queryKey: seriesKeys.episodes(id) })
      void qc.invalidateQueries({ queryKey: filmKeys.queue })
    },
  })
}

export function useStormFix() {
  const qc = useQueryClient()
  const done = () => {
    void qc.invalidateQueries({ queryKey: ['forecast'] })
    void qc.invalidateQueries({ queryKey: seriesKeys.overview })
    void qc.invalidateQueries(stateOf(seriesKeys.all))
  }
  const fix = useMutation({
    mutationFn: (v: { id: number; choice: 'primary' | 'secondary' }) =>
      unwrap(
        api.POST('/forecast/warnings/{id}/fix', {
          params: { path: { id: v.id } },
          body: { choice: v.choice },
        }),
      ),
    onSuccess: done,
  })
  const undo = useMutation({
    mutationFn: (id: number) =>
      unwrap(api.POST('/forecast/warnings/{id}/undo', { params: { path: { id } } })),
    onSuccess: done,
  })
  // Phase 9: put a warning away until it clears, or for a few days.
  const putAway = useMutation({
    mutationFn: (v: { id: number; days?: 1 | 3 | 7 }) =>
      v.days
        ? unwrap(
            api.POST('/forecast/warnings/{id}/snooze', {
              params: { path: { id: v.id } },
              body: { days: v.days },
            }),
          )
        : unwrap(api.POST('/forecast/warnings/{id}/dismiss', { params: { path: { id: v.id } } })),
    onSuccess: done,
  })
  return { fix, undo, putAway }
}
