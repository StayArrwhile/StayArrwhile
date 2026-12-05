import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { filmKeys } from './films'

export type Indexer = Schemas['Indexer']
export type IndexerInput = Schemas['IndexerInput']
export type IndexerTestResult = Schemas['IndexerTestResult']
export type RateAdvice = Schemas['RateAdvice']
export type Definition = Schemas['Definition']
export type DefinitionList = Schemas['DefinitionList']
export type IndexerOptions = Schemas['IndexerOptions']
export type FlareSolverrStatus = Schemas['FlareSolverrStatus']
export type FlareSolverrPing = Schemas['FlareSolverrPing']
export type HealthCheck = Schemas['HealthCheck']

export const indexerKeys = {
  list: filmKeys.indexers,
  advice: ['indexers', 'advice'] as const,
  definitions: ['indexers', 'definitions'] as const,
  options: ['indexers', 'options'] as const,
  flaresolverr: ['indexers', 'flaresolverr'] as const,
  flarePing: ['indexers', 'flaresolverr', 'ping'] as const,
  feeds: ['indexers', 'feeds'] as const,
  health: ['system', 'health'] as const,
}

export const indexerListQuery = queryOptions({
  queryKey: indexerKeys.list,
  queryFn: () => unwrap(api.GET('/indexers')),
  refetchInterval: 60_000,
})

export const adviceQuery = queryOptions({
  queryKey: indexerKeys.advice,
  queryFn: () => unwrap(api.GET('/indexers/advice')),
})

export const definitionsQuery = queryOptions({
  queryKey: indexerKeys.definitions,
  queryFn: () => unwrap(api.GET('/indexers/definitions')),
})

export const indexerOptionsQuery = queryOptions({
  queryKey: indexerKeys.options,
  queryFn: () => unwrap(api.GET('/indexers/options')),
})

export const flareQuery = queryOptions({
  queryKey: indexerKeys.flaresolverr,
  queryFn: () => unwrap(api.GET('/indexers/flaresolverr')),
})

/** Whether FlareSolverr answers (the server asks it with a short timeout and keeps the answer 15 s). */
export const flarePingQuery = queryOptions({
  queryKey: indexerKeys.flarePing,
  queryFn: () => unwrap(api.GET('/indexers/flaresolverr/ping')),
  staleTime: 10_000,
})

export const feedsQuery = queryOptions({
  queryKey: indexerKeys.feeds,
  queryFn: () => unwrap(api.GET('/indexers/feeds')),
})

export const healthQuery = queryOptions({
  queryKey: indexerKeys.health,
  queryFn: () => unwrap(api.GET('/system/health')),
  refetchInterval: 60_000,
})

/** Everything the indexer screens read changes together. */
export function useRefreshIndexers() {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: ['indexers'] })
    void qc.invalidateQueries({ queryKey: indexerKeys.health })
    void qc.invalidateQueries({ queryKey: ['summary'] })
  }
}

export function useTestIndexer() {
  const refresh = useRefreshIndexers()
  return useMutation({
    mutationFn: (id: number) => unwrap(api.POST('/indexers/{id}/test', { params: { path: { id } } })),
    onSettled: refresh,
  })
}

export function useRetryIndexer() {
  const refresh = useRefreshIndexers()
  return useMutation({
    mutationFn: (id: number) => unwrap(api.POST('/indexers/{id}/retry', { params: { path: { id } } })),
    onSettled: refresh,
  })
}

export function useTestAll() {
  const refresh = useRefreshIndexers()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/indexers/test-all')),
    onSettled: refresh,
  })
}

export function useSetEnabled() {
  const refresh = useRefreshIndexers()
  return useMutation({
    mutationFn: (v: { id: number; enabled: boolean }) =>
      unwrap(
        api.PUT('/indexers/{id}/enabled', { params: { path: { id: v.id } }, body: { enabled: v.enabled } }),
      ),
    onSettled: refresh,
  })
}

export function useRateFix() {
  const refresh = useRefreshIndexers()
  const fix = useMutation({
    mutationFn: (v: { id: number; minutes: number }) =>
      unwrap(
        api.PUT('/indexers/{id}/rate-fix', { params: { path: { id: v.id } }, body: { minutes: v.minutes } }),
      ),
    onSettled: refresh,
  })
  const undo = useMutation({
    mutationFn: (id: number) => unwrap(api.DELETE('/indexers/{id}/rate-fix', { params: { path: { id } } })),
    onSettled: refresh,
  })
  return { fix, undo }
}

export function useSaveIndexer(existing?: Indexer) {
  const refresh = useRefreshIndexers()
  return useMutation({
    mutationFn: (body: IndexerInput) =>
      existing
        ? unwrap(api.PUT('/indexers/{id}', { params: { path: { id: existing.id } }, body }))
        : unwrap(api.POST('/indexers', { body })),
    onSuccess: refresh,
  })
}

export function useDeleteIndexer() {
  const refresh = useRefreshIndexers()
  return useMutation({
    mutationFn: (id: number) => unwrap(api.DELETE('/indexers/{id}', { params: { path: { id } } })),
    onSuccess: refresh,
  })
}

export function useTestFlare() {
  const refresh = useRefreshIndexers()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/indexers/flaresolverr/test')),
    onSettled: refresh,
  })
}

export function useSaveOptions() {
  const refresh = useRefreshIndexers()
  return useMutation({
    mutationFn: (body: IndexerOptions) => unwrap(api.PUT('/indexers/options', { body })),
    onSuccess: refresh,
  })
}

export function useReloadDefinitions() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/indexers/definitions/reload')),
    onSuccess: (d) => qc.setQueryData(indexerKeys.definitions, d),
  })
}

/** "Newznab · usenet · priority 1", "Torznab · via FlareSolverr", "Cardigann · Lantern". */
export function protoLine(ix: Indexer): string {
  const kind = ix.kind === 'newznab' ? 'Newznab' : ix.kind === 'torznab' ? 'Torznab' : 'Cardigann'
  const parts = [kind]
  if (ix.kind === 'cardigann' && ix.definition && ix.definition !== ix.name) parts.push(ix.definition)
  parts.push(ix.flaresolverr ? 'via FlareSolverr' : ix.protocol === 'usenet' ? 'usenet' : 'torrents')
  parts.push(`priority ${ix.priority}`)
  return parts.join(' · ')
}
