import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { musicKeys } from './music'
import { stateOf } from './ownerAsked'

/** The music inbox (#93): unsorted music dropped into a music root's _inbox. */
export type InboxItem = Schemas['InboxItem']
export type InboxList = Schemas['InboxList']
export type InboxGuess = Schemas['InboxGuess']

export const inboxKeys = { all: ['inbox'] as const, list: ['inbox', 'list'] as const }

export const inboxQuery = queryOptions({
  queryKey: inboxKeys.list,
  queryFn: () => unwrap(api.GET('/music/inbox')),
})

function useDone() {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: inboxKeys.all })
    void qc.invalidateQueries({ queryKey: ['overview'] })
    // The music section's state, never a search or lookup the owner asked for.
    void qc.invalidateQueries(stateOf(musicKeys.all))
  }
}

/** Look now: the inbox read, its new albums identified. Answers with the job. */
export function useInboxLook() {
  const done = useDone()
  return useMutation({ mutationFn: () => unwrap(api.POST('/music/inbox/look')), onSuccess: done })
}

/**
 * Files one album as the look's best guess, or the guess picked, named by
 * its release group and artist (never its place in the list, which a fresh
 * look-up may order differently). Answers with the job.
 */
export function useFileFromInbox() {
  const done = useDone()
  return useMutation({
    mutationFn: (v: { id: number; groupMbid?: string; artistMbid?: string }) =>
      unwrap(
        api.POST('/music/inbox/{id}/file', {
          params: { path: { id: v.id } },
          body: { groupMbid: v.groupMbid, artistMbid: v.artistMbid },
        }),
      ),
    onSuccess: done,
  })
}

/** Files every sure album, one at a time. Answers with the job. */
export function useFileSureFromInbox() {
  const done = useDone()
  return useMutation({ mutationFn: () => unwrap(api.POST('/music/inbox/file-sure')), onSuccess: done })
}

export function useIgnoreInInbox() {
  const done = useDone()
  return useMutation({
    mutationFn: (v: { id: number; ignore: boolean }) =>
      unwrap(
        api.POST('/music/inbox/{id}/ignore', { params: { path: { id: v.id } }, body: { ignore: v.ignore } }),
      ),
    onSuccess: done,
  })
}

/** Puts a filed album's files back in the inbox. */
export function useUndoInboxFiling() {
  const done = useDone()
  return useMutation({
    mutationFn: (id: number) => unwrap(api.POST('/music/inbox/{id}/undo', { params: { path: { id } } })),
    onSuccess: done,
  })
}
