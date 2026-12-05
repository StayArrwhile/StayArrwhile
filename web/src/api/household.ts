import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { api, ApiError, unwrap, type Schemas } from './client'
import { keys } from './queries'

export type HouseholdUser = Schemas['HouseholdUser']
export type UserPatch = Schemas['UserPatch']
export type MediaRequest = Schemas['MediaRequest']
export type AskResult = Schemas['AskResult']
export type MediaServer = Schemas['MediaServer']
export type PinFlow = Schemas['PinFlow']
export type NotifyChannel = Schemas['NotifyChannel']
export type PlayLink = Schemas['PlayLink']
export type NotifySettings = Schemas['NotifySettings']
export type Notifications = Schemas['Notifications']
export type UserNotify = Schemas['UserNotify']

export const householdKeys = {
  account: ['household', 'me'] as const,
  users: ['household', 'users'] as const,
  user: (id: number) => ['household', 'users', id] as const,
  options: ['household', 'options'] as const,
  requests: (group: string, userId?: number) => ['requests', group, userId ?? 0] as const,
  allRequests: ['requests'] as const,
  ask: (term: string) => ['ask', term] as const,
  servers: ['mediaservers'] as const,
  notifications: ['notifications'] as const,
  methods: ['auth', 'methods'] as const,
  play: (kind: string, id: number) => ['play', kind, id] as const,
}

export const myAccountQuery = queryOptions({
  queryKey: householdKeys.account,
  queryFn: () => unwrap(api.GET('/users/me')),
})

export const usersQuery = queryOptions({
  queryKey: householdKeys.users,
  queryFn: () => unwrap(api.GET('/users')),
})

export const userQuery = (id: number) =>
  queryOptions({
    queryKey: householdKeys.user(id),
    queryFn: () => unwrap(api.GET('/users/{id}', { params: { path: { id } } })),
  })

export const userOptionsQuery = queryOptions({
  queryKey: householdKeys.options,
  queryFn: () => unwrap(api.GET('/users/options')),
})

export const requestsQuery = (group: 'all' | 'open' | 'available' | 'pending' = 'all', userId?: number) =>
  queryOptions({
    queryKey: householdKeys.requests(group, userId),
    queryFn: () => unwrap(api.GET('/requests', { params: { query: { group, userId } } })),
  })

export const askQuery = (term: string) =>
  queryOptions({
    queryKey: householdKeys.ask(term),
    queryFn: () => unwrap(api.GET('/requests/search', { params: { query: { term } } })),
    enabled: term.trim().length >= 2,
    staleTime: 30_000,
  })

export const mediaServersQuery = queryOptions({
  queryKey: householdKeys.servers,
  queryFn: () => unwrap(api.GET('/mediaservers')),
})

export const notificationsQuery = queryOptions({
  queryKey: householdKeys.notifications,
  queryFn: () => unwrap(api.GET('/notifications')),
})

export const signInMethodsQuery = queryOptions({
  queryKey: householdKeys.methods,
  queryFn: () => unwrap(api.GET('/auth/methods')),
  staleTime: 60_000,
})

export const playLinksQuery = (kind: 'film' | 'series', id: number) =>
  queryOptions({
    queryKey: householdKeys.play(kind, id),
    queryFn: () => unwrap(api.GET('/play', { params: { query: { kind, id } } })),
    staleTime: 5 * 60_000,
  })

/**
 * Where a TMDB title can be played, in the library or not (item 105: the
 * title page's "● On Plex" for files on disk that aren't in the library).
 * Empty links: no connected server has it.
 */
export const playTitleQuery = (kind: 'film' | 'series', tmdbId: number, title: string, year?: number) =>
  queryOptions({
    queryKey: ['play', 'title', kind, tmdbId] as const,
    queryFn: () =>
      unwrap(
        api.GET('/play/title', {
          params: { query: { kind, tmdbId, title, year: year || undefined } },
        }),
      ),
    staleTime: 5 * 60_000,
  })

/** Everything a request decision changes. */
export function useRefreshRequests() {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: householdKeys.allRequests })
    void qc.invalidateQueries({ queryKey: ['ask'] })
    void qc.invalidateQueries({ queryKey: ['discover'] })
    void qc.invalidateQueries({ queryKey: ['requests', 'add-options'] })
    void qc.invalidateQueries({ queryKey: householdKeys.account })
    void qc.invalidateQueries({ queryKey: ['household', 'users'] })
    void qc.invalidateQueries({ queryKey: ['overview'] })
    void qc.invalidateQueries({ queryKey: keys.summary })
  }
}

export function useCreateRequest() {
  const refresh = useRefreshRequests()
  return useMutation({
    mutationFn: (body: Schemas['NewMediaRequest']) => unwrap(api.POST('/requests', { body })),
    onSettled: refresh,
  })
}

export function useWithdrawRequest() {
  const refresh = useRefreshRequests()
  return useMutation({
    mutationFn: (id: number) => unwrap(api.DELETE('/requests/{id}', { params: { path: { id } } })),
    onSettled: refresh,
  })
}

export function useDecideRequest() {
  const refresh = useRefreshRequests()
  return useMutation({
    mutationFn: ({
      id,
      action,
      profileId,
      note,
      with: choices,
    }: {
      id: number
      action: 'approve' | 'decline' | 'undo'
      profileId?: number
      note?: string
      /** "Approve with…" (v0.3.2): the folder, whether to follow it and whether to search now. */
      with?: Pick<Schemas['DecideInput'], 'rootFolderId' | 'monitored' | 'futureSeasons' | 'searchNow'>
    }) => {
      const path = { id }
      if (action === 'undo') return unwrap(api.POST('/requests/{id}/undo', { params: { path } }))
      const body = { profileId, note: note || undefined, ...(action === 'approve' ? choices : undefined) }
      return action === 'approve'
        ? unwrap(api.POST('/requests/{id}/approve', { params: { path }, body }))
        : unwrap(api.POST('/requests/{id}/decline', { params: { path }, body }))
    },
    onSettled: refresh,
  })
}

export function usePatchUser(id: number | 'me') {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: UserPatch) =>
      id === 'me'
        ? unwrap(api.PATCH('/users/me', { body }))
        : unwrap(api.PATCH('/users/{id}', { params: { path: { id } }, body })),
    onSuccess: (u) => {
      qc.setQueryData(householdKeys.user(u.id), u)
      void qc.invalidateQueries({ queryKey: ['household'] })
      void qc.invalidateQueries({ queryKey: householdKeys.allRequests })
    },
  })
}

export function useServerMutation<V, R>(fn: (v: V) => Promise<R>) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: fn,
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: householdKeys.servers })
      void qc.invalidateQueries({ queryKey: keys.setup })
      void qc.invalidateQueries({ queryKey: householdKeys.methods })
    },
  })
}

export function useNotifyMutation<V, R>(fn: (v: V) => Promise<R>) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: fn,
    onSettled: () => void qc.invalidateQueries({ queryKey: householdKeys.notifications }),
  })
}

export type PinPurpose = 'connect' | 'signin' | 'link'

/**
 * Drives a plex.tv PIN sign-in: start it (opening app.plex.tv in a new
 * window), then poll until the person approves. The token stays on the
 * server; the browser only holds the flow id.
 */
export function usePlexPin(purpose: PinPurpose) {
  const [flow, setFlow] = useState<PinFlow | null>(null)
  const [polling, setPolling] = useState<string | null>(null)
  const [error, setError] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const win = useRef<Window | null>(null)

  // Poll plex.tv (through the server) until the person approves the PIN.
  useEffect(() => {
    if (!polling) return
    let stopped = false
    let timer: number | undefined
    const tick = async () => {
      try {
        const path = { flow: polling }
        const next =
          purpose === 'connect'
            ? await unwrap(api.GET('/mediaservers/plex/pin/{flow}', { params: { path } }))
            : purpose === 'signin'
              ? await unwrap(api.GET('/auth/plex/pin/{flow}', { params: { path } }))
              : await unwrap(api.GET('/users/me/plex/pin/{flow}', { params: { path } }))
        if (stopped) return
        setFlow(next)
        if (next.done) {
          setBusy(false)
          setPolling(null)
          try {
            win.current?.close()
          } catch {
            // the window may belong to plex.tv by now
          }
          return
        }
        timer = window.setTimeout(() => void tick(), 1500)
      } catch (e) {
        if (stopped) return
        setBusy(false)
        setPolling(null)
        setError(e instanceof ApiError ? e : new ApiError(0, undefined))
      }
    }
    timer = window.setTimeout(() => void tick(), 1500)
    return () => {
      stopped = true
      window.clearTimeout(timer)
    }
  }, [polling, purpose])

  const start = useCallback(async () => {
    setPolling(null)
    setError(null)
    setBusy(true)
    // Open the window first (inside the click) so pop-up blockers allow it.
    win.current = window.open('', 'plex-auth', 'width=620,height=720')
    try {
      const f =
        purpose === 'connect'
          ? await unwrap(api.POST('/mediaservers/plex/pin'))
          : purpose === 'signin'
            ? await unwrap(api.POST('/auth/plex/pin'))
            : await unwrap(api.POST('/users/me/plex/pin'))
      setFlow(f)
      if (win.current && !win.current.closed) win.current.location.href = f.authUrl
      else win.current = window.open(f.authUrl, 'plex-auth', 'width=620,height=720')
      setPolling(f.id)
    } catch (e) {
      win.current?.close()
      setBusy(false)
      setError(e instanceof ApiError ? e : new ApiError(0, undefined))
    }
  }, [purpose])

  const reset = useCallback(() => {
    setPolling(null)
    setFlow(null)
    setError(null)
    setBusy(false)
  }, [])

  return { flow, error, busy, start, reset }
}

/** Status words for a request (DESIGN-SYSTEM §1: symbol + word). */
export function requestStatus(r: Pick<MediaRequest, 'status' | 'waiting'>): {
  text: string
  tone: 'ok' | 'progress' | 'idle' | 'warn' | 'error' | 'brass'
  symbol: string
} {
  switch (r.status) {
    case 'pending':
      return { text: 'Pending', tone: 'warn', symbol: '▲' }
    case 'approved':
      return r.waiting
        ? { text: 'Waiting', tone: 'idle', symbol: '○' }
        : { text: 'Approved', tone: 'progress', symbol: '◐' }
    case 'searching':
      return { text: 'Looking for it', tone: 'progress', symbol: '◐' }
    case 'available':
      return { text: 'Docked', tone: 'ok', symbol: '●' }
    case 'declined':
      return { text: 'Declined', tone: 'error', symbol: '✕' }
    case 'failed':
      return { text: 'Failed', tone: 'error', symbol: '✕' }
  }
}

export function roleLabel(role: string): string {
  return { owner: 'Owner · admin', admin: 'Admin', member: 'Member', kids: 'Kids' }[role] ?? role
}

export function signInLabel(source: string): string {
  return { local: 'Local account', jellyfin: 'Jellyfin', plex: 'Plex' }[source] ?? source
}
