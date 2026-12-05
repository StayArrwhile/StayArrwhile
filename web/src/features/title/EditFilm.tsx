import { useNavigate } from '@tanstack/react-router'
import { Dialog } from 'radix-ui'
import { useMemo, useState } from 'react'
import { useDeleteFilm, useUpdateFilm, type FilmDetail } from '@/api/films'
import { Button, SelectField, SwitchRow, TextField } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { SubtitleProfileSelect } from '@/features/subtitles/SubtitleProfileSelect'
import { movedTo } from '@/features/library/bulkWords'
import { RootFolderField } from './RootFolderField'

/** Edit a film's settings (a dialog from More · Edit), with Remove from library. */
export function EditFilm({
  film,
  open,
  onOpenChange,
  profiles,
}: {
  film: FilmDetail
  open: boolean
  onOpenChange: (o: boolean) => void
  profiles: Array<{ id: number; name: string }>
}) {
  const update = useUpdateFilm(film.id)
  const del = useDeleteFilm()
  const navigate = useNavigate()
  const [monitored, setMonitored] = useState(film.monitored)
  const [profileId, setProfileId] = useState(String(film.profileId))
  const [avail, setAvail] = useState(film.minimumAvailability)
  const [edition, setEdition] = useState(film.wantedEdition)
  const current = film.rootFolderId ?? 0
  // 0 until the owner picks: a move finishing while this is open changes
  // `current`, and the folder it started from must not become the pick (160 W-3).
  const [rootFolderId, setRootFolderId] = useState(0)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [deleteFiles, setDeleteFiles] = useState(false)
  const profileOptions = useMemo(
    () => profiles.map((p) => ({ value: String(p.id), label: p.name })),
    [profiles],
  )
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content className="fixed left-1/2 top-[max(8vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[84vh] w-[min(560px,94vw)] -translate-x-1/2 flex-col gap-4 overflow-y-auto rounded-md border border-line-strong bg-panel p-6 outline-none">
          <Dialog.Title className="type-display m-0 text-2xl">Edit {film.title}</Dialog.Title>
          <Dialog.Description className="m-0 text-sm text-text-2">
            Changes apply to the next search. Another root folder moves its files there.
          </Dialog.Description>
          <SwitchRow
            title="Monitored"
            help="Search for this film and upgrade it until the cutoff is met."
            checked={monitored}
            onCheckedChange={setMonitored}
          />
          <SelectField
            label="Quality profile"
            value={profileId}
            onChange={(e) => setProfileId(e.target.value)}
            options={profileOptions}
          />
          <SubtitleProfileSelect kind="film" id={film.id} />
          <SelectField
            label="Minimum availability"
            help="Searches start once the film counts as released this way."
            value={avail}
            onChange={(e) => setAvail(e.target.value)}
            options={[
              { value: 'announced', label: 'Announced' },
              { value: 'inCinemas', label: 'In cinemas' },
              { value: 'released', label: 'Released (digital or disc)' },
            ]}
          />
          <TextField
            label="Wanted edition"
            help="Leave empty for any edition, or e.g. Director's Cut."
            value={edition}
            onChange={(e) => setEdition(e.target.value)}
          />
          <RootFolderField
            kind="film"
            id={film.id}
            current={current}
            movingTo={film.movingTo}
            value={rootFolderId}
            onChange={setRootFolderId}
          />
          <InlineProblem error={update.error ?? del.error} />
          <div className="flex flex-wrap justify-between gap-3 pt-2">
            {confirmDelete ? (
              <div className="flex flex-col gap-2 rounded-md border border-error-edge p-3">
                <span className="text-sm">Remove {film.title} from the library?</span>
                <SwitchRow
                  title="Also move its files to the recycle bin"
                  checked={deleteFiles}
                  onCheckedChange={setDeleteFiles}
                />
                <div className="flex gap-2">
                  <Button
                    variant="danger"
                    busy={del.isPending}
                    onClick={() =>
                      del.mutate(
                        { id: film.id, deleteFiles },
                        { onSuccess: () => void navigate({ to: '/films' }) },
                      )
                    }
                  >
                    Remove film
                  </Button>
                  <Button variant="quiet" onClick={() => setConfirmDelete(false)}>
                    Keep it
                  </Button>
                </div>
              </div>
            ) : (
              <Button variant="quiet" onClick={() => setConfirmDelete(true)}>
                Remove from library…
              </Button>
            )}
            <div className="flex gap-2">
              <Dialog.Close asChild>
                <Button variant="secondary">Cancel</Button>
              </Dialog.Close>
              <Button
                variant="primary"
                busy={update.isPending}
                onClick={() =>
                  update.mutate(
                    {
                      monitored,
                      profileId: Number(profileId),
                      minimumAvailability: avail as 'announced' | 'inCinemas' | 'released',
                      wantedEdition: edition,
                      ...movedTo(rootFolderId, current, film.movingTo),
                    },
                    { onSuccess: () => onOpenChange(false) },
                  )
                }
              >
                Save
              </Button>
            </div>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
