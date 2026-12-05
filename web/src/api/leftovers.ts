import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { autopilotKeys } from './autopilot'
import { filmKeys } from './films'

/** Left in the download folder (v0.4.3, item 124). */
export type Leftovers = Schemas['Leftovers']
export type Leftover = Schemas['Leftover']

export const leftoverKeys = { all: ['leftovers'] as const }

export const leftoversQuery = queryOptions({
  queryKey: leftoverKeys.all,
  queryFn: () => unwrap(api.GET('/downloads/leftovers')),
})

/** Look again now, not the look from the last two minutes. */
export function useLookAgain() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.GET('/downloads/leftovers', { params: { query: { fresh: true } } })),
    onSuccess: (d) => qc.setQueryData(leftoverKeys.all, d),
  })
}

/** Delete one leftover (path), or every imported one. */
export function useRemoveLeftovers() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { path: string } | { imported: true }) =>
      unwrap(api.POST('/downloads/leftovers/remove', { body: v })),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: leftoverKeys.all })
      void qc.invalidateQueries({ queryKey: filmKeys.history_all })
      void qc.invalidateQueries({ queryKey: autopilotKeys.all })
    },
  })
}
