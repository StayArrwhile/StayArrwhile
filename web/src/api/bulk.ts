import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

/** F29 (v0.4.1): many titles changed together. */
export type BulkKind = 'film' | 'series' | 'artist'
export type BulkChange = Schemas['BulkChange']
export type BulkResult = Schemas['BulkResult']
export type BulkFilter = NonNullable<Schemas['BulkInput']['filter']>

export interface BulkRequest {
  kind: BulkKind
  /** The titles picked; left out with `filter` (films: every match). */
  ids?: number[]
  filter?: BulkFilter
  change: BulkChange
  dryRun?: boolean
  confirm?: string
}

function post(r: BulkRequest) {
  const body = { ids: r.ids, filter: r.filter, change: r.change, dryRun: r.dryRun, confirm: r.confirm }
  switch (r.kind) {
    case 'film':
      return unwrap(api.POST('/films/bulk', { body }))
    case 'series':
      return unwrap(api.POST('/series/bulk', { body }))
    default:
      return unwrap(api.POST('/music/artists/bulk', { body }))
  }
}

function useRefresh() {
  const qc = useQueryClient()
  return () => {
    for (const k of [['films'], ['series'], ['music'], ['overview'], ['history'], ['title'], ['profiles']]) {
      void qc.invalidateQueries({ queryKey: k })
    }
  }
}

/** The plan: the confirm dialog's words (nothing changes). */
export function useBulkPlan() {
  return useMutation({ mutationFn: (r: BulkRequest) => post({ ...r, dryRun: true }) })
}

/** The change itself. */
export function useBulkRun() {
  const refresh = useRefresh()
  return useMutation({ mutationFn: (r: BulkRequest) => post({ ...r, dryRun: false }), onSuccess: refresh })
}

export function useBulkUndo() {
  const refresh = useRefresh()
  return useMutation({
    mutationFn: (token: string) => unwrap(api.POST('/bulk/undo', { body: { token } })),
    onSuccess: refresh,
  })
}
