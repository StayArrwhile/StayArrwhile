import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { markArtistAdded } from './music'
import { stateOf } from './ownerAsked'

/** Found on disk (v0.4.1, field notes item 97). */
export type FoundItem = Schemas['FoundItem']
export type FoundList = Schemas['FoundList']
export type FoundAdded = Schemas['FoundAdded']

export const foundKeys = {
  all: ['found'] as const,
  list: ['found', 'list'] as const,
  title: (kind: string, tmdbId: number) => ['found', 'title', kind, tmdbId] as const,
}

export const foundQuery = queryOptions({
  queryKey: foundKeys.list,
  queryFn: () => unwrap(api.GET('/library/found')),
})

/** What's on disk for a title not in the library (null when nothing is). */
export const foundForTitleQuery = (kind: 'film' | 'tv', tmdbId: number) =>
  queryOptions({
    queryKey: foundKeys.title(kind, tmdbId),
    queryFn: async () => {
      const r = await api.GET('/library/found/title', { params: { query: { kind, tmdbId } } })
      if (r.response.status === 404) return null
      return unwrap(Promise.resolve(r))
    },
  })

function useInvalidate() {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: foundKeys.all })
    void qc.invalidateQueries({ queryKey: ['overview'] })
    void qc.invalidateQueries({ queryKey: ['summary'] })
    // The title it became: its page (under ['discover']), the film or
    // series and the library's rows, so the page shows it here, not Add
    // (138 W2-7: it went on offering Add until a reload).
    void qc.invalidateQueries({ queryKey: ['discover'] })
    void qc.invalidateQueries(stateOf(['films']))
    void qc.invalidateQueries(stateOf(['series']))
    void qc.invalidateQueries({ queryKey: ['library'] })
    // An artist folder added (item 105): the music pages.
    void qc.invalidateQueries(stateOf(['music']))
  }
}

/** An artist folder's albums to follow once added (item 105). */
export type FoundMonitor = 'existing' | 'all' | 'none'

export interface AddFound {
  id: number
  tmdbId?: number
  /** Music: the MusicBrainz artist picked with Match to…; left out, the one by the folder's exact name. */
  mbid?: string
  /** Music: which albums are followed (default: the ones with files). */
  monitor?: FoundMonitor
  moveIntoFolder?: boolean
}

export function useAddFound() {
  const done = useInvalidate()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: AddFound) =>
      unwrap(
        api.POST('/library/found/{id}/add', {
          params: { path: { id: v.id } },
          body: { tmdbId: v.tmdbId, mbid: v.mbid, monitor: v.monitor, moveIntoFolder: v.moveIntoFolder },
        }),
      ),
    onSuccess: (added, v) => {
      if (added.kind === 'artist' && v.mbid) markArtistAdded(qc, v.mbid, added.id)
      done()
    },
  })
}

export function useIgnoreFound() {
  const done = useInvalidate()
  return useMutation({
    mutationFn: (v: { id: number; ignore: boolean }) =>
      unwrap(
        api.POST('/library/found/{id}/ignore', {
          params: { path: { id: v.id } },
          body: { ignore: v.ignore },
        }),
      ),
    onSuccess: done,
  })
}

/** A section's "Add all sure matches", queued or running. */
export type FoundAddAll = Schemas['FoundAddAll']

/**
 * Starts a section's Add all as one background job (or answers with the one
 * already under way). Its job's events keep its line current.
 */
export function useAddAllFound() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { kind: FoundItem['kind']; monitor?: FoundMonitor }) =>
      unwrap(api.POST('/library/found/add-all', { body: { kind: v.kind, monitor: v.monitor } })),
    onSuccess: (started) => {
      qc.setQueryData(['job', started.job.id], started.job)
      void qc.invalidateQueries({ queryKey: foundKeys.list })
    },
  })
}

/** Stops a section's Add all once the title in hand is added. */
export function useStopAddAll() {
  return useMutation({
    mutationFn: (jobId: number) =>
      unwrap(api.POST('/system/jobs/{id}/cancel', { params: { path: { id: jobId } } })),
  })
}

/** "Look now": the root folders only. Resolves when the job has finished. */
export function useLookNow() {
  const done = useInvalidate()
  return useMutation({
    mutationFn: async () => {
      const job = await unwrap(api.POST('/library/found/scan'))
      for (let i = 0; i < 600; i++) {
        const j = await unwrap(api.GET('/system/jobs/{id}', { params: { path: { id: job.id } } }))
        if (j.status === 'done' || j.status === 'failed' || j.status === 'cancelled') return j
        await new Promise((r) => setTimeout(r, 500))
      }
      return job
    },
    onSuccess: done,
  })
}
