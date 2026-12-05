import { useMutation, useQuery } from '@tanstack/react-query'
import { SubtitleProfilesSection } from '@/features/subtitles/SubtitleSettings'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useEffect, useMemo, useState } from 'react'
import { api, unwrap, type Schemas } from '@/api/client'
import {
  formatsQuery,
  profileDefaultsQuery,
  profilesQuery,
  qualitiesQuery,
  useSaveProfile,
  useSaveProfileDefaults,
  type CustomFormat,
  type Profile,
} from '@/api/films'
import { Button, cx, Dial, SelectField, Switch, TextField } from '@/components/primitives'
import {
  OnThisPageLayout,
  Page,
  PageHead,
  Pill,
  SegmentedControl,
  Skeleton,
  DividedGrid,
} from '@/components/v2'
import { PageIcon } from '@/features/shell/pageIcons'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { DeleteFormat } from './DeleteFormat'
import { FallbackSection } from './FallbackSection'
import { FormatEditor, ImportFormats } from './FormatEditor'
import { musicProfilesQuery, musicQualitiesQuery } from '@/api/music'
import { MetadataProfilesSection } from './MetadataProfiles'
import { ProfileTools } from './ProfileTools'
import { BulkDialog, UndoToast } from '@/features/library/BulkSelect'
import type { BulkKind, BulkResult } from '@/api/bulk'

/** The page's search: a profile to open, and films or music. */
type ProfilesSearch = { id?: number; kind?: 'music' }

type Item = Schemas['ProfileItem']

const samples = [
  { label: 'UHD remux', title: 'Northlight.2024.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR' },
  { label: 'WEB 2160p', title: 'Northlight.2024.2160p.AMZN.WEB-DL.DDP5.1.Atmos.DV.HDR.H.265-FLUX' },
  { label: 'Bluray 1080p', title: 'Glass.Harbour.2025.1080p.BluRay.x264-SPARKS' },
  { label: 'German', title: 'Northlight.2024.German.DL.2160p.UHD.BluRay.x265-WeTeam' },
]

// Phase 8: music profiles preview album names.
const musicSamples = [
  { label: 'FLAC 24/96 WEB', title: 'The Northern Arc - Glass Weather (2022) [FLAC 24-96] [WEB]' },
  { label: 'CD FLAC', title: 'The_Northern_Arc-Glass_Weather-(CAT2201)-CD-FLAC-2022-GRP' },
  { label: 'MP3 320', title: 'The Northern Arc - Tidewater (2020) [MP3 320]' },
  { label: 'Vinyl rip', title: 'The Northern Arc - Copper Wire Hymns (2018) [FLAC] [Vinyl Rip 24-96]' },
]

const languages = [
  { value: 'original', label: 'Original language' },
  { value: 'any', label: 'Any language' },
  ...[
    'english',
    'french',
    'german',
    'spanish',
    'italian',
    'dutch',
    'japanese',
    'korean',
    'welsh',
    'swedish',
    'danish',
    'norwegian',
  ].map((l) => ({ value: l, label: l.charAt(0).toUpperCase() + l.slice(1) })),
]

const kindTone: Record<string, string> = {
  title: 'text-text',
  year: 'text-text-2',
  quality: 'text-teal',
  source: 'text-teal',
  codec: 'text-text-2',
  audio: 'text-text-2',
  hdr: 'text-brass',
  language: 'text-warn',
  revision: 'text-brass',
  edition: 'text-brass',
  group: 'text-text-2',
  other: 'text-muted',
}

function itemKey(it: Item) {
  return it.id ? `g${it.id}` : `q${it.qualityId ?? 0}`
}

function emptyProfile(qualities: Schemas['Quality'][], music: boolean): Profile {
  const start = music ? 'FLAC' : 'Bluray-1080p'
  return {
    id: 0,
    name: music ? 'New music profile' : 'New profile',
    upgradeAllowed: true,
    cutoff: qualities.find((q) => q.name === start)?.id ?? 7,
    items: qualities.map((q) => ({ qualityId: q.id, allowed: q.name === start })),
    minFormatScore: 0,
    cutoffFormatScore: 0,
    minUpgradeFormatScore: 1,
    language: music ? 'any' : 'original',
    formatScores: {},
    ...(music ? { kind: 'music' as const } : {}),
  }
}

/** Profiles: quality ladder, custom-format scores and the live score preview. */
export function ProfilesPage() {
  usePageTitle('Profiles')
  // Served at /profiles (the sidebar) and /settings/profiles (the settings
  // tab bar), so links stay on whichever address opened it (field notes 4).
  const search = useSearch({ strict: false }) as ProfilesSearch
  const navigate = useNavigate()
  // Films and series, or music (phase 8): the same editor, another ladder.
  const music = search.kind === 'music'
  const filmProfiles = useQuery({ ...profilesQuery, enabled: !music })
  const musicProfiles = useQuery({ ...musicProfilesQuery, enabled: music })
  const profiles = music ? musicProfiles : filmProfiles
  const { data: filmQualities } = useQuery({ ...qualitiesQuery, enabled: !music })
  const { data: musicQualities } = useQuery({ ...musicQualitiesQuery, enabled: music })
  const qualities = music ? musicQualities : filmQualities
  const { data: formats } = useQuery(formatsQuery)
  const defaults = useQuery({ ...profileDefaultsQuery, enabled: !music })
  const saveDefaults = useSaveProfileDefaults()
  const defaultFor = (id: number) =>
    [defaults.data?.filmProfileId === id && 'films', defaults.data?.seriesProfileId === id && 'series']
      .filter(Boolean)
      .join(' and ')
  const [selected, setSelected] = useState<number | undefined>(search.id)
  // Unsaved edits per profile id (0 is a new profile); the saved profile
  // shows when there are none.
  const [edits, setEdits] = useState<Record<number, Profile>>({})
  const [creating, setCreating] = useState(false)
  const save = useSaveProfile()
  const [editing, setEditing] = useState<CustomFormat | null>(null)
  const [importing, setImporting] = useState(false)
  // F29: a default's "apply to the library" (the same confirm and Undo).
  const [applying, setApplying] = useState<{ kind: BulkKind; profileId: number } | null>(null)
  const [applied, setApplied] = useState<BulkResult | null>(null)

  const list = profiles.data ?? []
  const current = creating ? undefined : (list.find((p) => p.id === selected) ?? list[0])
  const draft: Profile | null = creating
    ? (edits[0] ?? null)
    : current
      ? (edits[current.id] ?? current)
      : null
  const dirty =
    creating ||
    (!!current &&
      !!edits[current.id] &&
      JSON.stringify(stripCount(edits[current.id]!)) !== JSON.stringify(stripCount(current)))
  const setDraft = (p: Profile | null) =>
    setEdits((e) => {
      const key = creating ? 0 : (current?.id ?? 0)
      const n = { ...e }
      if (p) n[key] = p
      else delete n[key]
      return n
    })

  if (profiles.isError) {
    return (
      <Page>
        <PageHead title="Profiles" icon={<PageIcon path="/profiles" size={26} />} />
        <ErrorPanel error={profiles.error} onRetry={() => void profiles.refetch()} />
      </Page>
    )
  }
  const qname = (id?: number) => qualities?.find((q) => q.id === (id ?? 0))?.name ?? 'Unknown'
  const update = (f: (p: Profile) => void) => {
    if (!draft) return
    const n = structuredClone(draft)
    f(n)
    setDraft(n)
  }
  const ladder = draft ? [...draft.items].reverse() : []
  const cutoffKey = (it: Item) => (it.id ? it.id === draft?.cutoff : it.qualityId === draft?.cutoff)
  const move = (from: number, dir: -1 | 1) =>
    update((p) => {
      const rev = [...p.items].reverse()
      const to = from + dir
      const a = rev[from]
      const b = rev[to]
      if (!a || !b) return
      rev[from] = b
      rev[to] = a
      p.items = rev.reverse()
    })

  return (
    <Page>
      <PageHead
        title="Profiles"
        icon={<PageIcon path="/profiles" size={26} />}
        lede={profilesLede(list, music, defaultFor)}
        saves="A profile saves with Save profile; the defaults, custom formats and the profiles below save as you change them."
        actions={
          <>
            <Button
              variant="secondary"
              onClick={() => {
                if (qualities) {
                  setCreating(true)
                  setEdits((e) => ({ ...e, 0: emptyProfile(qualities, music) }))
                }
              }}
            >
              New profile
            </Button>
            <Button
              variant="secondary"
              disabled={!dirty}
              onClick={() => {
                if (creating) setCreating(false)
                setDraft(null)
              }}
            >
              Discard changes
            </Button>
            <Button
              variant="primary"
              disabled={!draft || !dirty}
              busy={save.isPending}
              onClick={() =>
                draft &&
                save.mutate(draft, {
                  onSuccess: (p) => {
                    setDraft(null)
                    setCreating(false)
                    setSelected(p.id)
                    void navigate({
                      to: '.',
                      search: { id: p.id, kind: music ? 'music' : undefined },
                      replace: true,
                    })
                  },
                })
              }
            >
              Save profile
            </Button>
          </>
        }
      />
      <InlineProblem error={save.error} />
      <span role="status" className="-mt-6">
        {dirty ? (
          <Pill tone="brass">Unsaved changes</Pill>
        ) : save.isSuccess ? (
          <Pill tone="ok">Saved</Pill>
        ) : null}
      </span>

      <OnThisPageLayout items={onThisPage(music, !!draft)}>
        <section
          id="quality-profiles"
          aria-labelledby="qp-h"
          className="flex scroll-mt-[calc(var(--topbar-h)+var(--safe-top)+32px)] flex-col gap-3.5"
        >
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 id="qp-h" className="t-section m-0">
              Quality profiles
            </h2>
            <SegmentedControl
              label="Kind of profile"
              items={[
                { value: 'film', label: 'Films & series' },
                { value: 'music', label: 'Music' },
              ]}
              value={music ? 'music' : 'film'}
              onChange={(v) => {
                setCreating(false)
                setSelected(undefined)
                setEdits({})
                void navigate({
                  to: '.',
                  search: { kind: v === 'music' ? 'music' : undefined },
                  replace: true,
                })
              }}
            />
          </div>

          <div role="group" aria-label="Quality profile" className="flex flex-wrap gap-2">
            {list.map((p) => {
              const on = draft?.id === p.id
              return (
                <button
                  key={p.id}
                  type="button"
                  aria-pressed={on}
                  onClick={() => {
                    setCreating(false)
                    setSelected(p.id)
                    void navigate({
                      to: '.',
                      search: { id: p.id, kind: music ? 'music' : undefined },
                      replace: true,
                    })
                  }}
                  className={cx(
                    'flex min-h-14 min-w-[180px] flex-col items-start gap-0.5 rounded-card border px-4 py-2 text-left',
                    on ? 'border-brass bg-panel-active' : 'border-line bg-panel hover:bg-panel-active',
                  )}
                >
                  {/* The chosen one is outlined; a dot would read as a status (v0.3.3). */}
                  <span className="text-[15px] font-semibold text-text">{p.name}</span>
                  <span className="t-small">
                    {music
                      ? `${p.artistCount ?? 0} ${p.artistCount === 1 ? 'artist' : 'artists'}`
                      : `${p.filmCount ?? 0} ${p.filmCount === 1 ? 'film' : 'films'} · ${p.seriesCount ?? 0} series`}{' '}
                    · cutoff{' '}
                    {qname(p.cutoff) === 'Unknown'
                      ? p.items.find((i) => i.id === p.cutoff)?.name
                      : qname(p.cutoff)}
                    {p.minSeeders ? ` · ${p.minSeeders}+ seeders` : null}
                  </span>
                  {!music && defaultFor(p.id) ? (
                    <span className="t-small text-brass">
                      <span aria-hidden="true">◆ </span>
                      default for {defaultFor(p.id)}
                    </span>
                  ) : null}
                </button>
              )
            })}
            {creating ? (
              <span className="flex min-h-14 items-center rounded-card border border-brass bg-panel-active px-4 font-semibold">
                <span aria-hidden="true">◆&nbsp;</span>New profile
              </span>
            ) : null}
          </div>
          {current && !creating ? <ProfileTools key={current.id} profile={current} music={music} /> : null}
        </section>

        {!music && list.length > 0 && defaults.data ? (
          <section
            id="defaults"
            aria-labelledby="def-h"
            className="flex scroll-mt-[calc(var(--topbar-h)+var(--safe-top)+32px)] flex-col gap-3 border-t border-line pt-7"
          >
            <h2 id="def-h" className="t-section m-0">
              Defaults
            </h2>
            <p className="t-body m-0 text-text-2">
              What Discover, ⌘K and watchlists add with, and what an add gets when its root folder names no
              profile.
            </p>
            <div className="grid max-w-[640px] gap-3 sm:grid-cols-2">
              {(
                [
                  { key: 'filmProfileId', label: 'New films get' },
                  { key: 'seriesProfileId', label: 'New series get' },
                ] as const
              ).map((f) => (
                <SelectField
                  key={f.key}
                  label={f.label}
                  value={String(defaults.data![f.key])}
                  // Busy, it keeps focus (137 W1-11): aria-disabled, and changes wait.
                  aria-disabled={saveDefaults.isPending || undefined}
                  onChange={(e) => {
                    if (!saveDefaults.isPending)
                      saveDefaults.mutate({ ...defaults.data!, [f.key]: Number(e.target.value) })
                  }}
                  options={[
                    ...(defaults.data![f.key] ? [] : [{ value: '0', label: 'First profile by name' }]),
                    ...list.map((p) => ({
                      value: String(p.id),
                      label: p.minSeeders ? `${p.name} · ${p.minSeeders}+ seeders` : p.name,
                    })),
                  ]}
                />
              ))}
            </div>
            <div className="flex flex-wrap gap-2.5">
              {defaults.data.filmProfileId ? (
                <Button
                  variant="quiet"
                  size="sm"
                  onClick={() => setApplying({ kind: 'film', profileId: defaults.data!.filmProfileId })}
                >
                  Apply the films default to every film…
                </Button>
              ) : null}
              {defaults.data.seriesProfileId ? (
                <Button
                  variant="quiet"
                  size="sm"
                  onClick={() => setApplying({ kind: 'series', profileId: defaults.data!.seriesProfileId })}
                >
                  Apply the series default to every series…
                </Button>
              ) : null}
            </div>
            <InlineProblem error={saveDefaults.error} />
            {applying ? (
              <BulkDialog
                kind={applying.kind}
                action="profile"
                target={{ filter: {} }}
                initialProfileId={applying.profileId}
                onClose={() => setApplying(null)}
                onDone={(r) => {
                  setApplying(null)
                  setApplied(r)
                }}
              />
            ) : null}
            {applied ? (
              <UndoToast key={applied.jobId} result={applied} onClose={() => setApplied(null)} />
            ) : null}
          </section>
        ) : null}

        {draft ? (
          <div className="grid gap-8 border-t border-line pt-7 xl:grid-cols-2">
            <section
              id="qualities"
              aria-labelledby="q-h"
              className="flex min-w-0 scroll-mt-[calc(var(--topbar-h)+var(--safe-top)+32px)] flex-col gap-4"
            >
              <h2 id="q-h" className="t-section m-0">
                Qualities{' '}
                <span className="t-small font-sans font-normal">
                  {draft.items.filter((i) => i.allowed).length} allowed · cutoff{' '}
                  {draft.items.find((i) => cutoffKey(i))?.name ?? qname(draft.cutoff)}
                </span>
              </h2>
              <TextField
                label="Name"
                value={draft.name}
                onChange={(e) => update((p) => void (p.name = e.target.value))}
              />
              <div className="flex items-center justify-between gap-4 border-y border-line py-3">
                <span className="flex flex-col">
                  <span id="up-l" className="font-semibold">
                    Upgrade until cutoff
                  </span>
                  <span className="text-[13px] text-text-2">
                    {draft.upgradeAllowed
                      ? 'Better releases replace the file until the cutoff is met.'
                      : 'The first acceptable release is kept.'}
                  </span>
                </span>
                <Switch
                  checked={draft.upgradeAllowed}
                  onCheckedChange={(v) => update((p) => void (p.upgradeAllowed = v))}
                  labelledBy="up-l"
                  showText
                />
              </div>
              <TextField
                label="Minimum seeders"
                type="number"
                inputMode="numeric"
                min={0}
                max={1000}
                mono
                value={draft.minSeeders ?? 0}
                onChange={(e) =>
                  update(
                    (p) =>
                      void (p.minSeeders = Math.min(
                        1000,
                        Math.max(0, Math.trunc(Number(e.target.value) || 0)),
                      )),
                  )
                }
                help={
                  (draft.minSeeders ?? 0) > 0
                    ? `Torrents with fewer than ${draft.minSeeders} seeders aren't grabbed automatically. The indexer's minimum and Files and naming's still apply: the highest wins. Usenet is exempt, and a manual search can still override.`
                    : "0: only the indexer's and Files and naming's minimums apply. Usenet is exempt."
                }
              />
              <DividedGrid as="ol">
                {ladder.map((it, i) => {
                  const name = it.name ?? qname(it.qualityId)
                  const isCut = cutoffKey(it)
                  return (
                    <li
                      key={itemKey(it)}
                      className={cx(
                        // v0.2.4: on a phone the row wraps, and Set cutoff (or the
                        // Cutoff mark) gets a line of its own under the name.
                        'flex min-h-12 flex-wrap items-center gap-x-3 gap-y-1.5 px-3 py-1.5 phone:flex-nowrap',
                        it.allowed ? 'bg-panel' : 'bg-bg',
                      )}
                    >
                      <span className="t-readout w-6 text-right text-xs text-text-2 max-phone:hidden">
                        {i + 1}
                      </span>
                      <button
                        type="button"
                        role="checkbox"
                        aria-checked={it.allowed}
                        aria-label={`Allow ${name}`}
                        onClick={() =>
                          update((p) => {
                            const target = p.items.find((x) => itemKey(x) === itemKey(it))
                            if (target) target.allowed = !target.allowed
                          })
                        }
                        className={cx(
                          'flex h-11 w-11 phone:h-10 phone:w-10 flex-none items-center justify-center rounded-sm border font-mono',
                          it.allowed
                            ? 'border-brass bg-brass text-brass-ink'
                            : 'border-line-strong bg-transparent text-transparent',
                        )}
                      >
                        <span aria-hidden="true">✓</span>
                      </button>
                      <span className="flex min-w-0 flex-1 flex-col">
                        <span className={cx('font-semibold', !it.allowed && 'text-text-2')}>{name}</span>
                        {it.qualities?.length ? (
                          <span className="t-small">{it.qualities.map((q) => qname(q)).join(' · ')}</span>
                        ) : null}
                      </span>
                      <span className="order-last basis-full pl-14 empty:hidden phone:order-none phone:basis-auto phone:pl-0">
                        {isCut ? (
                          <Pill tone="brass" symbol="◆">
                            Cutoff
                          </Pill>
                        ) : it.allowed ? (
                          <Button
                            variant="quiet"
                            size="sm"
                            aria-label={`Set cutoff: ${name}`}
                            onClick={() => update((p) => void (p.cutoff = it.id ?? it.qualityId ?? 0))}
                          >
                            Set cutoff
                          </Button>
                        ) : null}
                      </span>
                      <span className="flex gap-2 phone:gap-1">
                        <Button
                          variant="quiet"
                          size="sm"
                          aria-label={`Move ${name} up`}
                          aria-disabled={i === 0 || undefined}
                          onClick={() => i > 0 && move(i, -1)}
                        >
                          ↑
                        </Button>
                        <Button
                          variant="quiet"
                          size="sm"
                          aria-label={`Move ${name} down`}
                          aria-disabled={i === ladder.length - 1 || undefined}
                          onClick={() => i < ladder.length - 1 && move(i, 1)}
                        >
                          ↓
                        </Button>
                      </span>
                    </li>
                  )
                })}
              </DividedGrid>
              <span className="t-small">
                Best at the top. Use the arrows to reorder. Unticked qualities are rejected, unless the bar is
                lowered below.
              </span>
              <FallbackSection draft={draft} qname={(id) => qname(id)} update={update} />
              {music ? null : (
                <SelectField
                  label="Language"
                  help="Releases in other languages are rejected. Unlabelled releases count as the film's original language."
                  value={draft.language}
                  onChange={(e) => update((p) => void (p.language = e.target.value))}
                  options={languages}
                />
              )}
            </section>

            <section
              id="formats"
              aria-labelledby="cf-h"
              className="flex min-w-0 scroll-mt-[calc(var(--topbar-h)+var(--safe-top)+32px)] flex-col gap-4"
            >
              <div className="flex flex-wrap items-center justify-between gap-3">
                <h2 id="cf-h" className="t-section m-0">
                  Custom formats{' '}
                  <span className="t-small font-sans font-normal">
                    {formats?.length ?? 0} · shared by all profiles
                  </span>
                </h2>
                <span className="flex gap-2">
                  <Button variant="secondary" size="sm" onClick={() => setImporting(true)}>
                    Import JSON
                  </Button>
                  <Button
                    variant="secondary"
                    size="sm"
                    onClick={() =>
                      setEditing({
                        id: 0,
                        name: '',
                        includeCustomFormatWhenRenaming: false,
                        specifications: [],
                      })
                    }
                  >
                    New format
                  </Button>
                </span>
              </div>
              <div className="grid gap-3 sm:grid-cols-3">
                <NumberField
                  label="Minimum score"
                  value={draft.minFormatScore}
                  onChange={(v) => update((p) => void (p.minFormatScore = v))}
                />
                <NumberField
                  label="Upgrade until score"
                  value={draft.cutoffFormatScore}
                  onChange={(v) => update((p) => void (p.cutoffFormatScore = v))}
                />
                <NumberField
                  label="Minimum step"
                  value={draft.minUpgradeFormatScore}
                  onChange={(v) => update((p) => void (p.minUpgradeFormatScore = Math.max(1, v)))}
                />
              </div>
              {formats && formats.length > 0 ? (
                <DividedGrid as="ul">
                  {formats.map((f) => (
                    <li key={f.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 bg-panel px-3 py-2">
                      {/* v0.2.4: the name takes the whole first line on a phone. */}
                      <span className="flex min-w-0 flex-1 basis-full flex-col phone:basis-0">
                        <span className="font-semibold">{f.name}</span>
                        <span className="t-small truncate">
                          {f.specifications.map((s) => `${s.negate ? 'not ' : ''}${s.name}`).join(' · ') ||
                            'no conditions'}
                        </span>
                      </span>
                      <label className="sr-only" htmlFor={`score-${f.id}`}>
                        Score for {f.name}
                      </label>
                      <input
                        id={`score-${f.id}`}
                        type="number"
                        value={draft.formatScores[String(f.id)] ?? 0}
                        onChange={(e) =>
                          update((p) => void (p.formatScores[String(f.id)] = Number(e.target.value) || 0))
                        }
                        className="t-readout h-11 w-24 rounded-control border border-line-strong bg-bg px-2 text-right text-text phone:h-10"
                      />
                      <Button
                        variant="quiet"
                        size="sm"
                        aria-label={`Edit ${f.name}`}
                        onClick={() => setEditing(f)}
                      >
                        Edit
                      </Button>
                      <DeleteFormat format={f} />
                    </li>
                  ))}
                </DividedGrid>
              ) : (
                <p className="t-body m-0 text-text-2">
                  No custom formats yet. Import them from the TRaSH guides (paste the JSON) or let Recyclarr
                  sync them through the Radarr API.
                </p>
              )}
            </section>
          </div>
        ) : (
          <Skeleton shape="row" />
        )}

        {draft ? (
          <ScorePreview
            key={music ? 'music' : 'film'}
            profile={draft}
            samples={music ? musicSamples : samples}
          />
        ) : null}
        <div
          id={music ? 'metadata-profiles' : 'subtitle-profiles'}
          className="scroll-mt-[calc(var(--topbar-h)+var(--safe-top)+32px)] border-t border-line pt-7"
        >
          {music ? <MetadataProfilesSection /> : <SubtitleProfilesSection />}
        </div>
      </OnThisPageLayout>
      {editing ? <FormatEditor format={editing} onClose={() => setEditing(null)} /> : null}
      <ImportFormats open={importing} onOpenChange={setImporting} />
    </Page>
  )
}

/** "5 quality profiles. HD-1080p is the default for films and series." */
function profilesLede(list: Profile[], music: boolean, defaultFor: (id: number) => string): string {
  if (list.length === 0) return music ? 'No music profiles yet.' : 'No quality profiles yet.'
  const n = `${list.length} ${music ? 'music' : 'quality'} profile${list.length === 1 ? '' : 's'}.`
  if (music) return n
  const named = list
    .filter((p) => defaultFor(p.id))
    .map((p) => `${p.name} is the default for ${defaultFor(p.id)}`)
  return named.length ? `${n} ${named.join('; ')}.` : n
}

/** The page's sections, for "On this page". */
function onThisPage(music: boolean, editing: boolean) {
  return [
    { id: 'quality-profiles', label: 'Quality profiles' },
    ...(music ? [] : [{ id: 'defaults', label: 'Defaults' }]),
    ...(editing
      ? [
          { id: 'qualities', label: 'Qualities' },
          { id: 'formats', label: 'Custom formats' },
          { id: 'score-preview', label: 'Score preview' },
        ]
      : []),
    music
      ? { id: 'metadata-profiles', label: 'Metadata profiles' }
      : { id: 'subtitle-profiles', label: 'Subtitle profiles' },
  ]
}

function stripCount(p: Profile) {
  const { filmCount: _ignored, artistCount: _a, ...rest } = p
  void _ignored
  void _a
  return rest
}

function NumberField({
  label,
  value,
  onChange,
}: {
  label: string
  value: number
  onChange: (v: number) => void
}) {
  const id = useMemo(() => `n-${label.replace(/\W+/g, '-').toLowerCase()}`, [label])
  return (
    <div className="flex flex-col gap-1">
      <label htmlFor={id} className="text-sm font-semibold">
        {label}
      </label>
      <input
        id={id}
        type="number"
        value={value}
        onChange={(e) => onChange(Number(e.target.value) || 0)}
        className="t-readout h-11 rounded-control border border-line-strong bg-bg px-2.5 text-text phone:h-10"
      />
    </div>
  )
}

/** The live score band: the same Score() the engine uses for searches. */
function ScorePreview({
  profile,
  samples,
}: {
  profile: Profile
  samples: Array<{ label: string; title: string }>
}) {
  const [title, setTitle] = useState(samples[0]?.title ?? '')
  const [debounced, setDebounced] = useState({ title, profile })
  useEffect(() => {
    const t = window.setTimeout(() => setDebounced({ title, profile }), 250)
    return () => window.clearTimeout(t)
  }, [title, profile])
  const preview = useMutation({
    mutationFn: (v: { title: string; profile: Profile }) =>
      unwrap(api.POST('/profiles/preview', { body: v })),
  })
  const { mutate } = preview
  useEffect(() => {
    if (debounced.title.trim()) mutate(debounced)
  }, [debounced, mutate])
  const pv = preview.data
  const max = Math.max(100, profile.cutoffFormatScore)
  const pct = pv ? Math.max(0, Math.min(100, (pv.score / max) * 100)) : 0
  return (
    <section
      id="score-preview"
      aria-labelledby="pv-h"
      className="flex scroll-mt-[calc(var(--topbar-h)+var(--safe-top)+32px)] flex-col gap-4 border-t border-line pt-7"
    >
      <div className="flex flex-wrap items-end justify-between gap-3">
        <h2 id="pv-h" className="t-section m-0">
          Score preview
        </h2>
        <div role="group" aria-label="Sample release" className="flex flex-wrap gap-2 phone:gap-1.5">
          {samples.map((s) => (
            <button
              key={s.label}
              type="button"
              aria-pressed={title === s.title}
              onClick={() => setTitle(s.title)}
              className={cx(
                'min-h-11 phone:min-h-10 rounded-control border px-3 text-sm font-semibold',
                title === s.title
                  ? 'border-brass bg-panel-active text-text shadow-[inset_0_-2px_0_var(--brass)]'
                  : 'border-line-strong bg-panel text-text',
              )}
            >
              {s.label}
            </button>
          ))}
        </div>
      </div>
      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_260px]">
        <div className="flex min-w-0 flex-col gap-3">
          <label htmlFor="pv-title" className="text-sm font-semibold">
            Release name · parsed against {profile.name}
          </label>
          <input
            id="pv-title"
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            className="t-readout h-11 w-full rounded-control border border-line-strong bg-bg px-3 text-text"
          />
          <div
            role="group"
            className="t-readout m-0 flex flex-wrap gap-x-1 gap-y-2 text-[15px]"
            aria-label="Tokens"
          >
            {pv?.tokens.map((t, i) => (
              <span
                key={`${t.text}-${i}`}
                className={cx(
                  'rounded-sm px-1.5 py-0.5',
                  kindTone[t.kind] ?? 'text-text',
                  t.formats[0] && (t.formats[0].score < 0 ? 'border border-error' : 'border border-brass'),
                )}
                title={t.formats.map((f) => `${f.name} ${f.score}`).join(', ') || t.kind}
              >
                {t.text}
              </span>
            ))}
          </div>
          <DividedGrid as="ul">
            <li className="flex justify-between gap-3 bg-panel px-3 py-2 text-sm">
              <span>
                Quality{' '}
                <span className="t-small">
                  {pv?.allowed === false && pv.reasons.some((r) => r.code === 'quality_not_allowed')
                    ? 'not allowed'
                    : 'allowed'}
                </span>
              </span>
              <span className="t-readout">{pv?.quality ?? '—'}</span>
            </li>
            {pv?.formats.map((f) => (
              <li key={f.id} className="flex justify-between gap-3 bg-panel px-3 py-2 text-sm">
                <span>{f.name}</span>
                <span
                  className={cx('t-readout font-semibold', f.score < 0 ? 'text-error-text' : 'text-teal')}
                >
                  {f.score > 0 ? `+${f.score}` : f.score}
                </span>
              </li>
            ))}
            {pv && pv.formats.length === 0 ? (
              <li className="bg-panel px-3 py-2 text-sm text-text-2">No custom format matches this name.</li>
            ) : null}
          </DividedGrid>
        </div>
        <div className="flex flex-col items-center gap-2 rounded-card border border-line bg-panel p-4">
          <span className="t-label flex w-full justify-between">
            <span>Format score</span>
            <span>0 – {max}</span>
          </span>
          <Dial
            value={pct}
            size={170}
            ticks={21}
            tone={pv && pv.score < 0 ? 'error' : 'progress'}
            idle={!pv}
            label="Format score"
            valueText={pv ? String(pv.score) : 'no reading'}
          >
            <span className="t-readout absolute inset-x-0 bottom-4 text-center text-2xl font-semibold text-teal">
              {pv ? (pv.score > 0 ? `+${pv.score}` : pv.score) : '—'}
            </span>
          </Dial>
          <span
            role="status"
            className={cx(
              'text-[15px] font-semibold',
              pv?.verdict === 'accept' ? 'text-ok' : 'text-error-text',
            )}
          >
            {pv
              ? pv.verdict === 'accept'
                ? '● Would grab'
                : '✕ Would reject'
              : preview.isPending
                ? 'Scoring…'
                : ''}
          </span>
          <p className="t-small m-0 text-center">
            {pv ? (pv.verdict === 'accept' ? pv.headline : pv.reasons.map((r) => r.message).join(' · ')) : ''}
          </p>
          <InlineProblem error={preview.error} />
        </div>
      </div>
    </section>
  )
}
