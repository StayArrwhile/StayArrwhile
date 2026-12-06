import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { stateOf } from './ownerAsked'

// Files that don't fit their profile (v0.4.5): why, Keep this file, the
// Replace dialog's search and grab, and Replace for many (Select mode,
// Replace all).

export type FileFit = Schemas['FileFit']
export type FitReplaced = Schemas['FitReplaced']
export type ReplaceInfo = Schemas['ReplaceInfo']
export type FitReplacePlan = Schemas['FitReplacePlan']
export type FitReplaceInput = Schemas['FitReplaceInput']

/** What a Replace dialog searches over: a film, or a series' episode or season. */
export type ReplaceTarget =
  { kind: 'film'; id: number } | { kind: 'series'; id: number; episodeId?: number; season?: number }

export const fitKeys = {
  replace: (t: ReplaceTarget, lower: boolean) => ['fit', 'replace', t, lower] as const,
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
        return { decisions: r.decisions, replace: r.replace, label: '' }
      }
      const r = await unwrap(
        api.GET('/series/{id}/releases', {
          params: {
            path: { id: t.id },
            query: { episodeId: t.episodeId, season: t.season, replace: true, lower },
          },
        }),
      )
      return { decisions: r.decisions, replace: r.replace, label: r.label }
    },
    enabled,
    staleTime: 5 * 60_000,
    gcTime: 10 * 60_000,
    retry: false,
  })

/** Grab a copy from the Replace dialog's search. */
export function useReplaceGrab(t: ReplaceTarget) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { guid: string; indexerId?: number }) =>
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
              body: { ...body, replace: true },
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

/** Replace for many: the plan (dryRun) and the request. */
export function useReplaceMisfits() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: FitReplaceInput) => unwrap(api.POST('/fit/replace', { body })),
    onSuccess: (_, v) => {
      if (v.dryRun) return
      void qc.invalidateQueries(stateOf([v.kind === 'film' ? 'films' : 'series']))
      void qc.invalidateQueries({ queryKey: ['autopilot'] })
    },
  })
}
