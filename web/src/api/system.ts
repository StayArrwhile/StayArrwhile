import { keepPreviousData, queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, unwrap, urlBase, type Schemas } from './client'
import { keys } from './queries'

export type Backup = Schemas['Backup']
export type BackupList = Schemas['BackupList']
export type SystemStatus = Schemas['SystemStatus']
export type LogPage = Schemas['LogPage']
export type LogEntry = Schemas['LogEntry']
export type UpdateStatus = Schemas['UpdateStatus']
export type SystemSettings = Schemas['SystemSettings']
export type Job = Schemas['Job']
export type FileFactsStatus = Schemas['FileFactsStatus']

export const systemKeys = {
  status: ['system', 'status'] as const,
  health: ['system', 'health'] as const,
  backups: ['system', 'backups'] as const,
  settings: ['system', 'settings'] as const,
  update: ['system', 'update'] as const,
  running: ['system', 'jobs', 'running'] as const,
  fileFacts: ['system', 'file-facts'] as const,
  logs: (level: string, q: string) => ['system', 'logs', level, q] as const,
}

export const statusQuery = queryOptions({
  queryKey: systemKeys.status,
  queryFn: () => unwrap(api.GET('/system/status')),
  refetchInterval: 10_000,
})

export const backupsQuery = queryOptions({
  queryKey: systemKeys.backups,
  queryFn: () => unwrap(api.GET('/system/backups')),
})

export const systemSettingsQuery = queryOptions({
  queryKey: systemKeys.settings,
  queryFn: () => unwrap(api.GET('/system/settings')),
})

export const updateQuery = queryOptions({
  queryKey: systemKeys.update,
  queryFn: () => unwrap(api.GET('/system/update')),
})

/** Jobs running now; job.progress events keep it current (events.ts). */
export const runningJobsQuery = queryOptions({
  queryKey: systemKeys.running,
  queryFn: () => unwrap(api.GET('/system/jobs', { params: { query: { status: 'running', limit: 50 } } })),
  refetchInterval: 15_000,
})

/**
 * "Read file details" (v0.3.2): how many film and episode files have been
 * read, the pace and whether it is paused. Asked again every few seconds
 * while it works, less often between runs.
 */
export const fileFactsQuery = queryOptions({
  queryKey: systemKeys.fileFacts,
  queryFn: () => unwrap(api.GET('/system/file-facts')),
  refetchInterval: (q) => {
    const s = q.state.data?.state
    return s === 'reading' || s === 'waiting' ? 5_000 : 30_000
  },
})

function useFileFactsAction(path: '/system/file-facts/pause' | '/system/file-facts/resume') {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST(path)),
    onSuccess: (st) => {
      qc.setQueryData(systemKeys.fileFacts, st)
      void qc.invalidateQueries({ queryKey: systemKeys.running })
    },
  })
}

/** Pauses "Read file details" until it is resumed (kept across restarts). */
export function usePauseFileFacts() {
  return useFileFactsAction('/system/file-facts/pause')
}

/** Lifts the pause and carries on reading now. */
export function useResumeFileFacts() {
  return useFileFactsAction('/system/file-facts/resume')
}

export function logsQuery(level: '' | 'debug' | 'info' | 'warn' | 'error', q: string) {
  return queryOptions({
    queryKey: systemKeys.logs(level, q),
    queryFn: () =>
      unwrap(
        api.GET('/system/logs', {
          params: { query: { level: level || undefined, q: q || undefined, limit: 2000 } },
        }),
      ),
    refetchInterval: 10_000,
    placeholderData: keepPreviousData,
  })
}

export function backupDownloadUrl(name: string) {
  return `${urlBase()}/api/v1/system/backups/${encodeURIComponent(name)}/download`
}

export function logsDownloadUrl() {
  return `${urlBase()}/api/v1/system/logs/download`
}

export function useBackupNow() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/system/backups')),
    onSuccess: (job) => {
      qc.setQueryData(keys.job(job.id), job)
      void qc.invalidateQueries({ queryKey: systemKeys.running })
    },
  })
}

export function useDeleteBackup() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (name: string) =>
      unwrap(api.DELETE('/system/backups/{name}', { params: { path: { name } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: systemKeys.backups }),
  })
}

export function useRestoreBackup() {
  return useMutation({
    mutationFn: (name: string) =>
      unwrap(
        api.POST('/system/backups/{name}/restore', { params: { path: { name } }, body: { confirm: name } }),
      ),
  })
}

/** Uploads a backup file (raw zip body) so it can be restored. */
export function useUploadBackup() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (file: File): Promise<Backup> => {
      let res: Response
      try {
        res = await fetch(`${urlBase()}/api/v1/system/backups/upload`, {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/zip' },
          body: file,
        })
      } catch {
        throw new ApiError(0, {
          title: "Can't reach StayArrwhile",
          detail: 'The upload did not get through.',
          fix: 'Check that StayArrwhile is running, then try again.',
        })
      }
      const body: unknown = await res.json().catch(() => undefined)
      if (!res.ok) throw new ApiError(res.status, body as Partial<Schemas['Problem']>)
      return body as Backup
    },
    onSuccess: () => void qc.invalidateQueries({ queryKey: systemKeys.backups }),
  })
}

export function useSaveSystemSettings() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: SystemSettings) => unwrap(api.PUT('/system/settings', { body })),
    onSuccess: (v) => {
      qc.setQueryData(systemKeys.settings, v)
      void qc.invalidateQueries({ queryKey: systemKeys.backups })
      void qc.invalidateQueries({ queryKey: systemKeys.update })
      void qc.invalidateQueries({ queryKey: systemKeys.health })
    },
  })
}

export function useCheckForUpdate() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/system/update')),
    onSuccess: (v) => {
      qc.setQueryData(systemKeys.update, v)
      void qc.invalidateQueries({ queryKey: systemKeys.health })
    },
  })
}

export function useRunHealthChecks() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/system/health/run')),
    onSuccess: (checks) => qc.setQueryData(systemKeys.health, checks),
  })
}

export function useRestart() {
  return useMutation({ mutationFn: () => unwrap(api.POST('/system/restart')) })
}

/**
 * Waits for the server to come back after a restart (it answers /health
 * again), then reloads the page. Gives up after about two minutes.
 */
export async function waitForRestart(onTick?: (seconds: number) => void): Promise<boolean> {
  const started = Date.now()
  // Give the old process a moment to stop listening.
  await new Promise((r) => setTimeout(r, 1500))
  while (Date.now() - started < 120_000) {
    onTick?.(Math.round((Date.now() - started) / 1000))
    try {
      const r = await fetch(`${urlBase()}/api/v1/health`, { cache: 'no-store' })
      if (r.ok) return true
    } catch {
      // still restarting
    }
    await new Promise((r) => setTimeout(r, 1000))
  }
  return false
}

/** F21: check a backup in the off-site folder and bring a copy back to restore. */
export function useFetchOffsiteBackup() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (name: string) =>
      unwrap(api.POST('/system/backups/offsite/{name}/fetch', { params: { path: { name } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: systemKeys.backups }),
  })
}
