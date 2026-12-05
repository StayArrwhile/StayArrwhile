import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Dialog } from 'radix-ui'
import { useState, type FormEvent } from 'react'
import { rootFoldersQuery } from '@/api/films'
import {
  lookupArtistsQuery,
  metadataProfilesQuery,
  musicProfilesQuery,
  useAddArtist,
  type ArtistLookup,
} from '@/api/music'
import { Button, cx, SelectField, Switch, TextField } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { formatBytes } from '@/lib/format'

const monitorLabel: Record<string, string> = {
  all: 'Every album the metadata profile includes',
  future: 'Only albums released from now on',
  missing: 'Albums without files',
  none: 'Nothing for now',
}

/** Find an artist on MusicBrainz and add them: profile, metadata profile,
 * folder, which albums to monitor and whether to search now. MusicBrainz
 * is asked only when you press Search (it takes one request a second). */
export function AddArtistDialog({
  open,
  onOpenChange,
  initialTerm = '',
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  initialTerm?: string
}) {
  const [term, setTerm] = useState(initialTerm)
  const [asked, setAsked] = useState(initialTerm.trim())
  const [pick, setPick] = useState<ArtistLookup | null>(null)
  const lookup = useQuery({ ...lookupArtistsQuery(asked), enabled: open && asked.length > 0 })
  const navigate = useNavigate()
  // Opening an artist page closes the dialog (it is modal: the page behind it is hidden).
  const openArtist = (id: number) => {
    onOpenChange(false)
    setPick(null)
    void navigate({ to: `/music/${id}` })
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setAsked(term.trim())
    setPick(null)
  }
  return (
    <Dialog.Root
      open={open}
      onOpenChange={(o) => {
        onOpenChange(o)
        if (!o) setPick(null)
      }}
    >
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content className="fixed left-1/2 top-[max(6vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[88vh] w-[min(720px,94vw)] -translate-x-1/2 flex-col gap-4 overflow-y-auto rounded-md border border-line-strong bg-panel p-6 outline-none">
          <Dialog.Title className="t-section m-0">Add an artist</Dialog.Title>
          <Dialog.Description className="m-0 text-sm text-text-2">
            Artists come from MusicBrainz, covers from the Cover Art Archive. MusicBrainz takes one request a
            second, so track lists can take a few seconds to arrive.
          </Dialog.Description>
          <form onSubmit={submit} className="flex flex-wrap items-end gap-2.5">
            <TextField
              label="Artist name"
              value={term}
              onChange={(e) => setTerm(e.target.value)}
              placeholder="The Northern Arc"
              fieldClassName="min-w-[220px] flex-1"
            />
            <Button type="submit" variant="primary" busy={lookup.isFetching} disabled={!term.trim()}>
              Search MusicBrainz
            </Button>
          </form>
          <InlineProblem error={lookup.error} />
          {asked && lookup.data ? (
            <ul aria-label="MusicBrainz results" className="m-0 flex list-none flex-col gap-1.5 p-0">
              {lookup.data.length === 0 ? (
                <li className="text-sm text-text-2">MusicBrainz has no artist called “{asked}”.</li>
              ) : null}
              {lookup.data.map((a) => (
                <li key={a.mbid}>
                  <button
                    type="button"
                    aria-pressed={pick?.mbid === a.mbid}
                    onClick={() => (a.artistId ? openArtist(a.artistId) : setPick(a))}
                    className={cx(
                      'flex min-h-11 w-full flex-wrap items-baseline gap-x-3 gap-y-1 rounded-md border px-3 py-2 text-left',
                      pick?.mbid === a.mbid ? 'border-brass bg-panel-active' : 'border-line bg-bg',
                    )}
                  >
                    <span className="font-semibold">{a.name}</span>
                    <span className="font-mono text-xs text-text-2">
                      {[
                        a.type,
                        a.country,
                        a.begin ? `since ${a.begin.slice(0, 4)}` : '',
                        a.disambiguation,
                        a.genres.join(', '),
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </span>
                    {a.artistId ? (
                      <span className="ml-auto font-mono text-xs text-ok">● in library · open</span>
                    ) : null}
                  </button>
                </li>
              ))}
            </ul>
          ) : null}
          {pick ? <AddArtistForm key={pick.mbid} artist={pick} onDone={openArtist} /> : null}
          <div className="flex justify-end">
            <Dialog.Close asChild>
              <Button variant="secondary">Close</Button>
            </Dialog.Close>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

/** The add options for one artist (also the ⌘K preview). */
export function AddArtistForm({ artist, onDone }: { artist: ArtistLookup; onDone: (id: number) => void }) {
  const { data: profiles } = useQuery(musicProfilesQuery)
  const { data: metas } = useQuery(metadataProfilesQuery)
  const { data: roots } = useQuery(rootFoldersQuery)
  const musicRoots = (roots ?? []).filter((r) => r.kind === 'music')
  const [profileId, setProfileId] = useState('')
  const [metaId, setMetaId] = useState('')
  const [rootId, setRootId] = useState('')
  const [monitor, setMonitor] = useState('all')
  const [searchNow, setSearchNow] = useState(true)
  const add = useAddArtist()
  const lossless = profiles?.find((p) => p.name === 'Lossless')
  const effProfile = profileId || String(lossless?.id ?? profiles?.[0]?.id ?? '')
  const effMeta = metaId || String(metas?.find((m) => m.default)?.id ?? metas?.[0]?.id ?? '')
  const effRoot = rootId || String(musicRoots[0]?.id ?? '')
  const typeWords = (types: string[]) =>
    types
      .map(
        (t) =>
          ({
            album: 'albums',
            ep: 'EPs',
            single: 'singles',
            live: 'live',
            compilation: 'compilations',
            other: 'other',
          })[t] ?? t,
      )
      .join(', ')
  return (
    <div className="flex flex-col gap-3 rounded-md border border-line bg-bg p-4">
      <span className="font-mono text-[11px] font-semibold uppercase tracking-[0.06em] text-teal">
        + Not in library
      </span>
      <span className="type-display text-xl leading-tight">{artist.name}</span>
      <SelectField
        label="Quality profile"
        value={effProfile}
        onChange={(e) => setProfileId(e.target.value)}
        options={(profiles ?? []).map((p) => ({ value: String(p.id), label: p.name }))}
      />
      <SelectField
        label="Metadata profile"
        help="Which release types become albums here."
        value={effMeta}
        onChange={(e) => setMetaId(e.target.value)}
        options={(metas ?? []).map((m) => ({
          value: String(m.id),
          label: `${m.name} (${typeWords(m.types)})`,
        }))}
      />
      <SelectField
        label="Folder"
        value={effRoot}
        onChange={(e) => setRootId(e.target.value)}
        options={musicRoots.map((r) => ({
          value: String(r.id),
          label: `${r.path} · ${formatBytes(r.freeBytes)} free`,
        }))}
      />
      <SelectField
        label="Monitor"
        value={monitor}
        onChange={(e) => setMonitor(e.target.value)}
        options={Object.entries(monitorLabel).map(([v, l]) => ({ value: v, label: l }))}
      />
      <span className="flex items-center justify-between gap-3 text-sm">
        <span id="adda-now">Search for missing albums once the track lists are in</span>
        <Switch
          labelledBy="adda-now"
          checked={searchNow}
          disabled={monitor === 'none'}
          onCheckedChange={setSearchNow}
        />
      </span>
      <InlineProblem error={add.error} />
      {musicRoots.length === 0 ? (
        <p className="m-0 text-[13px] text-warn">
          <span aria-hidden="true">▲ </span>Add a music root folder in Files and naming first.
        </p>
      ) : null}
      <Button
        variant="primary"
        busy={add.isPending}
        busyLabel="Adding…"
        disabled={!effProfile || !effRoot || !effMeta}
        onClick={() =>
          add.mutate(
            {
              mbid: artist.mbid,
              // What the search already says: the artist is added at once, and
              // the albums follow from MusicBrainz (field notes item 6).
              name: artist.name,
              sortName: artist.sortName,
              type: artist.type,
              country: artist.country,
              disambiguation: artist.disambiguation,
              profileId: Number(effProfile),
              metadataProfileId: Number(effMeta),
              rootFolderId: Number(effRoot),
              monitored: monitor !== 'none',
              monitor: monitor as 'all' | 'future' | 'missing' | 'none',
              monitorNew: 'all',
              search: monitor !== 'none' && searchNow,
            },
            { onSuccess: (a) => onDone(a.id) },
          )
        }
      >
        {monitor !== 'none' && searchNow ? 'Add and search' : 'Add to library'}
      </Button>
    </div>
  )
}
