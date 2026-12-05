import { useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useEffect, useMemo, useRef, useState } from 'react'
import { urlBase, type Schemas } from '@/api/client'
import { queueQuery } from '@/api/films'
import {
  albumQuery,
  artistQuery,
  coverUrl,
  musicKeys,
  useSearchArtist,
  type AlbumCard,
  type ArtistDetail,
} from '@/api/music'
import { overviewQuery } from '@/api/series'
import { Button, ChevronLeft, cx, SegmentedProgress } from '@/components/primitives'
import {
  flightOfQueue,
  flightWords,
  Hero,
  HeroTitle,
  MetaChips,
  PageTabs,
  Pill,
  PosterCard,
  Rail,
  Row,
  Skeleton,
} from '@/components/v2'
import { useFlightCtx } from '@/features/flight/Flight'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { useHeroTop, useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { HistoryTab } from '@/features/title/Tools'
import { AlbumPanel } from './AlbumPanel'
import { AlbumReleases } from './AlbumReleases'
import {
  albumBadge,
  albumMeta,
  alsoBadge,
  artistChips,
  artistStanding,
  artistTab,
  artistTabs,
  followLine,
  parseAlbumHref,
  type ArtistTab,
} from './artistWords'
import { EditArtist } from './EditArtist'

const route = getRouteApi('/app/music/$id')

type QueueItem = Schemas['QueueItem']

/**
 * The artist page (v0.3.3: on the title-page skeleton, F25 phase 3). A
 * hero with Back to Music, the newest cover beside the name, where the
 * artist stands as a pill and a few facts as chips; then Albums (the
 * discography as square covers, the chosen album's tracks and details) and,
 * for owners and admins, Releases and History as tabs with their own
 * addresses (?tab=, and ?manual=true for an album's search).
 */
export function ArtistPage() {
  const { id: idParam } = route.useParams()
  const id = Number(idParam)
  const { data: artist, error, isPending, refetch } = useQuery(artistQuery(id))
  usePageTitle(artist?.name ?? 'Artist')
  useHeroTop(isPending || !!artist)
  if (isPending) {
    return (
      <div aria-busy="true">
        <h1 className="sr-only" role="status">
          Loading the artist…
        </h1>
        <Skeleton shape="hero" />
        <div className="gut pt-8">
          <Skeleton shape="text" lines={4} />
        </div>
      </div>
    )
  }
  if (error || !artist) {
    return (
      <div className="gut flex flex-col gap-4 py-10">
        <h1 className="t-page m-0">Couldn't open this artist</h1>
        <ErrorPanel error={error} onRetry={() => void refetch()} />
      </div>
    )
  }
  return <ArtistView artist={artist} />
}

/** The album shown under the covers: the one asked for, else the latest one here, else the first. */
function defaultAlbum(albums: AlbumCard[]): number | null {
  const here = albums.filter((a) => a.state === 'ondisk' || a.state === 'cutoff')
  return here.at(-1)?.id ?? albums[0]?.id ?? null
}

/**
 * Albums in the live queue, by album id (owners and admins: the queue is
 * theirs). Its progress arrives over Server-Sent Events.
 */
function useAlbumFlights(enabled: boolean): Map<number, QueueItem> {
  const { data } = useQuery({ ...queueQuery, enabled })
  return useMemo(
    () =>
      new Map(
        (data?.items ?? [])
          .filter((q) => q.itemKind === 'album' && q.state !== 'landed' && q.state !== 'lost')
          .map((q) => [q.itemId, q] as const),
      ),
    [data],
  )
}

function ArtistView({ artist }: { artist: ArtistDetail }) {
  const { admin, now } = useShell()
  const search = route.useSearch()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const ctx = useFlightCtx()
  const base = urlBase()
  const flights = useAlbumFlights(admin)
  const selectedId =
    search.album && artist.albums.some((a) => a.id === search.album)
      ? search.album
      : defaultAlbum(artist.albums)
  const albumQ = useQuery({
    ...albumQuery(selectedId),
    // While it is at sea, until it docks (and its tracks are here).
    refetchInterval: (q) => (q.state.data?.state === 'downloading' ? 5000 : false),
  })
  const album = albumQ.data
  const searchArtist = useSearchArtist()
  const [editOpen, setEditOpen] = useState(false)
  const tabs = artistTabs(admin)
  const tab = artistTab(search, admin)

  // When a download docks or leaves the queue, or the chosen album changes
  // state, the covers and the counts follow.
  const moving = artist.albums
    .filter((a) => flights.has(a.id))
    .map((a) => a.id)
    .join(',')
  const albumId = album?.id ?? 0
  const albumState = album?.state ?? ''
  const seen = useRef({ moving, albumId, albumState })
  useEffect(() => {
    const was = seen.current
    seen.current = { moving, albumId, albumState }
    const changed = albumId > 0 && was.albumId === albumId && was.albumState !== albumState
    if (was.moving !== moving || changed) void qc.invalidateQueries({ queryKey: musicKeys.artist(artist.id) })
  }, [moving, albumId, albumState, artist.id, qc])

  // The hero's picture: the newest album that has a cover (there is no artist art).
  const coverOf = [...artist.albums].reverse().find((a) => a.cover)
  const standing = artistStanding(artist)
  const atSea = artist.albums.some((a) => a.state === 'downloading')
  const go = (s: { album?: number; manual?: true; tab?: 'releases' | 'history' }) =>
    void navigate({
      to: '/music/$id',
      params: { id: String(artist.id) },
      search: s,
      replace: true,
      resetScroll: false,
    })
  const tabSearch = (t: ArtistTab) =>
    t === 'albums'
      ? { album: search.album }
      : t === 'releases'
        ? { album: selectedId ?? undefined, tab: 'releases' as const }
        : { album: search.album, tab: 'history' as const }

  return (
    <>
      <section aria-label="Artist">
        <Hero
          height="short"
          back={
            <Link
              to="/music"
              className="inline-flex min-h-11 items-center gap-1.5 rounded-control bg-scrim-strong pl-2 pr-3 text-[13.5px] font-semibold text-text no-underline hover:text-text phone:min-h-10"
            >
              <ChevronLeft />
              Music
            </Link>
          }
          poster={
            coverOf ? (
              <img
                src={coverUrl(base, coverOf.id, 500)}
                alt=""
                className="block aspect-square w-full rounded-card border border-line-on-hero object-cover"
              />
            ) : undefined
          }
        >
          <Pill tone={standing.tone} onArt live={atSea}>
            {standing.text}
          </Pill>
          <HeroTitle as="h1">{artist.name}</HeroTitle>
          <MetaChips items={artistChips(artist, now)} />
          <p className="t-lead m-0 max-w-[60ch] text-text max-wide:hidden">{artist.summary}</p>
          {admin ? (
            <div className="flex flex-wrap gap-2.5">
              {artist.missingCount > 0 ? (
                <Button
                  variant="primary"
                  busy={searchArtist.isPending}
                  onClick={() => searchArtist.mutate(artist.id)}
                  className="rounded-control"
                >
                  {searchArtist.isSuccess ? '● Search queued' : 'Search wanted albums'}
                </Button>
              ) : null}
              <Button
                variant="onart"
                aria-haspopup="dialog"
                onClick={() => setEditOpen(true)}
                className="rounded-control"
              >
                {`Profile · ${artist.profileName}`}
              </Button>
              <Button
                variant="onart"
                aria-haspopup="dialog"
                onClick={() => setEditOpen(true)}
                className="rounded-control"
              >
                Edit
              </Button>
            </div>
          ) : null}
          <InlineProblem error={searchArtist.error} />
        </Hero>
      </section>

      {tabs.length > 0 ? (
        <PageTabs
          label={`${artist.name}: sections`}
          items={tabs}
          value={tab}
          className="gut"
          renderLink={(it, props, children) => (
            <Link
              to="/music/$id"
              params={{ id: String(artist.id) }}
              search={tabSearch(it.value)}
              replace
              resetScroll={false}
              {...props}
            >
              {children}
            </Link>
          )}
        />
      ) : null}

      <div className="gut flex flex-col gap-10 pb-10 pt-6 phone:pt-8">
        {tab === 'releases' ? (
          <AlbumReleases artist={artist} albumId={selectedId} start={search.manual === true} />
        ) : tab === 'history' ? (
          <HistoryTab kind="artist" id={artist.id} title={artist.name} />
        ) : (
          <>
            <section aria-labelledby="alb-h" className="flex min-w-0 flex-col gap-4">
              <div className="flex min-w-0 flex-col gap-1">
                <div className="flex min-h-7 flex-wrap items-baseline gap-x-3.5 gap-y-1">
                  <h2 id="alb-h" className="t-section m-0">
                    Albums
                  </h2>
                  <span className="t-small">
                    {artist.albumCount}, oldest first. Pick one to see its tracks.
                  </span>
                </div>
                <p className="t-small m-0">
                  {followLine(artist)}
                  {artist.refreshing && !artist.fetching && !artist.waiting ? (
                    <>
                      {' '}
                      <span aria-hidden="true">◐ </span>Reading track lists from MusicBrainz…
                    </>
                  ) : null}
                </p>
              </div>
              <Refreshing artist={artist} />
              {artist.albums.length === 0 ? (
                <p className="t-body m-0 rounded-card border border-dashed border-line-strong p-6 text-text-2">
                  {artist.fetching || artist.waiting
                    ? `${artist.name}’s albums appear here as MusicBrainz sends them.`
                    : `MusicBrainz lists no releases of the types in “${artist.metadataProfile}” for ${artist.name}.`}
                </p>
              ) : (
                <ul className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(136px,1fr))] gap-x-4 gap-y-6 p-0 phone:grid-cols-[repeat(auto-fill,minmax(160px,1fr))] phone:gap-x-5">
                  {artist.albums.map((a, i) => {
                    const q = flights.get(a.id)
                    const live =
                      q && a.state === 'downloading' ? flightWords(flightOfQueue(q), ctx) : undefined
                    const selected = a.id === selectedId
                    return (
                      <li key={a.id} className="flex min-w-0">
                        <PosterCard
                          title={a.title}
                          meta={albumMeta(a, now)}
                          image={a.cover ? coverUrl(base, a.id) : undefined}
                          artIndex={i}
                          shape="square"
                          size="fluid"
                          badge={albumBadge(a, now, q, ctx)}
                          progress={
                            a.state === 'downloading' ? (live?.progress ?? a.progress ?? 0) : undefined
                          }
                          renderLink={(props, children) => (
                            <button
                              type="button"
                              aria-pressed={selected}
                              {...props}
                              onClick={() => go({ album: a.id })}
                              className={cx(
                                props.className,
                                'border-0 bg-transparent p-0 text-left font-sans',
                              )}
                            >
                              {children}
                              {/* The chosen album: a brass line under it, as a current tab has. */}
                              <span
                                aria-hidden="true"
                                className={cx(
                                  'order-4 mt-2 block h-[3px] w-full rounded-full',
                                  selected ? 'bg-brass' : 'bg-transparent',
                                )}
                              />
                            </button>
                          )}
                        />
                      </li>
                    )
                  })}
                </ul>
              )}
            </section>

            {album ? (
              <AlbumPanel
                key={album.id}
                album={album}
                artist={artist}
                admin={admin}
                flight={flights.get(album.id)}
                onManual={() => go({ album: album.id, manual: true })}
              />
            ) : albumQ.error ? (
              <ErrorPanel error={albumQ.error} onRetry={() => void albumQ.refetch()} />
            ) : selectedId !== null ? (
              <div aria-busy="true">
                <span className="sr-only" role="status">
                  Loading the album…
                </span>
                <Skeleton shape="text" lines={4} />
              </div>
            ) : null}
          </>
        )}
      </div>

      {tab === 'albums' ? (
        <div className="pb-6">
          <AlsoInMusic artistId={artist.id} flights={flights} />
        </div>
      ) : null}
      {admin && editOpen ? <EditArtist artist={artist} open onOpenChange={setEditOpen} /> : null}
    </>
  )
}

/**
 * What a refresh is doing, live, while MusicBrainz answers at one request
 * a second (field notes item 6), or when it waits to try again (item 22).
 */
function Refreshing({ artist }: { artist: ArtistDetail }) {
  if (artist.fetching) {
    return (
      <div role="status" className="flex flex-col gap-2 rounded-card border border-line bg-panel p-4">
        <span className="text-[14.5px]">
          <span aria-hidden="true" className="text-teal">
            ◐{' '}
          </span>
          {artist.fetching.message}
        </span>
        {artist.fetching.total > 0 ? (
          <SegmentedProgress
            value={artist.fetching.done / artist.fetching.total}
            segments={20}
            height={6}
            label={`${artist.name}: ${artist.fetching.step}`}
            valueText={`${artist.fetching.done} of ${artist.fetching.total}`}
          />
        ) : null}
      </div>
    )
  }
  if (artist.waiting) {
    return (
      <p role="status" className="m-0 rounded-card border border-line bg-panel p-4 text-[14.5px]">
        <span aria-hidden="true" className="text-teal">
          ◐{' '}
        </span>
        {artist.waiting.message} Nothing for you to do: the albums follow on their own.
      </p>
    )
  }
  return null
}

/** Other artists' albums arriving or just docked (from the Overview's rails), as square covers. */
function AlsoInMusic({ artistId, flights }: { artistId: number; flights: Map<number, QueueItem> }) {
  const { data } = useQuery(overviewQuery)
  const ctx = useFlightCtx()
  const base = urlBase()
  const cards = [
    ...(data?.downloading ?? []).map((c) => ({ c, recent: false })),
    ...(data?.recent ?? []).map((c) => ({ c, recent: true })),
  ].flatMap(({ c, recent }) => {
    const to = c.kind === 'album' ? parseAlbumHref(c.href) : null
    return to && to.artistId !== artistId ? [{ c, recent, to }] : []
  })
  if (cards.length === 0) return null
  return (
    <Row
      title="Also in music"
      note="Arriving and just docked"
      more={
        <Link
          to="/activity"
          className="tap inline-flex min-h-11 items-center text-text-2 no-underline hover:text-text phone:min-h-10"
        >
          Open activity
        </Link>
      }
    >
      <Rail
        label="Also in music"
        items={cards}
        itemKey={(x, i) => `${x.recent ? 'docked' : 'sea'}-${x.c.id}-${i}`}
        render={(x, i, rail) => {
          const q = x.recent ? undefined : flights.get(x.c.id)
          const w = q ? flightWords(flightOfQueue(q), ctx) : undefined
          return (
            <PosterCard
              title={x.c.title}
              meta={w?.line ?? x.c.status}
              image={coverUrl(base, x.c.id)}
              artIndex={i}
              shape="square"
              badge={alsoBadge(x.c, x.recent, q, ctx)}
              progress={x.recent ? undefined : (w?.progress ?? x.c.progress)}
              rail={rail}
              renderLink={(props, children) => (
                <Link
                  to="/music/$id"
                  params={{ id: String(x.to.artistId) }}
                  search={{ album: x.to.albumId }}
                  {...props}
                >
                  {children}
                </Link>
              )}
            />
          )
        }}
      />
    </Row>
  )
}
