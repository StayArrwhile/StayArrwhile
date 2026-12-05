import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Dialog } from 'radix-ui'
import { useState } from 'react'
import {
  metadataProfilesQuery,
  musicProfilesQuery,
  useDeleteArtist,
  useUpdateArtist,
  type ArtistDetail,
} from '@/api/music'
import { Button, SelectField, SwitchRow } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { useFocusFirstInvalid } from '@/features/shell/useFocusFirstInvalid'

/** Edit an artist (field-notes item 16): following, quality and metadata
 * profiles, new albums and discography packs; remove it. Matches Edit for
 * films and series. */
export function EditArtist({
  artist,
  open,
  onOpenChange,
}: {
  artist: ArtistDetail
  open: boolean
  onOpenChange: (o: boolean) => void
}) {
  const update = useUpdateArtist(artist.id)
  const del = useDeleteArtist()
  const navigate = useNavigate()
  const { data: profiles } = useQuery(musicProfilesQuery)
  const { data: metadata } = useQuery(metadataProfilesQuery)
  const [monitored, setMonitored] = useState(artist.monitored)
  const [profileId, setProfileId] = useState(String(artist.profileId))
  const [metadataId, setMetadataId] = useState(String(artist.metadataProfileId))
  const [monitorNew, setMonitorNew] = useState(artist.monitorNew)
  const [discography, setDiscography] = useState(artist.allowDiscography)
  const [confirmDelete, setConfirmDelete] = useState(false)
  useFocusFirstInvalid(update.error)
  const fieldErr = (f: string) =>
    update.error && 'field' in update.error
      ? (update.error as { field: (n: string) => string | undefined }).field(f)
      : undefined
  // Keep the current choice listed while the lists load.
  const profileOptions = profiles?.length
    ? profiles.map((p) => ({ value: String(p.id), label: p.name }))
    : [{ value: String(artist.profileId), label: artist.profileName }]
  const metadataOptions = metadata?.length
    ? metadata.map((m) => ({ value: String(m.id), label: m.name }))
    : [{ value: String(artist.metadataProfileId), label: artist.metadataProfile }]
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content className="fixed left-1/2 top-[max(6vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[88vh] w-[min(620px,94vw)] -translate-x-1/2 flex-col gap-4 overflow-y-auto rounded-md border border-line-strong bg-panel p-6 outline-none">
          <Dialog.Title className="t-section m-0">Edit {artist.name}</Dialog.Title>
          <Dialog.Description className="m-0 text-sm text-text-2">
            Changes apply to the next search. Files already on disk stay where they are.
          </Dialog.Description>
          <SwitchRow
            title="Follow this artist"
            help="Grab followed albums as they’re released and look for the ones that are wanted."
            checked={monitored}
            onCheckedChange={setMonitored}
          />
          <SelectField
            label="Quality profile"
            help="Which formats to grab, and when to upgrade."
            value={profileId}
            onChange={(e) => setProfileId(e.target.value)}
            options={profileOptions}
            error={fieldErr('profileId')}
          />
          <SelectField
            label="Metadata profile"
            help="Which release types count as albums: studio albums, EPs, singles, live…"
            value={metadataId}
            onChange={(e) => setMetadataId(e.target.value)}
            options={metadataOptions}
            error={fieldErr('metadataProfileId')}
          />
          <SelectField
            label="New albums"
            value={monitorNew}
            onChange={(e) => setMonitorNew(e.target.value as typeof monitorNew)}
            options={[
              { value: 'all', label: 'Follow new albums' },
              { value: 'none', label: 'Don’t follow new albums' },
            ]}
            error={fieldErr('monitorNew')}
          />
          <SwitchRow
            title="Allow discography packs"
            help="Accept a release that holds many albums when no single album is found. Off by default: packs are large and often mixed."
            checked={discography}
            onCheckedChange={setDiscography}
          />
          <InlineProblem error={update.error} />
          <div className="flex justify-end gap-2">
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
                    metadataProfileId: Number(metadataId),
                    monitorNew,
                    allowDiscography: discography,
                  },
                  { onSuccess: () => onOpenChange(false) },
                )
              }
            >
              Save
            </Button>
          </div>

          <InlineProblem error={del.error} />
          {confirmDelete ? (
            <div className="flex flex-col gap-2 rounded-md border border-error-edge p-3">
              <span className="text-sm">Remove {artist.name} from the library? Its files stay on disk.</span>
              <div className="flex gap-2">
                <Button
                  variant="danger"
                  busy={del.isPending}
                  onClick={() => del.mutate(artist.id, { onSuccess: () => void navigate({ to: '/music' }) })}
                >
                  Remove artist
                </Button>
                <Button variant="quiet" onClick={() => setConfirmDelete(false)}>
                  Keep it
                </Button>
              </div>
            </div>
          ) : (
            <Button variant="quiet" className="self-start" onClick={() => setConfirmDelete(true)}>
              Remove from library…
            </Button>
          )}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
