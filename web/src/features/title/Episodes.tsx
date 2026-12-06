import { useQuery } from '@tanstack/react-query'
import { useId, useMemo, useState } from 'react'
import { urlBase } from '@/api/client'
import { imageUrl, profilesQuery } from '@/api/films'
import { schedulesQuery } from '@/api/queries'
import {
  episodesQuery,
  useFollowSeason,
  useSeriesSearch,
  type Episode,
  type SeriesDetail,
} from '@/api/series'
import type { TitleDetail } from '@/api/titles'
import { buttonClass, SearchIcon, SegmentedProgress } from '@/components/primitives'
import {
  EpisodeRow,
  NextEpisode,
  Pill,
  SeasonFacts,
  seasonTabId,
  SeasonPicker,
  Skeleton,
  type CopyFact,
} from '@/components/v2'
import { useClock } from '@/features/library/LibraryRows'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { useShell } from '@/features/shell/ShellContext'
import { formatBytes } from '@/lib/format'
import { EpisodeFit } from './FitSection'
import { qualityWords } from '@/lib/qualityWords'
import { seasonFacts, subtitleLanguages } from './seasonFacts'
import {
  copyFacts,
  copySource,
  episodeDay,
  episodeLine,
  episodeStanding,
  isFullCopy,
  longDate,
  openingSeason,
  seasonCard,
  seasonName,
  seasonOrder,
  seasonSummary,
  shortEpisode,
  type Clock,
} from './titleWords'

/** What is being searched for by hand: a season or one episode. */
export interface ManualPick {
  season?: number
  episodeId?: number
  label: string
}

function nextNote(series: SeriesDetail, next: Episode, profile: string | undefined, rssMin: number): string {
  if (!next.monitored || !series.monitored) return "It isn't followed, so nothing will be picked up for it."
  return `It will be picked up automatically when it airs: the RSS sync looks every ${rssMin} minutes${
    profile ? `, for a release ${profile} accepts` : ''
  }.`
}

/**
 * A series' Episodes, for those who may open Series: the next episode
 * first, then the season picker, then the season's episodes as rows that
 * open for the synopsis and the file's facts (field notes F24).
 */
export function LibraryEpisodes({
  t,
  series,
  onManual,
}: {
  t: TitleDetail
  series: SeriesDetail
  /** Owners and admins: search releases for a season or an episode (opens the Releases tab). */
  onManual?: (pick: ManualPick) => void
}) {
  const { admin } = useShell()
  const base = urlBase()
  const clock = useClock()
  const pickerId = useId()
  const panelId = `${pickerId}-panel`
  const episodes = useQuery(episodesQuery(series.id))
  const { data: profiles } = useQuery({ ...profilesQuery, enabled: admin })
  const { data: schedules } = useQuery({ ...schedulesQuery, enabled: admin })
  const search = useSeriesSearch(series.id)
  const followSeason = useFollowSeason(series.id)
  const seasons = useMemo(
    () => seasonOrder(series.seasons.filter((s) => s.number > 0 || s.episodes > 0)),
    [series.seasons],
  )
  const [season, setSeason] = useState(() => openingSeason(seasons))
  const [open, setOpen] = useState<number | null>(null)
  const current = seasons.find((s) => s.number === season) ?? seasons[0]
  const eps = useMemo(
    () => (episodes.data ?? []).filter((e) => e.seasonNumber === season),
    [episodes.data, season],
  )
  const moving = (n: number) =>
    (episodes.data ?? []).filter((e) => e.seasonNumber === n && e.state === 'downloading').length
  const cards = seasons.map((s) => seasonCard(s, moving(s.number)))
  const profile = profiles?.find((p) => p.id === series.profileId)
  const rss = schedules?.find((s) => s.kind === 'rss_sync')
  const next = series.next
  const name = seasonName(season)
  const missing = current?.missing ?? 0
  // Nothing is "missing" from a season nobody follows: say that, not "nothing is missing".
  const notFollowed =
    !!current && !current.monitored && missing === 0 && eps.length > 0 && current.onDisk < eps.length
  // What the season's files share is said once, above the list (item 103).
  const shared = useMemo(() => seasonFacts(eps), [eps])
  const anyFile = eps.some((e) => !!e.file)
  const heading = [
    seasonSummary(eps),
    anyFile && profile?.upgradeAllowed && series.profileCutoff && !current?.cutoffMet
      ? `upgrading to ${qualityWords(series.profileCutoff)}`
      : '',
    current && current.sizeOnDisk > 0 ? formatBytes(current.sizeOnDisk) : '',
  ]
    .filter(Boolean)
    .join(' · ')

  return (
    <div className="flex min-w-0 flex-col gap-5">
      {next ? (
        <NextEpisode
          when={episodeDay(next, clock)}
          title={`Next: ${shortEpisode(next.label)} · ${next.title || 'to be announced'}`}
          note={
            admin
              ? nextNote(series, next, profile?.name, rss ? Math.round(rss.intervalS / 60) : 15)
              : next.monitored && series.monitored
                ? 'It will be picked up automatically when it airs.'
                : undefined
          }
        />
      ) : series.status === 'ended' ? (
        <NextEpisode
          ended
          when="Ended"
          title={t.lastAired ? `The last episode aired on ${longDate(t.lastAired)}` : 'This series is over'}
        />
      ) : (
        <NextEpisode
          ended
          when="No date yet"
          title="No episode is announced"
          note="The daily refresh picks new ones up from TMDB."
        />
      )}

      {seasons.length > 0 ? (
        <SeasonPicker id={pickerId} seasons={cards} value={season} onChange={setSeason} panelId={panelId} />
      ) : null}

      <section
        id={panelId}
        role="tabpanel"
        aria-labelledby={seasonTabId(pickerId, season)}
        className="flex min-w-0 flex-col gap-1"
      >
        <div className="flex flex-wrap items-center gap-x-3.5 gap-y-2">
          <h2 className="t-section m-0">{name}</h2>
          {heading ? <span className="t-small min-w-0">{heading}</span> : null}
          {admin ? (
            <span className="ml-auto flex flex-wrap items-center gap-2.5">
              {missing > 0 ? (
                <button
                  type="button"
                  disabled={search.isPending}
                  onClick={() => search.mutate({ season })}
                  className={buttonClass('secondary', 'sm', 'rounded-control')}
                >
                  {search.isSuccess && search.variables?.season === season
                    ? '✓ Search queued'
                    : `Search ${name.toLowerCase()}`}
                </button>
              ) : eps.length > 0 ? (
                // In place of a dimmed button: why there is nothing to do.
                notFollowed ? (
                  // The series is followed and this season isn't: the step is here.
                  series.monitored ? (
                    <button
                      type="button"
                      disabled={followSeason.isPending}
                      onClick={() => followSeason.mutate({ season, on: true })}
                      className={buttonClass('secondary', 'sm', 'rounded-control')}
                    >
                      Follow {name.toLowerCase()}
                    </button>
                  ) : null
                ) : (
                  <span className="t-small max-w-[300px] text-right" data-nothing-missing="">
                    Nothing is missing from {name.toLowerCase()}, so there is nothing to search for.
                  </span>
                )
              ) : null}
            </span>
          ) : null}
        </div>
        {notFollowed ? (
          <p className="t-small m-0" data-not-followed="">
            {name} isn’t followed, so nothing is searched for.
          </p>
        ) : null}
        <InlineProblem error={search.error ?? followSeason.error} />
        {episodes.isSuccess ? (
          <SeasonFacts lead={shared.lead} facts={shared.facts} languages={shared.languages} />
        ) : null}
        {episodes.isError ? (
          <ErrorPanel error={episodes.error} onRetry={() => void episodes.refetch()} />
        ) : episodes.isPending ? (
          <div aria-busy="true" className="py-3">
            <span className="sr-only" role="status">
              Loading episodes…
            </span>
            <Skeleton shape="text" lines={4} />
          </div>
        ) : eps.length === 0 ? (
          <p className="t-small m-0 py-4">TMDB lists no episodes for {name.toLowerCase()} yet.</p>
        ) : (
          <ul className="m-0 list-none p-0">
            {eps.map((e) => (
              <EpisodeItem
                key={e.id}
                e={e}
                clock={clock}
                still={imageUrl(base, 'w342', e.stillPath || undefined)}
                backdrop={imageUrl(base, 'w780', t.backdropPath || undefined)}
                differs={shared.differs.get(e.id)}
                anime={series.seriesType === 'anime'}
                series={series.title}
                open={open === e.id}
                onToggle={() => setOpen(open === e.id ? null : e.id)}
                onManual={
                  admin && onManual
                    ? () => onManual({ episodeId: e.id, label: shortEpisode(e.label) })
                    : undefined
                }
              />
            ))}
          </ul>
        )}
        {admin && onManual && eps.length > 0 ? (
          <p className="m-0 pt-2">
            <button
              type="button"
              onClick={() => onManual({ season, label: name })}
              className={buttonClass('ghost', 'sm', 'rounded-control border-line-strong')}
            >
              Search releases for {name.toLowerCase()} by hand
            </button>
          </p>
        ) : null}
      </section>
    </div>
  )
}

function EpisodeItem({
  e,
  clock,
  still,
  backdrop,
  differs,
  anime,
  series,
  open,
  onToggle,
  onManual,
}: {
  e: Episode
  clock: Clock
  still?: string
  backdrop?: string
  /** What sets its file apart from the season's (item 103). */
  differs?: string
  /** Anime: the absolute number rides with the date (#19), as releases name it. */
  anime?: boolean
  /** The series' title, for the Replace dialog. */
  series?: string
  open: boolean
  onToggle: () => void
  onManual?: () => void
}) {
  const d = e.download
  const copy = e.copy ?? null
  // What the file is, in words, first: the row itself says only what differs.
  const langs = copy ? subtitleLanguages(e) : []
  const facts: CopyFact[] = [
    ...(e.file?.quality
      ? [{ label: 'Quality', value: `${qualityWords(e.file.quality)} (${e.file.quality})` }]
      : []),
    ...(copy?.videoCodec ? [{ label: 'Video', value: [copy.videoCodec, ...copy.hdr].join(' · ') }] : []),
    ...(copy?.audio ? [{ label: 'Audio', value: copy.audio }] : []),
    ...(langs.length > 0
      ? [{ label: `Subtitles (${langs.length})`, value: langs.join(', '), wide: true }]
      : []),
    ...(copy ? copyFacts(copy, clock) : []),
  ]
  if (copy && isFullCopy(copy) && copy.releaseGroup) {
    // An episode's score rides with its group, as in the proposal.
    const i = facts.findIndex((f) => f.label === 'Release group')
    if (i >= 0) facts[i] = { label: 'Release group · score', value: `${copy.releaseGroup} · ${copy.score}` }
  }
  const source = copy ? copySource(copy) : undefined
  return (
    <EpisodeRow
      number={e.episodeNumber}
      title={e.title || 'To be announced'}
      still={still}
      backdrop={backdrop}
      line={[
        anime && e.absoluteNumber > 0 ? `#${e.absoluteNumber}` : '',
        episodeLine(e, clock),
        e.file?.fit ? "▲ Doesn't fit" : '',
      ]
        .filter(Boolean)
        .join(' · ')}
      status={episodeStanding(e, clock)}
      progress={
        e.state === 'downloading' && d ? (
          <span className="flex w-full max-w-[220px] flex-col gap-1">
            <SegmentedProgress value={d.progress} segments={16} height={5} decorative />
            <span className="t-readout text-text-2">
              {[
                d.speedBps > 0 ? `${formatBytes(d.speedBps)}/s` : '',
                d.etaS > 0 ? `${Math.ceil(d.etaS / 60)} min left` : '',
              ]
                .filter(Boolean)
                .join(' · ')}
            </span>
          </span>
        ) : undefined
      }
      differs={differs}
      overview={e.overview || undefined}
      upcoming={e.state === 'unaired' || e.state === 'armed'}
      open={open}
      onToggle={onToggle}
      actions={
        onManual ? (
          <button
            type="button"
            aria-label={`Search releases for episode ${e.episodeNumber}, ${e.title}`}
            onClick={onManual}
            className="flex h-11 w-11 flex-none items-center justify-center rounded-control border border-line-strong bg-transparent text-text hover:bg-panel-active phone:h-10 phone:w-10"
          >
            <SearchIcon size={15} />
          </button>
        ) : undefined
      }
    >
      {facts.length > 0 ? (
        <dl className="m-0 grid grid-cols-1 gap-x-6 gap-y-3.5 phone:grid-cols-3">
          {facts.map((f) => (
            <div key={f.label} className={f.wide ? 'min-w-0 phone:col-span-3' : 'min-w-0'}>
              <dt className="t-label">{f.label}</dt>
              <dd
                className={
                  'm-0 mt-1 [overflow-wrap:anywhere] ' +
                  (f.mono ? 'font-mono text-[13px] leading-normal' : 'text-[15px] font-medium leading-snug')
                }
              >
                {f.value}
              </dd>
            </div>
          ))}
        </dl>
      ) : !e.file ? (
        <p className="t-small m-0">
          {e.state === 'wanted'
            ? 'It has aired and isn’t here yet: it is being looked for.'
            : e.state === 'unmonitored'
              ? 'It isn’t followed, so nothing looks for it.'
              : e.state === 'downloading'
                ? 'It is on its way.'
                : 'It hasn’t aired yet.'}
        </p>
      ) : null}
      <EpisodeFit e={e} series={series ?? ''} />
      {source ? (
        <p className="t-small m-0">
          <Pill tone={source.tone} className="mr-2 align-middle">
            {copy?.factsFrom === 'import' ? 'From the old app' : 'From the release name'}
          </Pill>
          {source.text}
        </p>
      ) : null}
    </EpisodeRow>
  )
}

/**
 * A series' seasons for someone without the Series page (Discover only),
 * or for a series that isn't in the library: each season with what the
 * library has of it. Asking for seasons is the Add dialog's.
 */
export function SeasonsList({ t }: { t: TitleDetail }) {
  const rows = [...t.seasons].reverse()
  if (rows.length === 0 && !t.specials) {
    return <p className="t-small m-0">TMDB lists no seasons for this series yet.</p>
  }
  const all = t.specials ? [...rows, t.specials] : rows
  return (
    <section aria-labelledby="seasons-h" className="flex min-w-0 flex-col gap-3">
      <h2 id="seasons-h" className="t-section m-0">
        Seasons
      </h2>
      <ul className="m-0 flex list-none flex-col p-0">
        {all.map((s) => {
          const full = s.episodes > 0 && s.onDisk >= s.episodes
          const state = full
            ? { tone: 'ok' as const, text: 'Here' }
            : s.onDisk > 0
              ? { tone: 'progress' as const, text: `${s.onDisk} of ${s.episodes} here` }
              : s.requested
                ? { tone: 'progress' as const, text: 'Asked' }
                : s.followed
                  ? { tone: 'warn' as const, text: 'Wanted' }
                  : { tone: 'idle' as const, text: 'Not here' }
          return (
            <li
              key={s.number}
              className="flex min-h-12 flex-wrap items-center gap-x-3.5 gap-y-1 border-b border-row-rule py-2.5"
            >
              <span className="text-[15px] font-semibold">{s.name || seasonName(s.number)}</span>
              <span className="t-small">
                {s.episodes} episode{s.episodes === 1 ? '' : 's'}
                {s.airDate ? ` · from ${longDate(s.airDate)}` : ''}
              </span>
              <Pill tone={state.tone} className="ml-auto">
                {state.text}
              </Pill>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
