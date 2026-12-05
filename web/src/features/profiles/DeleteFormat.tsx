import { useQuery } from '@tanstack/react-query'
import { AlertDialog } from 'radix-ui'
import { useState } from 'react'
import { profilesQuery, useDeleteFormat, type CustomFormat } from '@/api/films'
import { musicProfilesQuery } from '@/api/music'
import { buttonClass } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { deleteFormatWords } from './formatWords'

/**
 * Delete, for a custom format on Profiles. It asks first and names the
 * profiles that score it: one click used to delete it at once, with no
 * confirm and no undo, even when profiles relied on it (137 W1-15).
 * Custom formats are shared by the films', series' and music profiles, so
 * it reads both lists itself, whichever tab is open; until it has, or when
 * it can't, it says so and won't delete (160 W-4: a music-only format, or
 * any format on the Music tab, read as "scored by no profile").
 */
export function DeleteFormat({ format }: { format: CustomFormat }) {
  const del = useDeleteFormat()
  const [open, setOpen] = useState(false)
  const films = useQuery({ ...profilesQuery, enabled: open })
  const music = useQuery({ ...musicProfilesQuery, enabled: open })
  const failed = films.isError || music.isError
  const known = films.data !== undefined && music.data !== undefined
  const words = failed
    ? 'StayArrwhile couldn’t check which profiles score it, so it can’t say what deleting it changes. Close this and try again.'
    : known
      ? deleteFormatWords(format, [...films.data, ...music.data])
      : 'Checking which profiles score it…'
  return (
    <AlertDialog.Root
      onOpenChange={(o) => {
        setOpen(o)
        if (!o) del.reset()
      }}
    >
      <AlertDialog.Trigger className={buttonClass('quiet', 'sm')} aria-label={`Delete ${format.name}`}>
        Delete
      </AlertDialog.Trigger>
      <AlertDialog.Portal>
        <AlertDialog.Overlay className="fixed inset-0 z-40 bg-overlay" />
        <AlertDialog.Content className="fixed left-1/2 top-1/2 z-50 flex w-[min(480px,92vw)] -translate-x-1/2 -translate-y-1/2 flex-col gap-4 rounded-sheet border border-line-strong bg-raised p-6">
          <AlertDialog.Title className="t-section m-0">Delete {format.name}?</AlertDialog.Title>
          <AlertDialog.Description className="t-body m-0 text-text-2" aria-live="polite">
            {words}
          </AlertDialog.Description>
          <InlineProblem error={del.error} />
          <div className="flex flex-wrap justify-end gap-2.5">
            <AlertDialog.Cancel className={buttonClass('secondary', 'md', 'rounded-control')}>
              Keep it
            </AlertDialog.Cancel>
            <AlertDialog.Action
              className={buttonClass('danger', 'md', 'rounded-control')}
              disabled={!known || failed}
              aria-busy={del.isPending || undefined}
              onClick={(e) => {
                e.preventDefault()
                if (known && !failed && !del.isPending) del.mutate(format.id)
              }}
            >
              {del.isPending ? 'Deleting…' : `Delete ${format.name}`}
            </AlertDialog.Action>
          </div>
        </AlertDialog.Content>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  )
}
