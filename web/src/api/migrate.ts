import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, unwrap, urlBase, type Schemas } from './client'

export type MigrateRun = Schemas['MigrateRun']
export type MigratePlan = Schemas['MigratePlan']
export type MigrateDecisions = Schemas['MigrateDecisions']
export type MigrateSources = Schemas['MigrateSources']
export type MigrateProbe = Schemas['MigrateProbe']

export const migrateKeys = {
  sources: ['migrate', 'sources'] as const,
  latest: ['migrate', 'latest'] as const,
}

const busy = (s?: string) => s === 'scanning' || s === 'queued' || s === 'running'

export const migrateSourcesQuery = queryOptions({
  queryKey: migrateKeys.sources,
  queryFn: () => unwrap(api.GET('/migrate/sources')),
})

/** The newest scan or import, or null when there has never been one. */
export const latestMigrateQuery = queryOptions({
  queryKey: migrateKeys.latest,
  queryFn: async (): Promise<MigrateRun | null> => {
    try {
      return await unwrap(api.GET('/migrate/latest'))
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) return null
      throw e
    }
  },
  // Poll while something is happening; the run itself is the source of truth.
  refetchInterval: (q) => (busy(q.state.data?.status) ? 700 : false),
})

export function useSaveSources() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['MigrateSourcesInput']) => unwrap(api.PUT('/migrate/sources', { body })),
    onSuccess: (data) => qc.setQueryData(migrateKeys.sources, data),
  })
}

export function useProbe() {
  return useMutation({ mutationFn: () => unwrap(api.POST('/migrate/probe')) })
}

export function useScan() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/migrate/scan')),
    onSuccess: (run) => qc.setQueryData(migrateKeys.latest, run),
  })
}

export function useDecide(id: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: MigrateDecisions) =>
      unwrap(api.PUT('/migrate/runs/{id}/decisions', { params: { path: { id } }, body })),
    onSuccess: (plan) =>
      qc.setQueryData<MigrateRun | null>(migrateKeys.latest, (old) => (old ? { ...old, plan } : old)),
  })
}

export function useStartImport(id: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: MigrateDecisions) =>
      unwrap(api.POST('/migrate/runs/{id}/start', { params: { path: { id } }, body })),
    onSuccess: (run) => {
      qc.setQueryData(migrateKeys.latest, run)
      void qc.invalidateQueries({ queryKey: ['summary'] })
    },
  })
}

/** Where the JSON report downloads from. */
export function reportURL(id: number) {
  return `${urlBase()}/api/v1/migrate/runs/${id}/report`
}
