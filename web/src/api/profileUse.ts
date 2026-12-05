import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

/** What holds a quality profile, and deleting one (field notes item 95). */
export type ProfileUsage = Schemas['ProfileUsage']

export const profileUsageQuery = (id: number) =>
  queryOptions({
    queryKey: ['profiles', 'usage', id] as const,
    queryFn: () => unwrap(api.GET('/profiles/{id}/usage', { params: { path: { id } } })),
  })

function useRefresh() {
  const qc = useQueryClient()
  return () => {
    for (const k of [['profiles'], ['films'], ['series'], ['music'], ['users'], ['requests']]) {
      void qc.invalidateQueries({ queryKey: k })
    }
  }
}

/** Moves everything on a profile to another, then deletes it ("Move them to…"). */
export function useMoveAndDeleteProfile() {
  const refresh = useRefresh()
  return useMutation({
    mutationFn: async (v: { id: number; toId: number }) => {
      const moved = await unwrap(
        api.POST('/profiles/{id}/move', { params: { path: { id: v.id } }, body: { toId: v.toId } }),
      )
      await unwrap(api.DELETE('/profiles/{id}', { params: { path: { id: v.id } } }))
      return moved
    },
    onSuccess: refresh,
  })
}

export function useDeleteProfile() {
  const refresh = useRefresh()
  return useMutation({
    mutationFn: (id: number) => unwrap(api.DELETE('/profiles/{id}', { params: { path: { id } } })),
    onSuccess: refresh,
  })
}
