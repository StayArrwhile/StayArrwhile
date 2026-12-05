import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, unwrap, type Schemas } from './client'
import { signedInHere } from '@/app/signedIn'

export const keys = {
  setup: ['setup'] as const,
  me: ['me'] as const,
  summary: ['summary'] as const,
  general: ['settings', 'general'] as const,
  apiKey: ['settings', 'apikey'] as const,
  paths: ['setup', 'paths'] as const,
  schedules: ['schedules'] as const,
  job: (id: number) => ['job', id] as const,
}

const unfinished = (j?: Schemas['Job'] | null) => j?.status === 'queued' || j?.status === 'running'

/**
 * A job started from this page (Back up now, Search all missing). Live
 * events keep it current; a reconnect or resync refetches it from the
 * server, never from the answer that started it (137 W1-5), and while it
 * is unfinished it is also asked about every 5 s, in case an event was
 * missed while the stream was down.
 */
export const jobQuery = (id: number) =>
  queryOptions({
    queryKey: keys.job(id),
    queryFn: () => unwrap(api.GET('/system/jobs/{id}', { params: { path: { id } } })),
    enabled: id > 0,
    staleTime: Infinity,
    refetchInterval: (q) => (unfinished(q.state.data) ? 5000 : false),
  })

export const setupStatusQuery = queryOptions({
  queryKey: keys.setup,
  queryFn: () => unwrap(api.GET('/setup/status')),
  staleTime: 30_000,
})

/** The signed-in user, or null when nobody is signed in. */
export const meQuery = queryOptions({
  queryKey: keys.me,
  queryFn: async (): Promise<Schemas['Me'] | null> => {
    try {
      return await unwrap(api.GET('/auth/me'))
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return null
      throw e
    }
  },
  staleTime: 60_000,
})

export const summaryQuery = queryOptions({
  queryKey: keys.summary,
  queryFn: () => unwrap(api.GET('/system/summary')),
  refetchInterval: 60_000,
})

export const generalQuery = queryOptions({
  queryKey: keys.general,
  queryFn: () => unwrap(api.GET('/settings/general')),
})

export const apiKeyQuery = queryOptions({
  queryKey: keys.apiKey,
  queryFn: () => unwrap(api.GET('/settings/apikey')),
})

export const pathsQuery = queryOptions({
  queryKey: keys.paths,
  queryFn: () => unwrap(api.GET('/setup/paths')),
})

export const schedulesQuery = queryOptions({
  queryKey: keys.schedules,
  queryFn: () => unwrap(api.GET('/system/schedules')),
})

export function useLogin() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['LoginInput']) => unwrap(api.POST('/auth/login', { body })),
    onSuccess: (me) => {
      qc.setQueryData(keys.me, me)
      void qc.invalidateQueries({ queryKey: keys.summary })
    },
  })
}

export function useLogout() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/auth/logout')),
    onSuccess: () => {
      signedInHere.set(false)
      qc.clear()
      qc.setQueryData(keys.me, null)
    },
  })
}

export function useCreateOwner() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['NewOwner']) => unwrap(api.POST('/setup/owner', { body })),
    onSuccess: (me) => {
      qc.setQueryData(keys.me, me)
      void qc.invalidateQueries({ queryKey: keys.setup })
    },
  })
}

export function useSavePaths() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['PathsSetupInput']) => unwrap(api.PUT('/setup/paths', { body })),
    onSuccess: (data) => {
      qc.setQueryData(keys.paths, data)
      void qc.invalidateQueries({ queryKey: keys.setup, exact: true })
    },
  })
}

export function useCompleteSetup() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (libraryChoice: 'empty' | 'later' | 'import') =>
      unwrap(api.POST('/setup/complete', { body: { libraryChoice } })),
    onSuccess: (st) => {
      qc.setQueryData(keys.setup, st)
      void qc.invalidateQueries({ queryKey: keys.summary })
    },
  })
}

export function useSaveGeneral() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['GeneralSettings']) => unwrap(api.PUT('/settings/general', { body })),
    onSuccess: (data) => {
      qc.setQueryData(keys.general, data)
      void qc.invalidateQueries({ queryKey: keys.summary })
    },
  })
}

export function useRevealKey() {
  return useMutation({ mutationFn: () => unwrap(api.POST('/settings/apikey/reveal')) })
}

export function useRegenerateKey() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/settings/apikey/regenerate')),
    onSuccess: () => void qc.invalidateQueries({ queryKey: keys.apiKey }),
  })
}

export function useUpdateSchedule() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { kind: string; intervalS: number; enabled: boolean }) =>
      unwrap(
        api.PATCH('/system/schedules/{kind}', {
          params: { path: { kind: v.kind } },
          body: { intervalS: v.intervalS, enabled: v.enabled },
        }),
      ),
    onSuccess: (s) => {
      qc.setQueryData<Schemas['Schedule'][]>(keys.schedules, (old) =>
        old?.map((x) => (x.kind === s.kind ? s : x)),
      )
    },
  })
}

export function useRunSchedule() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (kind: string) =>
      unwrap(api.POST('/system/schedules/{kind}/run', { params: { path: { kind } } })),
    onSuccess: (job) => {
      qc.setQueryData(keys.job(job.id), job)
      void qc.invalidateQueries({ queryKey: keys.schedules })
    },
  })
}
