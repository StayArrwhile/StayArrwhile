import { useQuery } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import type { BulkKind, BulkResult } from '@/api/bulk'
import type { Schemas } from '@/api/client'
import { profilesQuery } from '@/api/films'
import { musicProfilesQuery } from '@/api/music'
import { profileUsageQuery, useDeleteProfile, useMoveAndDeleteProfile } from '@/api/profileUse'
import { Button } from '@/components/primitives'
import { SelectBox, Sheet } from '@/components/v2'
import { BulkDialog, UndoToast } from '@/features/library/BulkSelect'
import { InlineProblem } from '@/features/shell/ErrorPanel'

type Profile = Schemas['Profile'] & { seriesCount?: number }

/**
 * A profile's tools (v0.4.1): Move titles… (F29: every film, series or
 * artist on it to another profile, through the same confirm, with Undo)
 * and Delete… (item 95: what holds it, in words, and Move them to… first).
 */
export function ProfileTools({ profile, music }: { profile: Profile; music: boolean }) {
  const [moving, setMoving] = useState<BulkKind | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [done, setDone] = useState<BulkResult | null>(null)
  const [notice, setNotice] = useState('')
  const films = profile.filmCount ?? 0
  const series = profile.seriesCount ?? 0
  const artists = profile.artistCount ?? 0
  return (
    <div className="flex flex-wrap items-center gap-2.5">
      {music ? (
        artists > 0 ? (
          <Button variant="secondary" size="sm" onClick={() => setMoving('artist')}>
            Move its {artists === 1 ? 'artist' : `${artists} artists`}…
          </Button>
        ) : null
      ) : (
        <>
          {films > 0 ? (
            <Button variant="secondary" size="sm" onClick={() => setMoving('film')}>
              Move its {films === 1 ? 'film' : `${films} films`}…
            </Button>
          ) : null}
          {series > 0 ? (
            <Button variant="secondary" size="sm" onClick={() => setMoving('series')}>
              Move its series ({series})…
            </Button>
          ) : null}
        </>
      )}
      <Button variant="quiet" size="sm" onClick={() => setDeleting(true)}>
        Delete…<span className="sr-only"> {profile.name}</span>
      </Button>
      <p role="status" className="t-small m-0">
        {notice}
      </p>
      {moving ? (
        <BulkDialog
          kind={moving}
          action="profile"
          target={{ filter: { profileId: profile.id } }}
          onClose={() => setMoving(null)}
          onDone={(r) => {
            setMoving(null)
            setDone(r)
          }}
        />
      ) : null}
      {deleting ? (
        <DeleteProfile
          profile={profile}
          music={music}
          onClose={() => setDeleting(false)}
          onDeleted={(words) => {
            setDeleting(false)
            setNotice(words)
          }}
        />
      ) : null}
      {done ? <UndoToast key={done.jobId} result={done} onClose={() => setDone(null)} /> : null}
    </div>
  )
}

/** Delete…: says what holds the profile; an unused one goes, one in use moves its titles first. */
function DeleteProfile({
  profile,
  music,
  onClose,
  onDeleted,
}: {
  profile: Profile
  music: boolean
  onClose: () => void
  onDeleted: (words: string) => void
}) {
  const use = useQuery(profileUsageQuery(profile.id))
  const { data: video } = useQuery({ ...profilesQuery, enabled: !music })
  const { data: musicList } = useQuery({ ...musicProfilesQuery, enabled: music })
  const others = ((music ? musicList : video) ?? []).filter((p) => p.id !== profile.id)
  const [to, setTo] = useState(0)
  const del = useDeleteProfile()
  const move = useMoveAndDeleteProfile()
  const cancel = useRef<HTMLButtonElement>(null)
  const u = use.data
  const toName = others.find((p) => p.id === to)?.name ?? ''
  return (
    <Sheet
      open
      onOpenChange={(o) => !o && onClose()}
      title={`Delete ${profile.name}`}
      from="center"
      narrow
      initialFocus={cancel}
      footer={
        <div className="flex flex-wrap justify-end gap-2.5">
          <Button ref={cancel} variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          {u && !u.last ? (
            u.inUse ? (
              <Button
                variant="danger"
                disabled={!to}
                busy={move.isPending}
                onClick={() =>
                  move.mutate(
                    { id: profile.id, toId: to },
                    {
                      onSuccess: () =>
                        onDeleted(`Moved everything to ${toName} and deleted ${profile.name}.`),
                    },
                  )
                }
              >
                {to ? `Move them to ${toName} and delete` : 'Pick a profile first'}
              </Button>
            ) : (
              <Button
                variant="danger"
                busy={del.isPending}
                onClick={() =>
                  del.mutate(profile.id, { onSuccess: () => onDeleted(`Deleted ${profile.name}.`) })
                }
              >
                Delete {profile.name}
              </Button>
            )
          ) : null}
        </div>
      }
    >
      <div aria-live="polite" className="flex flex-col gap-3">
        {use.isPending ? <p className="t-small m-0">Looking at what uses it…</p> : null}
        {u?.last ? (
          <p className="m-0 text-[15px] leading-normal">
            It's the only {music ? 'music' : 'film and series'} profile left, and new titles need one. Add
            another profile first.
          </p>
        ) : u?.inUse ? (
          <>
            <p className="m-0 text-[15px] leading-normal">{u.words}.</p>
            <p className="m-0 text-[15px] leading-normal text-text-2">
              Move them to another profile first: the titles (each gets a History line), open requests, the
              people allowed it, who keep their place, and the defaults. Then {profile.name} is deleted.
            </p>
            <SelectBox
              label="Move them to"
              value={to ? String(to) : ''}
              onChange={(e) => setTo(Number(e.target.value))}
              options={[
                { value: '', label: 'Pick a profile' },
                ...others.map((p) => ({ value: String(p.id), label: p.name })),
              ]}
            />
          </>
        ) : u ? (
          <p className="m-0 text-[15px] leading-normal">
            Nothing uses {profile.name}. Deleting it can't be undone.
          </p>
        ) : null}
        <InlineProblem error={use.error ?? del.error ?? move.error} />
      </div>
    </Sheet>
  )
}
