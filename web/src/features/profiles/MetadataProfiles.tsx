import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { Schemas } from '@/api/client'
import {
  metadataProfilesQuery,
  useDeleteMetadataProfile,
  useSaveMetadataProfile,
  type MetadataProfile,
} from '@/api/music'
import { Button, Panel, Switch, TextField } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { DividedGrid } from '@/components/v2'

type ReleaseType = Schemas['MetadataProfileInput']['types'][number]

const types: Array<{ value: ReleaseType; label: string; help: string }> = [
  { value: 'album', label: 'Albums', help: 'Studio albums' },
  { value: 'ep', label: 'EPs', help: 'Extended plays' },
  { value: 'single', label: 'Singles', help: 'Singles and their B-sides' },
  { value: 'live', label: 'Live', help: 'Live albums and recordings' },
  { value: 'compilation', label: 'Compilations', help: 'Best-ofs and collections' },
  { value: 'other', label: 'Other', help: 'Soundtracks, remixes, demos, DJ mixes, spoken word' },
]

/** Metadata profiles (phase 8): which release types an artist's albums
 * include. "Albums + EPs" is the default for new artists. */
export function MetadataProfilesSection() {
  const { data } = useQuery(metadataProfilesQuery)
  const [editing, setEditing] = useState<MetadataProfile | null>(null)
  const del = useDeleteMetadataProfile()
  return (
    <Panel aria-labelledby="mp-h" className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 id="mp-h" className="t-section m-0">
          Metadata profiles{' '}
          <span className="t-small font-sans font-normal">which release types become albums</span>
        </h2>
        <Button
          variant="secondary"
          size="sm"
          onClick={() => setEditing({ id: 0, name: '', types: ['album'], artistCount: 0, default: false })}
        >
          New metadata profile
        </Button>
      </div>
      <DividedGrid as="ul" rounded="md">
        {(data ?? []).map((m) => (
          <li key={m.id} className="flex flex-wrap items-center gap-3 bg-panel px-3 py-2">
            <span className="flex min-w-0 flex-1 flex-col">
              <span className="font-semibold">
                {m.default ? (
                  <span className="text-brass">
                    <span aria-hidden="true">◆ </span>
                    <span className="sr-only">Default: </span>
                  </span>
                ) : null}
                {m.name}
              </span>
              <span className="font-mono text-xs text-text-2">
                {m.types.map((t) => types.find((x) => x.value === t)?.label ?? t).join(' · ')} ·{' '}
                {m.artistCount} artists
              </span>
            </span>
            <Button variant="quiet" size="sm" aria-label={`Edit ${m.name}`} onClick={() => setEditing(m)}>
              Edit
            </Button>
            <Button
              variant="quiet"
              size="sm"
              aria-label={`Delete ${m.name}`}
              disabled={m.artistCount > 0 || m.default}
              onClick={() => del.mutate(m.id)}
            >
              Delete
            </Button>
          </li>
        ))}
      </DividedGrid>
      <InlineProblem error={del.error} />
      {editing ? <MetadataEditor key={editing.id} profile={editing} onDone={() => setEditing(null)} /> : null}
    </Panel>
  )
}

function MetadataEditor({ profile, onDone }: { profile: MetadataProfile; onDone: () => void }) {
  const [name, setName] = useState(profile.name)
  const [on, setOn] = useState<Set<ReleaseType>>(new Set(profile.types as ReleaseType[]))
  const save = useSaveMetadataProfile()
  return (
    <div className="flex flex-col gap-3 rounded-md border border-brass bg-bg p-4">
      <TextField label="Name" value={name} onChange={(e) => setName(e.target.value)} />
      <div className="grid grid-cols-[repeat(auto-fill,minmax(220px,1fr))] gap-3">
        {types.map((t) => (
          <span
            key={t.value}
            className="flex items-center justify-between gap-3 rounded-md border border-line px-3 py-2"
          >
            <span className="flex flex-col">
              <span id={`mt-${t.value}`} className="text-sm font-semibold">
                {t.label}
              </span>
              <span className="text-xs text-text-2">{t.help}</span>
            </span>
            <Switch
              labelledBy={`mt-${t.value}`}
              checked={on.has(t.value)}
              onCheckedChange={(v) =>
                setOn((s) => {
                  const n = new Set(s)
                  if (v) n.add(t.value)
                  else n.delete(t.value)
                  return n
                })
              }
            />
          </span>
        ))}
      </div>
      <InlineProblem error={save.error} />
      <div className="flex flex-wrap gap-2">
        <Button
          variant="primary"
          busy={save.isPending}
          onClick={() =>
            save.mutate(
              {
                id: profile.id || undefined,
                name,
                types: types.filter((t) => on.has(t.value)).map((t) => t.value),
              },
              { onSuccess: onDone },
            )
          }
        >
          Save metadata profile
        </Button>
        <Button variant="secondary" onClick={onDone}>
          Cancel
        </Button>
      </div>
    </div>
  )
}
