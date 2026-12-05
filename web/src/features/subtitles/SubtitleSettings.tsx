import { useQuery } from '@tanstack/react-query'
import { Dialog } from 'radix-ui'
import { useState } from 'react'
import { ApiError } from '@/api/client'
import {
  subtitleProfilesQuery,
  subtitleSettingsQuery,
  useAssignSubtitles,
  useDeleteSubtitleProfile,
  useSaveSubtitleProfile,
  useSaveSubtitleSettings,
  type SubtitleProfile,
  type SubtitleProfileInput,
  type SubtitleSettings,
} from '@/api/subtitles'
import { Button, SelectField, StatusText, SwitchRow, TextField } from '@/components/primitives'
import { SettingsGroup } from '@/components/v2'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { useReturnFocus } from '@/lib/useReturnFocus'

const forcedWords: Record<string, string> = {
  no: 'Full subtitles only',
  also: 'Full and forced (foreign parts)',
  only: 'Forced (foreign parts) only',
  foreign: 'Only what I can’t understand',
}
/** What a choice does, said under the field (item 115). */
const forcedHelp: Record<string, string> = {
  foreign:
    'A film or episode spoken in one of these languages gets its forced parts only, or none if it has no foreign parts; one spoken in another language gets full subtitles. The file’s audio decides, or TMDB’s original language when the file says nothing.',
  only: 'Forced parts only, whatever language the film is in: a film in another language gets nothing.',
}
const hiWords: Record<string, string> = {
  avoid: 'Avoid hearing-impaired',
  prefer: 'Prefer hearing-impaired',
  only: 'Hearing-impaired only',
}

/** Settings · Media management · Subtitles: when to search, the sync, and the tools found. */
export function SubtitleOptions() {
  const q = useQuery(subtitleSettingsQuery)
  const profiles = useQuery(subtitleProfilesQuery)
  const save = useSaveSubtitleSettings()
  const [draft, setDraft] = useState<SubtitleSettings | null>(null)
  const s = draft ?? q.data
  if (q.error) return <ErrorPanel error={q.error} onRetry={() => void q.refetch()} />
  if (!s) return null
  const edit = (patch: Partial<SubtitleSettings>) => setDraft({ ...s, ...patch })
  const t = s.tools
  return (
    <SettingsGroup
      id="subtitles"
      title="Subtitles"
      help="Which subtitles are fetched by default, how they are synced to the audio, and the tools that do it. This group saves on its own."
    >
      <span className="flex flex-wrap gap-x-4 gap-y-1">
        <StatusText tone={t.ffprobe ? 'ok' : 'warn'}>{t.ffprobe || t.ffprobeError}</StatusText>
        <StatusText tone={t.sync ? 'ok' : 'warn'}>{t.sync || t.syncError}</StatusText>
      </span>
      <div className="flex flex-col gap-1">
        <div className="grid gap-4 pb-3 sm:grid-cols-2">
          <SelectField
            label="Default subtitle profile"
            help="Used by quality profiles that don't name their own (Profiles)."
            value={String(s.defaultProfileId)}
            onChange={(e) => edit({ defaultProfileId: Number(e.target.value) })}
            options={[
              { value: '0', label: 'No subtitles' },
              ...(profiles.data?.profiles ?? []).map((p) => ({ value: String(p.id), label: p.name })),
            ]}
          />
          <SelectField
            label="Look for better matches"
            help="Downloads that weren't an exact file match are searched again for this long."
            value={String(s.upgradeDays)}
            onChange={(e) => edit({ upgradeDays: Number(e.target.value) })}
            options={[0, 3, 7, 14, 30].map((d) => ({
              value: String(d),
              label: d === 0 ? 'Never' : `${d} days after download`,
            }))}
          />
        </div>
        <SwitchRow
          title="Search on import"
          help="Look for wanted subtitles as soon as a film or episode is imported."
          checked={s.searchOnImport}
          onCheckedChange={(v) => edit({ searchOnImport: v })}
        />
        <SwitchRow
          title="Count subtitles inside the file"
          help="Embedded tracks (seen by ffprobe) satisfy the profile, so nothing is downloaded for them."
          checked={s.embedded}
          onCheckedChange={(v) => edit({ embedded: v })}
        />
        <SwitchRow
          title="Sync to the audio after download"
          help="Runs alass on every downloaded subtitle. If it fails, the unsynced file is kept and shows in Needs you."
          checked={s.sync}
          onCheckedChange={(v) => edit({ sync: v })}
        />
        <SwitchRow
          title="Offset check"
          help={`Treat a sync that moves the subtitle by more than ${s.maxOffsetS} s as failed (the unsynced file is kept).`}
          checked={s.offsetCheck}
          disabled={!s.sync}
          onCheckedChange={(v) => edit({ offsetCheck: v })}
        />
        {s.offsetCheck && s.sync ? (
          <div className="max-w-[260px] pt-2">
            <TextField
              label="Largest offset (seconds)"
              type="number"
              min={1}
              max={3600}
              mono
              value={String(s.maxOffsetS)}
              onChange={(e) => edit({ maxOffsetS: Number(e.target.value) || 1 })}
            />
          </div>
        ) : null}
        <div className="flex flex-wrap gap-2 pt-3">
          <Button
            variant="primary"
            disabled={!draft}
            busy={save.isPending}
            onClick={() =>
              draft &&
              save.mutate(
                {
                  defaultProfileId: draft.defaultProfileId,
                  searchOnImport: draft.searchOnImport,
                  sync: draft.sync,
                  offsetCheck: draft.offsetCheck,
                  maxOffsetS: draft.maxOffsetS,
                  upgradeDays: draft.upgradeDays,
                  embedded: draft.embedded,
                },
                { onSuccess: () => setDraft(null) },
              )
            }
          >
            Save subtitle settings
          </Button>
          {draft ? (
            <Button variant="secondary" onClick={() => setDraft(null)}>
              Discard
            </Button>
          ) : null}
        </div>
        <InlineProblem error={save.error} />
      </div>
    </SettingsGroup>
  )
}

/** Profiles · Subtitle profiles, and which quality profile uses which. */
export function SubtitleProfilesSection() {
  const q = useQuery(subtitleProfilesQuery)
  const assign = useAssignSubtitles()
  const del = useDeleteSubtitleProfile()
  const [editing, setEditing] = useState<SubtitleProfile | 'new' | null>(null)
  const data = q.data
  const name = (id: number) => data?.profiles.find((p) => p.id === id)?.name ?? '—'
  const langName = (c: string) => data?.languages.find((l) => l.code === c)?.name ?? c
  return (
    <section aria-labelledby="subprof-h" className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <h2 id="subprof-h" className="t-section m-0">
          Subtitle profiles{' '}
          <span className="t-small font-sans font-normal">
            languages, forced and hearing-impaired · scored hash &gt; release group &gt; source/resolution
            &gt; title
          </span>
        </h2>
        <Button variant="secondary" onClick={() => setEditing('new')}>
          New subtitle profile
        </Button>
      </div>
      {q.error ? <ErrorPanel error={q.error} onRetry={() => void q.refetch()} /> : null}
      <div className="grid gap-6 lg:grid-cols-2">
        <div className="flex flex-col gap-2 rounded-card border border-line bg-panel p-4">
          <h3 className="m-0 text-[15px] font-semibold">Profiles</h3>
          {data && data.profiles.length === 0 ? (
            <p className="m-0 text-sm text-text-2">No subtitle profiles: nothing is fetched.</p>
          ) : null}
          <ul className="m-0 flex list-none flex-col p-0">
            {data?.profiles.map((p) => (
              <li
                key={p.id}
                className="flex flex-wrap items-center gap-3 border-t border-line py-2.5 first:border-t-0"
              >
                <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="font-semibold">
                    {p.name}
                    {data.defaultProfileId === p.id ? (
                      <span className="t-small ml-2 text-brass">◆ default</span>
                    ) : null}
                  </span>
                  <span className="font-mono text-xs text-text-2">
                    {p.languages.map(langName).join(', ')} · {forcedWords[p.forced]} ·{' '}
                    {hiWords[p.hearingImpaired]} · min score {p.minScore}
                  </span>
                </span>
                <Button variant="quiet" size="sm" aria-label={`Edit ${p.name}`} onClick={() => setEditing(p)}>
                  Edit
                </Button>
                <Button
                  variant="quiet"
                  size="sm"
                  aria-label={`Delete ${p.name}`}
                  busy={del.isPending && del.variables === p.id}
                  onClick={() => del.mutate(p.id)}
                >
                  Delete
                </Button>
              </li>
            ))}
          </ul>
          <InlineProblem error={del.error} />
        </div>
        <div className="flex flex-col gap-2 rounded-card border border-line bg-panel p-4">
          <h3 className="m-0 text-[15px] font-semibold">Per quality profile</h3>
          <p className="m-0 text-[13px] text-text-2">
            A film or series can also choose its own under Edit. Default: {name(data?.defaultProfileId ?? 0)}.
          </p>
          <ul className="m-0 flex list-none flex-col p-0">
            {data?.qualityProfiles.map((qp) => (
              <li key={qp.id} className="border-t border-line py-2 first:border-t-0">
                <SelectField
                  label={qp.name}
                  value={qp.mode === 'profile' ? String(qp.profileId) : qp.mode}
                  onChange={(e) => {
                    const v = e.target.value
                    assign.mutate(
                      v === 'inherit' || v === 'none'
                        ? { targetKind: 'quality_profile', targetId: qp.id, mode: v }
                        : {
                            targetKind: 'quality_profile',
                            targetId: qp.id,
                            mode: 'profile',
                            profileId: Number(v),
                          },
                    )
                  }}
                  options={[
                    { value: 'inherit', label: `The default (${name(data.defaultProfileId)})` },
                    { value: 'none', label: 'No subtitles' },
                    ...data.profiles.map((p) => ({ value: String(p.id), label: p.name })),
                  ]}
                />
              </li>
            ))}
          </ul>
          <InlineProblem error={assign.error} />
        </div>
      </div>
      {editing && data ? (
        <SubtitleProfileEditor
          profile={editing === 'new' ? null : editing}
          languages={data.languages}
          onClose={() => setEditing(null)}
        />
      ) : null}
    </section>
  )
}

export function SubtitleProfileEditor({
  profile,
  languages,
  onClose,
}: {
  profile: SubtitleProfile | null
  languages: { code: string; name: string }[]
  onClose: () => void
}) {
  const returnFocus = useReturnFocus()
  const save = useSaveSubtitleProfile()
  const [p, setP] = useState<SubtitleProfileInput>(
    profile
      ? {
          name: profile.name,
          languages: profile.languages,
          forced: profile.forced,
          hearingImpaired: profile.hearingImpaired,
          minScore: profile.minScore,
        }
      : { name: '', languages: ['en'], forced: 'no', hearingImpaired: 'avoid', minScore: 40 },
  )
  const [add, setAdd] = useState('cy')
  // The languages not in the profile yet; the box shows the one picked, or
  // the first of them when the picked one has just been added (137 W1-18:
  // it showed one language while holding another, and Add stayed off).
  const remaining = languages.filter((l) => !p.languages.includes(l.code))
  const choice = remaining.find((l) => l.code === add)?.code ?? remaining[0]?.code ?? ''
  const move = (i: number, d: number) => {
    const l = [...p.languages]
    const [x] = l.splice(i, 1)
    if (x === undefined) return
    l.splice(i + d, 0, x)
    setP({ ...p, languages: l })
  }
  const name = (c: string) => languages.find((l) => l.code === c)?.name ?? c
  const nameErr = save.error instanceof ApiError ? save.error.field('name') : undefined
  return (
    <Dialog.Root open onOpenChange={(o) => !o && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content
          onCloseAutoFocus={returnFocus}
          className="fixed left-1/2 top-[max(8vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[84vh] w-[min(560px,94vw)] -translate-x-1/2 flex-col gap-3 overflow-y-auto rounded-card border border-line-strong bg-raised p-6 outline-none"
        >
          <Dialog.Title className="t-section m-0">
            {profile ? `Edit ${profile.name}` : 'New subtitle profile'}
          </Dialog.Title>
          <Dialog.Description className="m-0 text-sm text-text-2">
            The languages in order, whether to fetch forced (foreign-parts) subtitles, how to treat
            hearing-impaired ones, and the lowest score worth downloading.
          </Dialog.Description>
          <TextField
            label="Name"
            value={p.name}
            error={nameErr}
            onChange={(e) => setP({ ...p, name: e.target.value })}
          />
          <div role="group" aria-label="Languages" className="flex flex-col gap-1.5">
            <span className="text-sm font-semibold">Languages</span>
            <ol className="m-0 flex list-none flex-col gap-1 p-0">
              {p.languages.map((c, i) => (
                <li key={c} className="flex items-center gap-2 rounded-md border border-line px-3 py-1">
                  <span className="flex-1 text-sm">
                    {name(c)} <span className="font-mono text-xs text-text-2">{c}</span>
                  </span>
                  <Button
                    size="sm"
                    variant="quiet"
                    aria-disabled={i === 0 || undefined}
                    aria-label={`Move ${name(c)} up`}
                    onClick={() => i > 0 && move(i, -1)}
                  >
                    ↑
                  </Button>
                  <Button
                    size="sm"
                    variant="quiet"
                    aria-disabled={i === p.languages.length - 1 || undefined}
                    aria-label={`Move ${name(c)} down`}
                    onClick={() => i < p.languages.length - 1 && move(i, 1)}
                  >
                    ↓
                  </Button>
                  <Button
                    size="sm"
                    variant="quiet"
                    disabled={p.languages.length === 1}
                    aria-label={`Remove ${name(c)}`}
                    onClick={() => setP({ ...p, languages: p.languages.filter((x) => x !== c) })}
                  >
                    Remove
                  </Button>
                </li>
              ))}
            </ol>
            <div className="flex items-end gap-2">
              <div className="flex-1">
                <SelectField
                  label="Add a language"
                  value={choice}
                  onChange={(e) => setAdd(e.target.value)}
                  options={remaining.map((l) => ({ value: l.code, label: l.name }))}
                />
              </div>
              <Button
                variant="secondary"
                disabled={!choice}
                onClick={() => setP({ ...p, languages: [...p.languages, choice] })}
              >
                Add
              </Button>
            </div>
          </div>
          <SelectField
            label="Forced subtitles"
            help={forcedHelp[p.forced]}
            value={p.forced}
            onChange={(e) => setP({ ...p, forced: e.target.value as SubtitleProfileInput['forced'] })}
            options={Object.entries(forcedWords).map(([value, label]) => ({ value, label }))}
          />
          <SelectField
            label="Hearing-impaired"
            value={p.hearingImpaired}
            onChange={(e) =>
              setP({ ...p, hearingImpaired: e.target.value as SubtitleProfileInput['hearingImpaired'] })
            }
            options={Object.entries(hiWords).map(([value, label]) => ({ value, label }))}
          />
          <TextField
            label="Minimum score (0–100)"
            help="An exact file (hash) match scores 100; release group 45, source 15, resolution 15, title 10."
            type="number"
            min={0}
            max={100}
            mono
            value={String(p.minScore)}
            onChange={(e) =>
              setP({ ...p, minScore: Math.max(0, Math.min(100, Number(e.target.value) || 0)) })
            }
          />
          <InlineProblem error={save.error} />
          <div className="flex flex-wrap justify-end gap-2">
            <Dialog.Close asChild>
              <Button variant="secondary">Cancel</Button>
            </Dialog.Close>
            <Button
              variant="primary"
              busy={save.isPending}
              onClick={() => save.mutate({ id: profile?.id, body: p }, { onSuccess: onClose })}
            >
              Save profile
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
