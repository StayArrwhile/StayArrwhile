import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import {
  filmHistoryQuery,
  filmKeys,
  profilesQuery,
  releasesQuery,
  useGrab,
  type Decision,
  type FilmDetail,
} from '@/api/films'
import { artistHistoryQuery } from '@/api/music'
import {
  seriesHistoryQuery,
  seriesKeys,
  seriesReleasesQuery,
  useGrabSeries,
  type SeriesDetail,
} from '@/api/series'
import { buttonClass, cx } from '@/components/primitives'
import { Pill, Skeleton, SwitchLine } from '@/components/v2'
import { eventWord, eventWords, historyTone } from '@/features/films/filmStatus'
import { useClock } from '@/features/library/LibraryRows'
import { trackMatch } from '@/features/music/artistWords'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { useShell } from '@/features/shell/ShellContext'
import { historyDetail } from '@/features/subtitles/words'
import { ReleaseTable } from './ReleaseTable'
import type { ManualPick } from './Episodes'
import { stamp } from './titleWords'

type Releases = {
  decisions: Decision[]
  indexers: Array<{
    indexerId: number
    indexer: string
    error?: string
    skipped?: string
    tookMs: number
    count: number
  }>
}

/**
 * The interactive search's frame: its heading, the indexers that answered,
 * the table and its footnote. A film's, a series' and (v0.3.3) an album's
 * Releases tab.
 */
export function ReleaseSearch({
  what,
  query,
  data,
  searching,
  fetching,
  error,
  onSearch,
  grabbing,
  grabbedGuid,
  onGrab,
  into,
  profile,
  idle,
  headingId = 'search-h',
}: {
  /** "Northlight (2024)", "Undertow · Season 2". */
  what: string
  query?: string
  data?: Releases
  searching: boolean
  fetching: boolean
  error: unknown
  onSearch: () => void
  grabbing?: string
  grabbedGuid: string | null
  onGrab: (d: Decision) => void
  /** Where a grab is imported to. */
  into: string
  /** The profile behind the scores; `kind: 'music'` for a music profile. */
  profile?: { id: number; name: string; kind?: 'music' }
  /** Shown before anything has been searched. */
  idle: string
  /** The heading's id (an album's search keeps the #album-search-h it had). */
  headingId?: string
}) {
  const { now } = useShell()
  const [showRejected, setShowRejected] = useState(true)
  const decisions = data?.decisions ?? []
  const best = decisions.find((d) => d.recommended)
  const accepted = decisions.filter((d) => d.rejections.length === 0).length
  // Off, "Show rejected" hides the rejected ones: every acceptable release
  // stays, not only the recommended one (138 W2-4).
  const shown = showRejected ? decisions : decisions.filter((d) => d.rejections.length === 0)
  const allRejected =
    decisions.length > 0 && shown.length === 0
      ? `All ${decisions.length} releases are rejected. Switch on Show rejected to see why.`
      : undefined
  const answered = data?.indexers.filter((i) => !i.error && !i.skipped).length ?? 0
  return (
    <section aria-labelledby={headingId} className="flex min-w-0 flex-col gap-4">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="flex min-w-0 flex-col gap-1">
          <h2 id={headingId} className="t-section m-0">
            Interactive search
          </h2>
          <p className="t-small m-0" role="status">
            {fetching
              ? `Asking every indexer for ${what}…`
              : data
                ? `${what}${query ? ` · ${query}` : ''} · ${answered} of ${data.indexers.length} indexers answered`
                : idle}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <SwitchLine checked={showRejected} onCheckedChange={setShowRejected} title="Show rejected" />
          <button
            type="button"
            onClick={onSearch}
            disabled={fetching}
            aria-busy={fetching || undefined}
            className={buttonClass(data ? 'secondary' : 'primary', 'md', 'rounded-control')}
          >
            {data ? 'Search again' : 'Search now'}
          </button>
        </div>
      </div>

      {data && data.indexers.length > 0 ? (
        <ul className="m-0 flex list-none flex-wrap gap-2 p-0">
          {data.indexers.map((ix) => (
            <li
              key={ix.indexerId}
              className="flex items-center gap-2 rounded-chip border border-line bg-panel px-2.5 py-1.5 text-[13px]"
            >
              <span className="font-semibold text-text">{ix.indexer}</span>
              <span className={ix.error ? 'text-error-text' : ix.skipped ? 'text-warn' : 'text-ok'}>
                {ix.error
                  ? `✕ ${ix.error}`
                  : ix.skipped
                    ? `▲ skipped · ${ix.skipped}`
                    : `● ${ix.tookMs} ms · ${ix.count} results`}
              </span>
            </li>
          ))}
        </ul>
      ) : data ? (
        <p className="m-0 text-sm text-warn">
          <span aria-hidden="true">▲ </span>No indexers are set up for searching.{' '}
          <Link to="/indexers">Add an indexer</Link>
        </p>
      ) : null}

      {grabbedGuid ? (
        <div
          role="status"
          className="flex flex-wrap items-center gap-3 rounded-card border border-ok bg-panel px-4 py-3"
        >
          <Pill tone="ok">Grabbed</Pill>
          <span className="text-sm">
            Sent to the download client. It will be imported into{' '}
            <span className="font-mono text-[13px]">{into}</span> when it is done.
          </span>
          <Link to="/activity" className="text-sm font-semibold">
            Watch in Activity
          </Link>
        </div>
      ) : null}
      <InlineProblem error={error} />

      {searching || data ? (
        <ReleaseTable
          decisions={shown}
          loading={fetching}
          now={now}
          grabbing={grabbing}
          grabbedGuid={grabbedGuid}
          onGrab={onGrab}
          empty={allRejected}
        />
      ) : null}
      {data ? (
        <div className="t-small flex flex-wrap items-center justify-between gap-3">
          <span>
            {showRejected
              ? `${decisions.length} releases · ${best ? 1 : 0} recommended · ${decisions.length - accepted} rejected · sorted by decision, then score`
              : `${shown.length} shown · ${decisions.length - shown.length} hidden`}
          </span>
          {profile ? (
            <Link to="/profiles" search={{ id: profile.id, kind: profile.kind }}>
              Why these scores? Open profile {profile.name}
            </Link>
          ) : null}
        </div>
      ) : null}
    </section>
  )
}

/** A film's Releases tab: the interactive search with every rejection reason. */
export function FilmReleases({ film }: { film: FilmDetail }) {
  const qc = useQueryClient()
  const [searching, setSearching] = useState(false)
  const [grabbedGuid, setGrabbedGuid] = useState<string | null>(null)
  const releases = useQuery(releasesQuery(film.id, searching))
  const { data: profiles } = useQuery(profilesQuery)
  const grab = useGrab(film.id)
  const profile = profiles?.find((p) => p.id === film.profileId)
  return (
    <ReleaseSearch
      what={`${film.title}${film.year ? ` (${film.year})` : ''}`}
      query={`TMDB ${film.tmdbId}`}
      data={releases.data}
      searching={searching}
      fetching={searching && (releases.isPending || releases.isFetching)}
      error={grab.error ?? releases.error}
      onSearch={() => {
        // Search again always asks the indexers: results kept from before the
        // tab was left are marked stale, so enabling the search fetches them anew.
        if (searching || releases.data) void qc.invalidateQueries({ queryKey: filmKeys.releases(film.id) })
        setSearching(true)
        setGrabbedGuid(null)
      }}
      grabbing={grab.isPending ? grab.variables?.guid : undefined}
      grabbedGuid={grabbedGuid}
      onGrab={(d) =>
        grab.mutate(
          { guid: d.candidate.guid, indexerId: d.candidate.indexerId },
          { onSuccess: () => setGrabbedGuid(d.candidate.guid) },
        )
      }
      into={film.path}
      profile={profile ? { id: profile.id ?? 0, name: profile.name } : undefined}
      idle="Search every indexer and see why each release would be grabbed or rejected."
    />
  )
}

/** A series' Releases tab: the same search, for a season or one episode. */
export function SeriesReleases({
  series,
  pick,
  onPick,
}: {
  series: SeriesDetail
  /** What to search for (chosen on the Episodes tab, or here). */
  pick: ManualPick | null
  onPick: (pick: ManualPick) => void
}) {
  const qc = useQueryClient()
  const [grabbedGuid, setGrabbedGuid] = useState<string | null>(null)
  const what = pick ? { season: pick.season, episodeId: pick.episodeId } : null
  const releases = useQuery(seriesReleasesQuery(series.id, what))
  const { data: profiles } = useQuery(profilesQuery)
  const grab = useGrabSeries(series.id)
  const profile = profiles?.find((p) => p.id === series.profileId)
  const seasons = series.seasons.filter((s) => s.number > 0 && s.episodes > 0)
  const latest = seasons.at(-1)?.number ?? 1
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2" role="group" aria-label="Search a season">
        <span className="t-label">Search a season</span>
        {[...seasons].reverse().map((s) => {
          const on = pick?.season === s.number && !pick.episodeId
          return (
            <button
              key={s.number}
              type="button"
              aria-pressed={on}
              onClick={() => {
                setGrabbedGuid(null)
                onPick({ season: s.number, label: `Season ${s.number}` })
              }}
              className={cx(
                buttonClass(on ? 'quiet' : 'ghost', 'sm', 'rounded-control border-line-strong'),
                on && 'shadow-[inset_0_-2px_0_var(--brass)]',
              )}
            >
              Season {s.number}
            </button>
          )
        })}
      </div>
      <ReleaseSearch
        what={`${series.title} · ${pick?.label ?? `Season ${latest}`}`}
        data={pick ? releases.data : undefined}
        searching={!!pick}
        fetching={!!pick && (releases.isPending || releases.isFetching)}
        error={grab.error ?? releases.error}
        onSearch={() => {
          setGrabbedGuid(null)
          if (!pick) {
            onPick({ season: latest, label: `Season ${latest}` })
            return
          }
          void qc.invalidateQueries({
            queryKey: seriesKeys.releases(series.id, `${pick.season ?? ''}:${pick.episodeId ?? ''}`),
          })
        }}
        grabbing={grab.isPending ? grab.variables?.guid : undefined}
        grabbedGuid={grabbedGuid}
        onGrab={(d) =>
          grab.mutate(
            { guid: d.candidate.guid, indexerId: d.candidate.indexerId },
            { onSuccess: () => setGrabbedGuid(d.candidate.guid) },
          )
        }
        into={series.path}
        profile={profile ? { id: profile.id ?? 0, name: profile.name } : undefined}
        idle="Pick a season, or an episode on the Episodes tab, to see every release and why it would be grabbed or rejected."
      />
    </div>
  )
}

/**
 * A title's History tab. A title brought over from Radarr or Sonarr says
 * so ("Imported from Sonarr on 21 Nov") instead of "nothing has happened".
 * An artist's (v0.3.3) names each event's album, and how many of its
 * tracks matched on import.
 */
export function HistoryTab({
  kind,
  id,
  title,
}: {
  kind: 'film' | 'series' | 'artist'
  id: number
  title: string
}) {
  const clock = useClock()
  const film = useQuery({ ...filmHistoryQuery(id), enabled: kind === 'film' })
  const series = useQuery({ ...seriesHistoryQuery(id), enabled: kind === 'series' })
  const artist = useQuery({ ...artistHistoryQuery(id), enabled: kind === 'artist' })
  const q = kind === 'film' ? film : kind === 'series' ? series : artist
  // "Undertow S02E04" → "S02E04"; "The Northern Arc · Glass Weather" → "Glass Weather".
  const part = (t: string) => t.replace(kind === 'artist' ? `${title} · ` : `${title} `, '')
  const day = (ms: number) =>
    new Intl.DateTimeFormat('en-GB', {
      day: 'numeric',
      month: 'short',
      year: 'numeric',
      timeZone: clock.timeZone,
    }).format(ms)
  return (
    <section aria-labelledby="hist-h" className="flex min-w-0 flex-col gap-3">
      <h2 id="hist-h" className="t-section m-0">
        History
      </h2>
      {q.error ? (
        <ErrorPanel error={q.error} onRetry={() => void q.refetch()} />
      ) : !q.data ? (
        <div aria-busy="true">
          <span className="sr-only" role="status">
            Loading history…
          </span>
          <Skeleton shape="text" lines={3} />
        </div>
      ) : q.data.length === 0 ? (
        <p className="t-small m-0">
          Nothing has happened to {title} yet. Grabs, imports, upgrades and removals are listed here as they
          happen.
        </p>
      ) : (
        <ol className="m-0 flex list-none flex-col p-0">
          {q.data.map((h) =>
            h.event === 'migrated' ? (
              <li
                key="origin"
                data-history="migrated"
                className="flex flex-wrap items-center gap-x-3.5 gap-y-1.5 border-b border-row-rule py-3"
              >
                <Pill tone="idle" symbol="●">
                  {eventWords.migrated}
                </Pill>
                <span className="text-[15px]">
                  Imported from {typeof h.data.app === 'string' ? h.data.app : 'another app'} on {day(h.at)}
                </span>
              </li>
            ) : (
              <li
                key={h.id}
                className="grid grid-cols-1 gap-x-4 gap-y-1.5 border-b border-row-rule py-3 phone:grid-cols-[150px_minmax(0,1fr)]"
              >
                <span className="t-small pt-0.5">{stamp(h.at, clock)}</span>
                <span className="flex min-w-0 flex-col gap-1.5">
                  <span className="flex flex-wrap items-center gap-2.5">
                    <Pill tone={historyTone(h.event, h.data)}>{eventWord(h)}</Pill>
                    {kind !== 'film' && h.itemTitle ? (
                      <span className="text-sm font-semibold">{part(h.itemTitle)}</span>
                    ) : null}
                    <span className="t-small">
                      {[
                        historyDetail(h),
                        typeof h.data.method === 'string' ? h.data.method : '',
                        kind === 'artist' ? trackMatch(h.data) : '',
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </span>
                  </span>
                  {h.sourceTitle ? (
                    <span className="font-mono text-xs text-text-2 [overflow-wrap:anywhere]">
                      {h.sourceTitle}
                    </span>
                  ) : null}
                </span>
              </li>
            ),
          )}
        </ol>
      )}
    </section>
  )
}
