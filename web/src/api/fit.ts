import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { stateOf } from './ownerAsked'

// Files that don't fit their profile (v0.4.5): why, Keep this file, and the
// title page's Replace dialog: its search and grab.

export type FileFit = Schemas['FileFit']
export type FitReplaced = Schemas['FitReplaced']
export type ReplaceInfo = Schemas['ReplaceInfo']

/** What a Replace dialog searches over: a film's file, or an episode's. */
export type ReplaceTarget = { kind: 'film'; id: number } | { kind: 'series'; id: number; episodeId: number }

export const fitKeys = {
  // Under the section's releases: a search the owner asked for, which live
  // updates and a reconnect leave alone (ownerAsked.ts), as they do the
  // Releases tab's. Not under that tab's own key, so its Search again
  // leaves this one alone too.
  replace: (t: ReplaceTarget, lower: boolean) =>
    [t.kind === 'film' ? 'films' : 'series', 'releases', 'replace', t, lower] as const,
}

/** The Replace dialog's search: every release judged as a copy that fits. */
export const replaceSearchQuery = (t: ReplaceTarget, lower: boolean, enabled: boolean) =>
  queryOptions({
    queryKey: fitKeys.replace(t, lower),
    queryFn: async () => {
      if (t.kind === 'film') {
        const r = await unwrap(
          api.GET('/films/{id}/releases', {
            params: { path: { id: t.id }, query: { replace: true, lower } },
          }),
        )
        return { decisions: r.decisions, replace: r.replace, label: '', lower }
      }
      const r = await unwrap(
        api.GET('/series/{id}/releases', {
          params: {
            path: { id: t.id },
            query: { episodeId: t.episodeId, replace: true, lower },
          },
        }),
      )
      return { decisions: r.decisions, replace: r.replace, label: r.label, lower }
    },
    enabled,
    // Each dialog searches afresh: the server keeps one replace search per
    // film or series, and lower choice, for the grab, so another dialog's
    // results, kept here, would offer a copy the grab no longer knows.
    staleTime: 0,
    gcTime: 0,
    retry: false,
  })

/**
 * Grab a copy from the Replace dialog's search. It names the search the
 * copy was picked from: lower is that search's choice (its answer's lower),
 * and a series' grab names the episode. The server keeps each apart and
 * judges the grab by that one, whichever search ended last.
 */
export function useReplaceGrab(t: ReplaceTarget) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { guid: string; indexerId?: number; lower: boolean }) =>
      t.kind === 'film'
        ? unwrap(
            api.POST('/films/{id}/releases/grab', {
              params: { path: { id: t.id } },
              body: { ...body, replace: true },
            }),
          )
        : unwrap(
            api.POST('/series/{id}/releases/grab', {
              params: { path: { id: t.id } },
              body: { ...body, replace: true, episodeId: t.episodeId },
            }),
          ),
    onSuccess: () => {
      void qc.invalidateQueries(stateOf([t.kind === 'film' ? 'films' : 'series']))
      void qc.invalidateQueries({ queryKey: ['queue'] })
    },
  })
}

/** Keep this file (or stop keeping it). */
export function useKeepMisfit() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: Schemas['FitKeepInput']) => unwrap(api.POST('/fit/keep', { body })),
    onSuccess: (_, v) => void qc.invalidateQueries(stateOf([v.kind === 'film' ? 'films' : 'series'])),
  })
}
