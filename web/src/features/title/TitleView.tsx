import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
import { urlBase } from '@/api/client'
import { filmQuery, imageUrl, profilesQuery, useFilmJob } from '@/api/films'
import { seriesQuery, useRefreshSeries, useSeriesSearch } from '@/api/series'
import { foundForTitleQuery, useAddFound } from '@/api/found'
import { playTitleQuery } from '@/api/household'
import { itemSubtitlesQuery, useSearchSubtitles } from '@/api/subtitles'
import type { TitleDetail } from '@/api/titles'
import { kindPage } from '@/app/pages'
import { Button, buttonClass, ChevronLeft, cx } from '@/components/primitives'
import { Hero, Menu, MetaChips, PageTabs, Pill, TitleLockup, type MenuItem } from '@/components/v2'
import { AddButton } from '@/features/add/AddButton'
import { AddDialog } from '@/features/add/AddDialog'
import { TitleAction } from '@/features/discover/TitleAction'
import { TitleTabLink } from '@/features/discover/TitleLink'
import { useAsking } from '@/features/discover/useAsking'
import { askVerb, titleKey } from '@/features/discover/words'
import { EditSeries } from '@/features/series/EditSeries'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { PlayButton } from '@/features/shell/PlayButton'
import { useShell } from '@/features/shell/ShellContext'
import { SubtitlesPanel } from '@/features/subtitles/SubtitlesPanel'
import { POSTER } from '@/lib/viewTransition'
import { EditFilm } from './EditFilm'
import { LibraryEpisodes, SeasonsList, type ManualPick } from './Episodes'
import {
  CastSection,
  CollectionSection,
  CopySection,
  DetailsSection,
  MoreLikeThis,
  StandingSection,
} from './Overview'
import { baseTab, tabOf, tabsFor, type TitleTab } from './titlePaths'
import { RemoveDialog } from './RemoveDialog'
import { ServerLinks } from './ServerLinks'
import { heroStanding, metaFacts } from './titleWords'
import { FilmReleases, HistoryTab, SeriesReleases } from './Tools'
import { FilmFitSection, SeriesFitSection } from './FitSection'

/**
 * A title's page (v0.3.2: field notes F24; F25 decision 3). One page for
 * every title, in the library or not: a hero you can read over any
 * backdrop with exactly one primary action (cream Play, or brass Add or
 * Ask), then the page in a fixed order. The owner's tools (Releases,
 * Subtitles, History) are tabs with their own addresses; the household
 * sees none of them.
 *
 * `sheet`: opened over the page it was opened from, in place of its own.
 */
export function TitleView({ t, tab: asked, sheet }: { t: TitleDetail; tab?: string; sheet: boolean }) {
  const { admin, canSee } = useShell()
  const { autoApprove, today, noneLeft } = useAsking()
  const base = urlBase()
  const navigate = useNavigate()
  const isSeries = t.kind === 'series'
  const lib = t.library && t.itemId > 0
  const film = useQuery({ ...filmQuery(t.itemId), enabled: lib && !isSeries })
  const series = useQuery({ ...seriesQuery(t.itemId), enabled: lib && isSeries })
  const { data: profiles } = useQuery({ ...profilesQuery, enabled: admin && lib })
  const { data: subs } = useQuery(itemSubtitlesQuery(t.kind, t.itemId, admin && lib))
  // v0.4.1 (item 97): a title not in the library whose files are on disk
  // is added from there (Add from disk), never searched for again.
  const { data: onDisk } = useQuery({
    ...foundForTitleQuery(isSeries ? 'tv' : 'film', t.tmdbId),
    enabled: admin && !lib && t.tmdbId > 0,
  })
  const addFound = useAddFound()
  // Item 105: files on disk that aren't in the library may still play on
  // the media server; say so ("● On Plex") with the link there.
  const { data: elsewhere } = useQuery({
    ...playTitleQuery(isSeries ? 'series' : 'film', t.tmdbId, t.title, t.year),
    enabled: !!onDisk,
  })

  const tabs = tabsFor(t.kind, admin, lib)
  const first = baseTab(t.kind)
  const want = tabOf(t.kind, asked)
  const tab: TitleTab = tabs.some((x) => x.value === want) ? want : first
  const goTab = (to: TitleTab) => {
    const isBase = to === first
    const params = { kind: t.kind, tmdbId: String(t.tmdbId) }
    const target = isBase
      ? ({ to: '/title/$kind/$tmdbId', params } as const)
      : ({ to: '/title/$kind/$tmdbId/$tab', params: { ...params, tab: to } } as const)
    if (sheet) {
      void navigate({
        to: '.',
        search: (prev: Record<string, unknown>) => ({
          ...prev,
          sheet: titleKey(t.kind, t.tmdbId),
          tab: isBase ? undefined : to,
        }),
        mask: { ...target, unmaskOnReload: true },
        replace: true,
        resetScroll: false,
      })
    } else {
      void navigate({ ...target, replace: true, resetScroll: false })
    }
  }

  // The owner's tools, behind More.
  const filmSearch = useFilmJob('search')
  const filmRefresh = useFilmJob('refresh')
  const seriesSearch = useSeriesSearch(t.itemId)
  const seriesRefresh = useRefreshSeries()
  const subSearch = useSearchSubtitles()
  const [edit, setEdit] = useState<false | 'edit' | 'remove'>(false)
  const [moreSeasons, setMoreSeasons] = useState(false)
  const [pick, setPick] = useState<ManualPick | null>(null)
  const [notice, setNotice] = useState('')
  const said = (words: string) => ({ onSuccess: () => setNotice(words) })
  const hasFiles = isSeries ? (series.data?.files ?? 0) > 0 : !!film.data?.file
  const nothingMissing = isSeries && series.data?.missing === 0
  const menu: MenuItem[] =
    admin && lib
      ? [
          { label: 'Search releases', onSelect: () => goTab('releases') },
          {
            label: 'Automatic search',
            note: nothingMissing ? 'Nothing is missing, so there is nothing to search for' : undefined,
            disabled: nothingMissing,
            onSelect: () =>
              isSeries
                ? seriesSearch.mutate({}, said('The search for what is missing is queued.'))
                : filmSearch.mutate(t.itemId, said('The search is queued.')),
          },
          ...(subs?.assignment.profile && hasFiles
            ? [
                {
                  label: 'Search subtitles',
                  onSelect: () =>
                    subSearch.mutate({ kind: t.kind, id: t.itemId }, said('The subtitle search is queued.')),
                },
              ]
            : []),
          { label: 'Edit', onSelect: () => setEdit('edit') },
          {
            label: 'Refresh from TMDB',
            onSelect: () =>
              isSeries
                ? seriesRefresh.mutate(t.itemId, said('The refresh is queued.'))
                : filmRefresh.mutate(t.itemId, said('The refresh is queued.')),
          },
          { label: 'Remove from library…', danger: true, onSelect: () => setEdit('remove') },
        ]
      : []
  const jobError =
    filmSearch.error ??
    filmRefresh.error ??
    seriesSearch.error ??
    seriesRefresh.error ??
    subSearch.error ??
    addFound.error

  // One primary action: Play (cream) when there is a copy to play, else
  // Add or Ask (brass). Everything else is quiet beside it.
  const verb = askVerb(autoApprove)
  const target = { kind: t.kind, tmdbId: t.tmdbId, title: t.title, year: t.year, posterPath: t.posterPath }
  // A library title with no copy has no Play and no Add: owners and admins
  // get Search releases, outlined (the app is already looking).
  const noCopy = admin && lib && t.state !== 'available' && t.action !== 'ask'
  const canAskMore =
    isSeries &&
    t.action === 'open' &&
    t.seasons.some((s) => !s.requested && !s.followed && s.onDisk < s.episodes)
  const actions = (where: 'art' | 'bar'): ReactNode => {
    const second = where === 'art' ? 'onart' : 'secondary'
    return (
      <>
        {t.state === 'available' && t.itemId > 0 ? (
          <PlayButton kind={t.kind} id={t.itemId} size="lg" className="rounded-control max-phone:flex-1" />
        ) : null}
        {onDisk ? (
          <Button
            variant="primary"
            size="lg"
            busy={addFound.isPending}
            className="rounded-control max-phone:flex-1"
            onClick={() =>
              addFound.mutate(
                { id: onDisk.id, tmdbId: t.tmdbId },
                { onSuccess: (a) => setNotice(`${a.summary}.`) },
              )
            }
          >
            Add from disk
          </Button>
        ) : t.action === 'ask' ? (
          <AddButton
            target={target}
            verb={verb}
            // Listed in the library, not followed: Follow, not Add.
            follow={!!lib}
            size="lg"
            onArt={where === 'art'}
            noneLeft={noneLeft(t.kind)}
            source="discover"
          />
        ) : t.action === 'metoo' || t.action === 'asked' ? (
          <TitleAction item={t} size="lg" autoApprove={autoApprove} glass={where === 'art'} v2 />
        ) : null}
        {noCopy ? (
          <TitleTabLink
            kind={t.kind}
            tmdbId={t.tmdbId}
            tab="releases"
            base={false}
            sheet={sheet}
            className={buttonClass(second, 'lg', 'rounded-control')}
          >
            Search releases
          </TitleTabLink>
        ) : null}
        {t.trailerUrl ? (
          <a
            href={t.trailerUrl}
            target="_blank"
            rel="noopener noreferrer"
            className={buttonClass(second, 'lg', 'rounded-control')}
          >
            Trailer <span aria-hidden="true">↗</span>
            <span className="sr-only">(opens YouTube)</span>
          </a>
        ) : null}
        {canAskMore && !admin ? (
          <button
            type="button"
            onClick={() => setMoreSeasons(true)}
            className={buttonClass(second, 'lg', 'rounded-control')}
          >
            Ask for more seasons…
          </button>
        ) : null}
        {menu.length > 0 ? (
          <Menu label={`More for ${t.title}`} items={menu} variant={second} size="lg" />
        ) : null}
      </>
    )
  }

  const standing = onDisk
    ? { tone: 'progress' as const, text: 'On disk, not in the library' }
    : heroStanding(t, today, { film: film.data, series: series.data }, admin)
  const home =
    lib && canSee(kindPage(t.kind)) ? (isSeries ? 'Series' : 'Films') : canSee('discover') ? 'Discover' : ''
  const Heading = sheet ? 'h2' : 'h1'
  const twoCol = 'grid min-w-0 grid-cols-1 gap-x-14 gap-y-8 wide:grid-cols-[minmax(0,1fr)_348px]'
  const synopsis = (
    <p className="t-lead m-0 max-w-[62ch]">{t.overview || 'TMDB has no overview for this title yet.'}</p>
  )
  const cutoff = isSeries ? series.data?.profileCutoff : film.data?.cutoff

  return (
    <>
      <Hero
        image={imageUrl(base, 'w1280', t.backdropPath)}
        eager
        height={isSeries ? 'short' : 'tall'}
        pan
        back={
          !sheet && home ? (
            <Link
              to={home === 'Discover' ? '/discover' : home === 'Series' ? '/series' : '/films'}
              className="inline-flex min-h-11 items-center gap-1.5 rounded-control bg-scrim-strong pl-2 pr-3 text-[13.5px] font-semibold text-text no-underline hover:text-text phone:min-h-10"
            >
              <ChevronLeft />
              {home}
            </Link>
          ) : undefined
        }
        poster={
          t.posterPath ? (
            <img
              src={imageUrl(base, 'w342', t.posterPath)}
              alt=""
              // The poster this title was opened from moves here (motion 1 of 4).
              style={{ viewTransitionName: POSTER }}
              className="block aspect-[2/3] w-full rounded-card border border-line-on-hero object-cover"
            />
          ) : undefined
        }
      >
        {onDisk && elsewhere?.links.length ? (
          <div className="flex flex-wrap items-center gap-2">
            <Pill tone={standing.tone} onArt>
              {standing.text}
            </Pill>
            <ServerLinks links={elsewhere.links} />
          </div>
        ) : (
          <Pill tone={standing.tone} onArt live={t.state === 'downloading'}>
            {standing.text}
          </Pill>
        )}
        <TitleLockup title={t.title} as={Heading} logo={imageUrl(base, 'w500', t.logoPath || undefined)} />
        {t.tagline ? <p className="t-lead m-0 italic text-text max-wide:hidden">{t.tagline}</p> : null}
        <MetaChips items={metaFacts(t)} />
        <div data-title-actions="" className="flex flex-wrap items-start gap-2.5 pt-0.5 max-phone:hidden">
          {actions('art')}
        </div>
        {notice ? (
          <p role="status" className="m-0 rounded-chip bg-scrim-strong px-2 py-1 text-[13px] text-text">
            <span aria-hidden="true">✓ </span>
            {notice}
          </p>
        ) : null}
        <InlineProblem error={jobError} />
      </Hero>

      {tabs.length > 0 ? (
        <PageTabs
          label={`${t.title}: sections`}
          items={tabs}
          value={tab}
          className="gut"
          renderLink={(it, props, children) => (
            <TitleTabLink
              kind={t.kind}
              tmdbId={t.tmdbId}
              tab={it.value}
              base={it.value === first}
              sheet={sheet}
              {...props}
            >
              {children}
            </TitleTabLink>
          )}
        />
      ) : null}

      <div className={cx('gut flex flex-col gap-8 pb-10 pt-6 phone:pt-8')}>
        {tab === 'overview' ? (
          <div className={twoCol}>
            <div className="flex min-w-0 flex-col gap-8">
              {synopsis}
              {t.copy ? (
                <CopySection
                  copy={t.copy}
                  cutoff={cutoff}
                  profileScore={profiles?.find((p) => p.id === film.data?.profileId)?.cutoffFormatScore}
                  kind={t.kind}
                  itemId={t.itemId}
                  admin={admin}
                />
              ) : (
                <StandingSection t={t} film={film.data} sheet={sheet} />
              )}
              {admin && film.data?.file ? <FilmFitSection film={film.data} name={t.title} /> : null}
              <CastSection t={t} />
            </div>
            <div className="flex min-w-0 flex-col gap-6">
              <CollectionSection t={t} />
              <DetailsSection
                t={t}
                film={film.data}
                onEdit={admin && lib ? () => setEdit('edit') : undefined}
              />
            </div>
          </div>
        ) : tab === 'episodes' ? (
          <>
            {synopsis}
            {!lib || !series.data ? <StandingSection t={t} sheet={sheet} /> : null}
            {admin && lib && series.data ? <SeriesFitSection series={series.data} /> : null}
            {lib && series.data ? (
              <LibraryEpisodes
                t={t}
                series={series.data}
                onManual={
                  admin
                    ? (p) => {
                        setPick(p)
                        goTab('releases')
                      }
                    : undefined
                }
              />
            ) : lib && series.error ? (
              <InlineProblem error={series.error} />
            ) : (
              <SeasonsList t={t} />
            )}
            {tabs.length === 0 ? (
              <div className={twoCol}>
                <CastSection t={t} />
                <DetailsSection t={t} />
              </div>
            ) : null}
          </>
        ) : tab === 'cast' ? (
          <div className={twoCol}>
            <div className="flex min-w-0 flex-col gap-8">
              <CastSection t={t} />
            </div>
            <DetailsSection
              t={t}
              series={series.data}
              onEdit={admin && lib ? () => setEdit('edit') : undefined}
            />
          </div>
        ) : tab === 'releases' ? (
          isSeries ? (
            series.data ? (
              <SeriesReleases series={series.data} pick={pick} onPick={setPick} />
            ) : null
          ) : film.data ? (
            <FilmReleases film={film.data} />
          ) : null
        ) : tab === 'subtitles' ? (
          <SubtitlesPanel kind={t.kind} id={t.itemId} />
        ) : (
          <HistoryTab kind={t.kind} id={t.itemId} title={t.title} />
        )}
      </div>

      {tab === first ? (
        <div className="pb-6">
          <MoreLikeThis t={t} />
        </div>
      ) : null}

      {/* On a phone the actions are a bar that stays at the bottom. */}
      <div
        data-title-bar=""
        className="sticky bottom-[var(--title-foot,0px)] z-10 flex flex-wrap items-start gap-2.5 border-t border-line-strong bg-panel px-[var(--gut)] py-3 empty:hidden phone:hidden"
      >
        {actions('bar')}
      </div>

      {edit === 'edit' && film.data ? (
        <EditFilm
          film={film.data}
          open
          onOpenChange={(o) => !o && setEdit(false)}
          profiles={(profiles ?? []).map((p) => ({ id: p.id ?? 0, name: p.name }))}
        />
      ) : null}
      {edit === 'edit' && series.data ? (
        <EditSeries
          series={series.data}
          open
          onOpenChange={(o) => !o && setEdit(false)}
          profiles={(profiles ?? []).map((p) => ({ id: p.id ?? 0, name: p.name }))}
        />
      ) : null}
      {edit === 'remove' ? (
        <RemoveDialog
          kind={t.kind}
          id={t.itemId}
          title={t.title}
          open
          onOpenChange={(o) => !o && setEdit(false)}
        />
      ) : null}
      {moreSeasons ? (
        <AddDialog target={target} open onOpenChange={setMoreSeasons} verb={verb} source="discover" />
      ) : null}
    </>
  )
}
