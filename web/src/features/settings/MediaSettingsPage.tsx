import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { api, unwrap, type Schemas } from '@/api/client'
import { filmKeys, mediaQuery, profilesQuery, useSaveMedia } from '@/api/films'
import { musicProfilesQuery } from '@/api/music'
import {
  Button,
  cx,
  Dial,
  SegmentedProgress,
  SelectField,
  StatusPill,
  Switch,
  SwitchRow,
  TextField,
  TokenChip,
} from '@/components/primitives'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import {
  DividedGrid,
  OnThisPageLayout,
  Page,
  PageHead,
  Pill,
  SegmentedControl,
  SettingsGroup,
  Skeleton,
} from '@/components/v2'
import { Link } from '@tanstack/react-router'
import { PageIcon } from '@/features/shell/pageIcons'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { formatBytes } from '@/lib/format'
import { SubtitleOptions } from '@/features/subtitles/SubtitleSettings'
import { useFocusFirstInvalid } from '@/features/shell/useFocusFirstInvalid'
import { EmptiedNote } from './EmptiedNote'

type MM = Schemas['MediaManagementFull']

interface FilmParts {
  folder: boolean
  year: boolean
  quality: boolean
}

/** The film pattern built from the switches on the reference screen. */
function buildFilm(p: FilmParts): string {
  const head = p.year ? '{Movie Title} ({Release Year})' : '{Movie Title}'
  const file = head + (p.quality ? ' [{Quality Full}]' : '')
  return p.folder ? `${head}/${file}` : file
}

function partsOf(pattern: string): FilmParts | null {
  for (const folder of [true, false])
    for (const year of [true, false])
      for (const quality of [true, false]) {
        if (buildFilm({ folder, year, quality }) === pattern) return { folder, year, quality }
      }
  return null
}

const kindLabel: Record<string, string> = { film: 'films', tv: 'series', music: 'artists' }

/** Files and naming (Settings · Media management until v0.3.3). */
export function MediaSettingsPage() {
  usePageTitle('Files and naming')
  const media = useQuery(mediaQuery)
  const { data: profiles } = useQuery(profilesQuery)
  const { data: musicProfiles } = useQuery(musicProfilesQuery)
  const save = useSaveMedia()
  useFocusFirstInvalid(save.error)
  const [draft, setDraft] = useState<MM | null>(null)
  const base = media.data?.settings
  const s = draft ?? base
  const dirty = draft !== null && JSON.stringify(draft) !== JSON.stringify(base)
  useEffect(() => {
    if (!dirty) return
    const h = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', h)
    return () => window.removeEventListener('beforeunload', h)
  }, [dirty])
  // "Change the recycle bin" in Needs you and System · Health lands here.
  const loaded = Boolean(s)
  useEffect(() => {
    if (!loaded || window.location.hash !== '#recycle-bin') return
    const el = document.getElementById('recycle-bin')
    el?.scrollIntoView({ block: 'center' })
    el?.focus()
  }, [loaded])

  if (media.error) {
    return (
      <Page>
        <PageHead title="Files and naming" icon={<PageIcon path="/settings/media" size={26} />} />
        <ErrorPanel error={media.error} onRetry={() => void media.refetch()} />
      </Page>
    )
  }
  const edit = (patch: Partial<MM>) => s && setDraft({ ...s, ...patch })
  const fieldErr = (f: string) =>
    save.error && 'field' in save.error
      ? (save.error as { field: (n: string) => string | undefined }).field(f)
      : undefined

  return (
    <Page>
      <PageHead
        title="Files and naming"
        icon={<PageIcon path="/settings/media" size={26} />}
        lede="Where the library lives, what files are called, and what happens when a download finishes."
        saves={
          <>
            Root folders save as you add or change them. Naming and Import behaviour save when you press Save
            settings; Discard changes undoes your edits. Subtitles saves on its own.{' '}
            <span role="status">
              {dirty ? (
                <Pill tone="brass">Unsaved changes</Pill>
              ) : save.isSuccess ? (
                <Pill tone="ok">Saved</Pill>
              ) : null}
            </span>
          </>
        }
        actions={
          <>
            <Button variant="secondary" disabled={!dirty} onClick={() => setDraft(null)}>
              Discard changes
            </Button>
            <Button
              variant="primary"
              disabled={!dirty}
              busy={save.isPending}
              onClick={() => s && save.mutate(s, { onSuccess: () => setDraft(null) })}
            >
              Save settings
            </Button>
          </>
        }
      />
      <InlineProblem error={save.error} />
      {!s || !media.data ? (
        <Skeleton shape="row" />
      ) : (
        <OnThisPageLayout
          items={[
            { id: 'root-folders', label: 'Root folders' },
            { id: 'naming', label: 'Naming' },
            { id: 'import-behaviour', label: 'Import behaviour' },
            { id: 'subtitles', label: 'Subtitles' },
          ]}
        >
          <RootFolders view={media.data} profiles={profiles ?? []} musicProfiles={musicProfiles ?? []} />
          <Naming s={s} edit={edit} fieldErr={fieldErr} />
          <ImportBehaviour s={s} edit={edit} view={media.data} fieldErr={fieldErr} />
          <SubtitleOptions />
        </OnThisPageLayout>
      )}
    </Page>
  )
}

function RootFolders({
  view,
  profiles,
  musicProfiles,
}: {
  view: Schemas['MediaManagementView']
  profiles: Array<{ id: number; name: string }>
  musicProfiles: Array<{ id: number; name: string }>
}) {
  const qc = useQueryClient()
  const [path, setPath] = useState('')
  const [kind, setKind] = useState<'film' | 'tv' | 'music'>('film')
  const add = useMutation({
    mutationFn: () => unwrap(api.POST('/root-folders', { body: { path, kind, createMissing: true } })),
    onSuccess: () => {
      setPath('')
      void qc.invalidateQueries({ queryKey: filmKeys.media })
      void qc.invalidateQueries({ queryKey: filmKeys.roots })
    },
  })
  const setProfile = useMutation({
    mutationFn: (v: { id: number; profileId: number | null }) =>
      unwrap(
        api.PUT('/root-folders/{id}', {
          params: { path: { id: v.id } },
          body: { defaultProfileId: v.profileId },
        }),
      ),
    onSuccess: () => void qc.invalidateQueries({ queryKey: filmKeys.media }),
  })
  const remove = useMutation({
    mutationFn: (id: number) => unwrap(api.DELETE('/root-folders/{id}', { params: { path: { id } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: filmKeys.media }),
  })
  const first = view.roots[0]
  const free = first?.freeBytes ?? 0
  const total = first?.totalBytes ?? 0
  return (
    <SettingsGroup
      id="root-folders"
      title="Root folders"
      help={`Where films, series and music are kept, and the profile each one gets by default. ${view.roots.length} ${view.roots.length === 1 ? 'folder' : 'folders'}; ${total ? `${formatBytes(free)} free of ${formatBytes(total)}` : 'free space unknown'}.`}
    >
      {/* Item 84: as many cards as fit the column (it was three from 1024 px,
          about 200 px each beside the bridge and On this page at 1360–1600). */}
      <ul
        data-root-cards=""
        className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(min(100%,300px),1fr))] gap-3 p-0"
      >
        {view.roots.map((r) => {
          const usedPct = r.totalBytes ? (r.usedBytes / r.totalBytes) * 100 : 0
          return (
            <li key={r.id} className="flex min-w-0 flex-col gap-3 rounded-card border border-line p-4">
              <div className="flex items-center gap-3">
                <Dial value={usedPct} size={80} decorative tone="progress" />
                <div className="flex min-w-0 flex-col gap-1">
                  <span data-root-path="" title={r.path} className="font-mono text-sm font-semibold">
                    <PathText path={r.path} />
                  </span>
                  <span className="text-[13px] text-text-2">
                    {r.itemCount} {kindLabel[r.kind]} · {formatBytes(r.usedBytes)} in this folder
                  </span>
                  {r.problem ? (
                    <StatusPill tone="error" className="!whitespace-normal">
                      {r.problem}
                    </StatusPill>
                  ) : (
                    <StatusPill tone="ok" symbol="✓" className="!whitespace-normal">
                      Writable{view.hardlinksOk ? ' · hardlinks OK' : ''}
                    </StatusPill>
                  )}
                </div>
              </div>
              <SegmentedProgress
                value={r.totalBytes ? 1 - r.freeBytes / r.totalBytes : 0}
                segments={32}
                height={10}
                decorative
              />
              <span className="font-mono text-xs text-text-2">
                {formatBytes(r.freeBytes)} free · shared volume
              </span>
              <SelectField
                label="Default profile"
                value={r.defaultProfileId ? String(r.defaultProfileId) : ''}
                options={[
                  { value: '', label: 'First profile' },
                  ...(r.kind === 'music' ? musicProfiles : profiles).map((p) => ({
                    value: String(p.id),
                    label: p.name,
                  })),
                ]}
                onChange={(e) =>
                  setProfile.mutate({ id: r.id, profileId: e.target.value ? Number(e.target.value) : null })
                }
              />
              {r.itemCount === 0 ? (
                <Button variant="quiet" size="sm" className="self-start" onClick={() => remove.mutate(r.id)}>
                  Remove folder
                </Button>
              ) : null}
            </li>
          )
        })}
      </ul>
      <form
        className="flex flex-wrap items-end gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          add.mutate()
        }}
      >
        <TextField
          label="New root folder"
          mono
          placeholder="/media/films-4k"
          value={path}
          onChange={(e) => setPath(e.target.value)}
          fieldClassName="min-w-[280px] flex-1"
        />
        <SelectField
          label="Holds"
          value={kind}
          onChange={(e) => setKind(e.target.value as 'film' | 'tv' | 'music')}
          options={[
            { value: 'film', label: 'Films' },
            { value: 'tv', label: 'Series' },
            { value: 'music', label: 'Music' },
          ]}
        />
        <Button type="submit" variant="secondary" busy={add.isPending} disabled={!path.trim()}>
          Add root folder
        </Button>
      </form>
      <InlineProblem error={add.error ?? setProfile.error ?? remove.error} />
      <p className="t-small m-0">
        New titles are refused when less than the free-space floor is left (Import behaviour below).
      </p>
    </SettingsGroup>
  )
}

function Naming({
  s,
  edit,
  fieldErr,
}: {
  s: MM
  edit: (p: Partial<MM>) => void
  fieldErr: (f: string) => string | undefined
}) {
  const [kind, setKind] = useState<'film' | 'series' | 'music'>('film')
  const [epKind, setEpKind] = useState<'series' | 'daily' | 'anime' | 'multi'>('series')
  const parts = partsOf(s.filmPattern)
  const field = (
    { series: 'seriesPattern', daily: 'dailyPattern', anime: 'animePattern', multi: 'seriesPattern' } as const
  )[epKind]
  const musicPattern = s.musicPattern || '{Artist}/{Album} ({Year})/{track:00} - {Title}'
  const pattern = kind === 'film' ? s.filmPattern : kind === 'music' ? musicPattern : s[field]
  const [preview, setPreview] = useState<Schemas['NamingPreview'] | null>(null)
  useEffect(() => {
    const t = window.setTimeout(() => {
      void unwrap(
        api.POST('/settings/media-management/preview', {
          body: {
            kind: kind === 'film' ? 'film' : kind === 'music' ? 'music' : epKind,
            pattern,
            dots: kind === 'film' ? s.filmDots : s.episodeDots,
            colonReplacement: s.colonReplacement,
            multiEpisodeStyle: s.multiEpisodeStyle,
          },
        }),
      )
        .then(setPreview)
        .catch(() => setPreview(null))
    }, 200)
    return () => window.clearTimeout(t)
  }, [kind, epKind, pattern, s.filmDots, s.episodeDots, s.colonReplacement, s.multiEpisodeStyle])
  const warnings = useMemo(() => {
    if (kind !== 'film') return []
    const w: string[] = []
    if (!s.filmPattern.includes('/'))
      w.push('Without a folder per film, subtitles and extras for different films end up side by side.')
    if (!s.filmPattern.includes('{Release Year}') && !s.filmPattern.includes('{Year}'))
      w.push('Films that share a title would collide. The year is also what Jellyfin and Plex match on.')
    if (!s.filmPattern.includes('{Quality'))
      w.push(
        'Without {Quality Full} an upgrade lands under the same file name, so you can no longer see which version you have.',
      )
    return w
  }, [kind, s.filmPattern])
  const levels = (preview?.path ?? '').split('/')
  const root = kind === 'film' ? '/media/films' : kind === 'music' ? '/media/music' : '/media/tv'
  const toggles: Array<[keyof FilmParts, string, string]> = [
    ['folder', 'Folder per film', '{Movie Title} ({Release Year})/'],
    ['year', 'Year', '{Release Year}'],
    ['quality', 'Quality in name', '{Quality Full}'],
  ]
  return (
    <SettingsGroup
      id="naming"
      title="Naming"
      help="What imported files and folders are called, built from tokens, with a live preview. Saves with Save settings."
    >
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div role="group" aria-label="Kind" className="flex gap-2 phone:gap-1.5">
          {(['film', 'series', 'music'] as const).map((k) => (
            <button
              key={k}
              type="button"
              aria-pressed={kind === k}
              onClick={() => setKind(k)}
              className={cx(
                'min-h-11 phone:min-h-10 rounded-md border px-3.5 text-sm font-semibold',
                kind === k
                  ? 'border-brass bg-brass text-brass-ink'
                  : 'border-line-strong bg-transparent text-text',
              )}
            >
              {k === 'film' ? 'Films' : k === 'series' ? 'Series' : 'Music'}
            </button>
          ))}
        </div>
      </div>
      {/* Item 84: the switches and the preview side by side only when both have room. */}
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,340px),1fr))] gap-6">
        <div className="flex flex-col gap-3">
          {kind === 'film' ? (
            <>
              <DividedGrid as="ul" rounded="md">
                {toggles.map(([key, label, token]) => (
                  <li key={key} className="flex items-center justify-between gap-3 bg-panel px-3 py-2">
                    <span className="flex min-w-0 flex-col">
                      <span id={`nt-${key}`} className="text-sm font-semibold">
                        {label}
                      </span>
                      <span className="font-mono text-xs text-text-2 [overflow-wrap:anywhere]">{token}</span>
                    </span>
                    <Switch
                      labelledBy={`nt-${key}`}
                      checked={parts ? parts[key] : s.filmPattern.includes(token.replace('/', ''))}
                      disabled={!parts}
                      onCheckedChange={(v) =>
                        parts && edit({ filmPattern: buildFilm({ ...parts, [key]: v }) })
                      }
                    />
                  </li>
                ))}
                <li className="flex items-center justify-between gap-3 bg-panel px-3 py-2">
                  <span id="nt-dots" className="text-sm font-semibold">
                    Dots instead of spaces
                  </span>
                  <Switch
                    labelledBy="nt-dots"
                    checked={s.filmDots}
                    onCheckedChange={(v) => edit({ filmDots: v })}
                  />
                </li>
              </DividedGrid>
              {!parts ? (
                <p className="m-0 text-[13px] text-text-2">
                  A custom pattern is in use; the switches return once it matches a standard layout.
                </p>
              ) : null}
              <TextField
                label="Film pattern"
                mono
                value={s.filmPattern}
                onChange={(e) => edit({ filmPattern: e.target.value })}
                error={fieldErr('filmPattern')}
              />
              <div className="flex flex-wrap gap-2 phone:gap-1.5" aria-label="Insert a token">
                {[
                  'Movie Title',
                  'Release Year',
                  'Quality Full',
                  'Edition Tags',
                  'Release Group',
                  'MediaInfo VideoDynamicRange',
                  'Custom Formats',
                  'TmdbId',
                ].map((t) => (
                  <TokenChip
                    key={t}
                    token={`{${t}}`}
                    used={s.filmPattern.includes(`{${t}}`)}
                    onInsert={(tok) => edit({ filmPattern: s.filmPattern + ' ' + tok })}
                  />
                ))}
              </div>
              <SelectField
                label="Colons in titles"
                value={s.colonReplacement}
                onChange={(e) => edit({ colonReplacement: e.target.value as MM['colonReplacement'] })}
                options={[
                  { value: 'spaceDash', label: 'Title: Subtitle → Title - Subtitle' },
                  { value: 'dash', label: 'Title: Subtitle → Title- Subtitle' },
                  { value: 'delete', label: 'Title: Subtitle → Title Subtitle' },
                ]}
              />
              <SwitchRow
                title="Rename imported films"
                help="Off keeps the release's own file name."
                checked={s.renameFilms}
                onCheckedChange={(v) => edit({ renameFilms: v })}
              />
            </>
          ) : kind === 'music' ? (
            <>
              <TextField
                label="Music pattern"
                mono
                value={musicPattern}
                onChange={(e) => edit({ musicPattern: e.target.value })}
                error={fieldErr('musicPattern')}
                help="Artist folder / album folder / track. Albums with more than one disc get a Disc N folder unless the pattern names {disc}. Tags inside the files are never changed."
              />
              <div className="flex flex-wrap gap-2 phone:gap-1.5" aria-label="Insert a token">
                {['Artist', 'Album', 'Year', 'track:00', 'Title', 'disc', 'Track Artist', 'Quality'].map(
                  (t) => (
                    <TokenChip
                      key={t}
                      token={`{${t}}`}
                      used={musicPattern.includes(`{${t}}`)}
                      onInsert={(tok) => edit({ musicPattern: musicPattern + ' ' + tok })}
                    />
                  ),
                )}
              </div>
            </>
          ) : (
            <>
              <div role="group" aria-label="Series type" className="flex flex-wrap gap-2 phone:gap-1.5">
                {(
                  [
                    ['series', 'Standard'],
                    ['daily', 'Daily'],
                    ['anime', 'Anime'],
                    ['multi', 'Multi-episode'],
                  ] as const
                ).map(([k, label]) => (
                  <button
                    key={k}
                    type="button"
                    aria-pressed={epKind === k}
                    onClick={() => setEpKind(k)}
                    className={cx(
                      'min-h-11 phone:min-h-10 rounded-md border px-3 text-sm font-semibold',
                      epKind === k
                        ? 'border-brass bg-panel-active text-text'
                        : 'border-line-strong bg-transparent text-text-2',
                    )}
                  >
                    {label}
                  </button>
                ))}
              </div>
              <TextField
                label={
                  epKind === 'daily'
                    ? 'Daily pattern'
                    : epKind === 'anime'
                      ? 'Anime pattern'
                      : 'Series pattern'
                }
                mono
                value={s[field]}
                onChange={(e) => edit({ [field]: e.target.value })}
                error={fieldErr(field)}
                help={
                  epKind === 'daily'
                    ? 'For talk and news shows: {Air-Date} names the episode.'
                    : epKind === 'anime'
                      ? 'For anime: {absolute:000} is the absolute episode number.'
                      : 'Series folder / season folder / file. Specials go in a Specials folder.'
                }
              />
              <div className="flex flex-wrap gap-2 phone:gap-1.5" aria-label="Insert a token">
                {[
                  'Series Title',
                  'Year',
                  'season:00',
                  'episode:00',
                  'Episode Title',
                  'Air-Date',
                  'absolute:000',
                  'Quality Full',
                  'Release Group',
                ].map((t) => (
                  <TokenChip
                    key={t}
                    token={`{${t}}`}
                    used={s[field].includes(`{${t}}`)}
                    onInsert={(tok) => edit({ [field]: s[field] + ' ' + tok })}
                  />
                ))}
              </div>
              <SelectField
                label="Files with several episodes"
                value={s.multiEpisodeStyle}
                onChange={(e) => edit({ multiEpisodeStyle: e.target.value as MM['multiEpisodeStyle'] })}
                options={[
                  { value: 'prefixedRange', label: 'Prefixed range · S01E06-E08' },
                  { value: 'extend', label: 'Extend · S01E06-07-08' },
                  { value: 'duplicate', label: 'Duplicate · S01E06.S01E07.S01E08' },
                  { value: 'repeat', label: 'Repeat · S01E06E07E08' },
                  { value: 'scene', label: 'Scene · S01E06-E07-E08' },
                  { value: 'range', label: 'Range · S01E06-08' },
                ]}
              />
              <SwitchRow
                title="Rename imported episodes"
                help="On, a file also takes its episode's new number when TMDB renumbers a season, once the change has held for half a day. Off keeps each file's own name (inside the season folder)."
                checked={s.renameEpisodes}
                onCheckedChange={(v) => edit({ renameEpisodes: v })}
              />
              <SwitchRow
                title="Dots instead of spaces"
                help="In episode file names; folders keep their spaces."
                checked={s.episodeDots}
                onCheckedChange={(v) => edit({ episodeDots: v })}
              />
            </>
          )}
        </div>
        <div className="flex flex-col gap-3 rounded-card border border-line bg-bg p-4" aria-live="polite">
          <span className="t-label">
            Live preview ·{' '}
            {kind === 'film'
              ? 'Glass Harbour'
              : {
                  series: 'Undertow S2E4',
                  daily: 'The Evening Tide 20 Nov',
                  anime: 'Kite Runner Hana 7',
                  multi: 'Paper Planets S1E6–8',
                }[epKind]}
          </span>
          <ol className="m-0 flex list-none flex-col gap-1 p-0 font-mono">
            <li className="text-sm text-text-2">▸ {root}/</li>
            {levels.map((l, i) => (
              <li
                key={i}
                className={cx(
                  i === levels.length - 1 ? 'text-[17px] font-semibold text-text' : 'text-sm text-text-2',
                  'break-all',
                )}
                style={{ paddingLeft: (i + 1) * 22 }}
              >
                └ {l}
                {i < levels.length - 1 ? '/' : ''}
              </li>
            ))}
          </ol>
          <dl className="m-0 grid grid-cols-2 gap-x-4 gap-y-1 font-mono text-xs">
            <dt className="text-muted">full path</dt>
            <dd className={cx('m-0', (preview?.length ?? 0) > 255 ? 'text-error-text' : 'text-teal')}>
              {preview?.length ?? 0} of 255 chars
            </dd>
            <dt className="text-muted">folder depth</dt>
            <dd className="m-0">{levels.length - 1}</dd>
          </dl>
          <ul className="m-0 flex list-none flex-col gap-1.5 p-0 text-[13px] leading-snug [overflow-wrap:anywhere]">
            {[...(preview?.problems ?? []), ...warnings].map((w) => (
              <li key={w} className="text-warn">
                <span aria-hidden="true">▲ </span>
                {w}
              </li>
            ))}
            {preview && preview.problems.length === 0 && warnings.length === 0 ? (
              <li className="text-ok">
                <span aria-hidden="true">✓ </span>Valid pattern. Every file gets a unique name, and Jellyfin
                and Plex can both match it.
              </li>
            ) : null}
          </ul>
        </div>
      </div>
    </SettingsGroup>
  )
}

function ImportBehaviour({
  s,
  edit,
  view,
  fieldErr,
}: {
  s: MM
  edit: (p: Partial<MM>) => void
  view: Schemas['MediaManagementView']
  fieldErr: (f: string) => string | undefined
}) {
  const qc = useQueryClient()
  const empty = useMutation({
    mutationFn: () => unwrap(api.POST('/settings/recycle-bin/empty')),
    onSuccess: () => void qc.invalidateQueries({ queryKey: filmKeys.media }),
  })
  return (
    <SettingsGroup
      id="import-behaviour"
      title="Import behaviour"
      help="What happens when a download finishes: hardlink or copy, what is checked, what is kept, and where replaced files go. Saves with Save settings."
    >
      <div className="grid gap-5 lg:grid-cols-3">
        <div className="flex flex-col gap-3 rounded-card border border-line p-4">
          <SwitchRow
            title="Hardlinks"
            help="Link the finished file into the library instead of copying it. The torrent keeps seeding from the same bytes."
            checked={s.hardlinks}
            onCheckedChange={(v) => edit({ hardlinks: v })}
          />
          <p className={cx('t-small m-0', s.hardlinks ? 'text-teal' : 'text-warn')}>
            downloads {s.hardlinks ? '══ link ══' : '── copy ──▸'} /media
          </p>
          {!view.hardlinksOk ? (
            <p className="m-0 text-[13px] text-warn">
              <span aria-hidden="true">▲ </span>Your root folders are on different filesystems; imports there
              fall back to a verified copy.
            </p>
          ) : null}
          <SelectField
            label="Propers and repacks"
            value={s.propersAndRepacks}
            onChange={(e) => edit({ propersAndRepacks: e.target.value as MM['propersAndRepacks'] })}
            options={[
              { value: 'preferAndUpgrade', label: 'Prefer and upgrade' },
              { value: 'doNotUpgrade', label: "Prefer, but don't upgrade" },
              { value: 'doNotPrefer', label: 'Treat like any release' },
            ]}
          />
        </div>
        <div className="flex flex-col gap-3 rounded-card border border-line p-4">
          <TextField
            id="recycle-bin"
            label="Recycle bin folder"
            help="Replaced files wait here. On a NAS share, use a folder name without a leading dot, such as /media/_recycle."
            mono
            value={s.recycleBin}
            onChange={(e) => edit({ recycleBin: e.target.value })}
            error={fieldErr('recycleBin')}
          />
          <TextField
            label="Empty after (days, 0 keeps forever)"
            type="number"
            value={String(s.recycleDays)}
            onChange={(e) => edit({ recycleDays: Number(e.target.value) })}
            error={fieldErr('recycleDays')}
          />
          <span className="font-mono text-xs text-text-2">
            {formatBytes(view.recycleBinBytes)} in the bin now
          </span>
          <Button
            variant="secondary"
            size="sm"
            className="self-start"
            busy={empty.isPending}
            onClick={() => empty.mutate()}
          >
            Empty now
          </Button>
          <InlineProblem error={empty.error} />
          {empty.isSuccess ? <EmptiedNote result={empty.data} /> : null}
        </div>
        <div className="flex flex-col gap-3 rounded-card border border-line p-4">
          <SwitchRow
            title="Set file permissions"
            checked={s.setPermissions}
            onCheckedChange={(v) => edit({ setPermissions: v })}
          />
          <div className="grid grid-cols-3 gap-2">
            <TextField
              label="Files"
              mono
              value={s.fileMode}
              disabled={!s.setPermissions}
              onChange={(e) => edit({ fileMode: e.target.value })}
              error={fieldErr('fileMode')}
            />
            <TextField
              label="Folders"
              mono
              value={s.folderMode}
              disabled={!s.setPermissions}
              onChange={(e) => edit({ folderMode: e.target.value })}
              error={fieldErr('folderMode')}
            />
            <TextField
              label="Group"
              mono
              value={s.group}
              disabled={!s.setPermissions}
              onChange={(e) => edit({ group: e.target.value })}
            />
          </div>
          <p className="m-0 text-[13px] text-ok">
            <span aria-hidden="true">✓ </span>
            {s.setPermissions
              ? `files ${s.fileMode} · folders ${s.folderMode}`
              : 'Files keep the permissions the import creates (644 / 755).'}
          </p>
        </div>
      </div>
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <TextField
          label="Free-space floor (GB)"
          type="number"
          value={String(s.freeSpaceFloorGb)}
          onChange={(e) => edit({ freeSpaceFloorGb: Number(e.target.value) })}
          error={fieldErr('freeSpaceFloorGb')}
          help="Grabs and imports stop below this."
        />
        <TextField
          label="Sample size (MB)"
          type="number"
          value={String(s.sampleSizeMb)}
          onChange={(e) => edit({ sampleSizeMb: Number(e.target.value) })}
          error={fieldErr('sampleSizeMb')}
          help="Smaller videos count as samples."
        />
        <TextField
          label="Minimum seeders"
          type="number"
          value={String(s.minSeeders)}
          onChange={(e) => edit({ minSeeders: Number(e.target.value) })}
          error={fieldErr('minSeeders')}
        />
        <TextField
          label="Usenet retention (days, 0 = unlimited)"
          type="number"
          value={String(s.retentionDays)}
          onChange={(e) => edit({ retentionDays: Number(e.target.value) })}
          error={fieldErr('retentionDays')}
        />
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <SwitchRow
          title="Block burned-in subtitles"
          help="Rejects releases with hardcoded subtitles."
          checked={s.blockHardSubs}
          onCheckedChange={(v) => edit({ blockHardSubs: v })}
        />
        <div className="flex flex-col gap-2">
          <SwitchRow
            title="Import extra files"
            help="Subtitles and .nfo files next to the video."
            checked={s.importExtras}
            onCheckedChange={(v) => edit({ importExtras: v })}
          />
          <TextField
            label="Extra file extensions"
            mono
            value={s.extraExtensions}
            disabled={!s.importExtras}
            onChange={(e) => edit({ extraExtensions: e.target.value })}
          />
        </div>
      </div>
      <div className="flex flex-col gap-2 border-t border-line pt-4">
        <SegmentedControl
          label="Found on disk"
          items={[
            { value: 'off', label: 'Off' },
            { value: 'ask', label: 'Ask me' },
            { value: 'automatic', label: 'Automatic' },
          ]}
          value={s.foundOnDisk ?? 'ask'}
          onChange={(v) => edit({ foundOnDisk: v })}
        />
        <p className="t-small m-0 max-w-[72ch]">
          Folders and loose files in your root folders that no title owns. Ask me lists them under{' '}
          <Link to="/library/found" className="text-brass underline underline-offset-2">
            Found on disk
          </Link>{' '}
          with a suggested match. Automatic also adds the sure ones, and never moves a file. Off doesn't look.
        </p>
      </div>
    </SettingsGroup>
  )
}

/**
 * A folder's path that wraps after a "/" (item 84: "/m ed i a/" broke
 * letter by letter), and anywhere only inside a very long name.
 */
function PathText({ path }: { path: string }) {
  const parts = path.split('/')
  return (
    <span className="[overflow-wrap:anywhere]">
      {parts.map((p, i) => (
        <span key={i}>
          {p}
          {i < parts.length - 1 ? (
            <>
              /<wbr />
            </>
          ) : null}
        </span>
      ))}
    </span>
  )
}
