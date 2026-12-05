import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { Fragment, useEffect, useId } from 'react'
import {
  discoverIndexQuery,
  type DiscoverGenre,
  type DiscoverKind,
  type DiscoverStudio,
} from '@/api/discover'
import { Rail, Row, SegmentedControl, Skeleton, TypeTile } from '@/components/v2'
import { BrowseProvider } from '@/features/library/Browse'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { useHeroTop, useShell } from '@/features/shell/ShellContext'
import { PhoneSearch } from '@/features/shell/PhoneSearch'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { DiscoverRow } from './DiscoverRow'
import { Spotlight, useSpotlight } from './Spotlight'
import { useAsking } from './useAsking'

const route = getRouteApi('/app/discover')

/**
 * Discover (F2; version 2 since v0.3.0): rows first. A short spotlight,
 * All · Films · Series, then rows of posters from TMDB with the library's
 * studios and networks among them. A poster's corner badge says where the
 * title stands; resting on it, or focusing it, opens a preview with the
 * one action; a tap on a phone opens the peek sheet. The page's own search
 * box is gone: the bar's Search (Ctrl K) is the one search, and it asks
 * for titles too.
 */
export function DiscoverPage() {
  usePageTitle('Discover')
  const search = route.useSearch()
  const navigate = useNavigate()
  const { openPalette } = useShell()
  const { quotaLine } = useAsking()
  const kind: DiscoverKind = search.kind ?? 'all'
  const idx = useQuery(discoverIndexQuery(kind))
  const first = idx.data?.rows[0]?.id
  // The bar is clear over the spotlight (or the skeleton holding its place).
  const spot = useSpotlight(first)
  useHeroTop(idx.isPending || spot)

  // /ask (the old Ask page and tab) lands here and opens the one search.
  useEffect(() => {
    if (!search.ask) return
    openPalette()
    void navigate({
      to: '.',
      search: (prev: Record<string, unknown>) => ({ ...prev, ask: undefined }),
      replace: true,
      resetScroll: false,
    })
  }, [search.ask, openPalette, navigate])

  const setKind = (v: DiscoverKind) =>
    void navigate({
      to: '.',
      search: (prev: Record<string, unknown>) => ({ ...prev, kind: v === 'all' ? undefined : v }),
      replace: true,
      resetScroll: false,
    })

  return (
    <BrowseProvider>
      <h1 className="sr-only">Discover</h1>
      {idx.isPending ? <Skeleton shape="hero" /> : first && spot ? <Spotlight rowId={first} /> : null}
      <div className="flex flex-col gap-[var(--row-gap)] pb-14 pt-5">
        <div className="gut flex flex-wrap items-center gap-x-4 gap-y-2">
          <PhoneSearch />
          <SegmentedControl
            label="Films or series"
            value={kind}
            onChange={setKind}
            items={[
              { value: 'all', label: 'All' },
              { value: 'film', label: 'Films' },
              { value: 'series', label: 'Series' },
            ]}
            className="max-phone:w-full"
            fill={false}
          />
          {quotaLine && quotaLine !== 'no limit' ? <p className="t-small m-0">{quotaLine}</p> : null}
        </div>
        {idx.error ? (
          <div className="gut">
            <ErrorPanel error={idx.error} onRetry={() => void idx.refetch()} />
          </div>
        ) : !idx.data ? (
          <div className="gut" aria-busy="true">
            <span className="sr-only" role="status">
              Loading Discover…
            </span>
            <Skeleton shape="row" />
          </div>
        ) : (
          <Rows kind={kind} rows={idx.data.rows} genres={idx.data.genres} studios={idx.data.studios} />
        )}
      </div>
    </BrowseProvider>
  )
}

/** Each row in turn, with the studios after the second and the genre chips before the genre rows. */
function Rows({
  kind,
  rows,
  genres,
  studios,
}: {
  kind: DiscoverKind
  rows: Array<{ id: string; title: string; genre: number }>
  genres: DiscoverGenre[]
  studios: DiscoverStudio[]
}) {
  const studiosAfter = Math.min(1, rows.length - 1)
  return (
    <>
      {rows.map((r, i) => (
        <Fragment key={r.id}>
          {r.genre > 0 && (i === 0 || rows[i - 1]!.genre === 0) && genres.length > 0 ? (
            <Genres genres={genres} kind={kind} />
          ) : null}
          <DiscoverRow
            id={r.id}
            title={r.title}
            eager={i < 2}
            more={
              r.genre > 0 ? (
                <Link to={genreHref(r.id)} className="tap text-text-2 no-underline hover:text-text">
                  See all <span aria-hidden="true">›</span>
                </Link>
              ) : undefined
            }
          />
          {i === studiosAfter && studios.length > 0 ? <Studios studios={studios} /> : null}
        </Fragment>
      ))}
    </>
  )
}

/** "genre-film-18" → its grid's address. */
function genreHref(rowId: string): string {
  const [, kind, id] = rowId.split('-')
  return `/discover/genre/${kind}/${id}`
}

/** Where a studio's or network's grid lives. */
export function studioHref(s: Pick<DiscoverStudio, 'kind' | 'id'>): string {
  return s.kind === 'series' ? `/discover/network/${s.id}` : `/discover/studio/${s.id}`
}

/** The library's studios and networks, as type tiles: each opens its titles from TMDB. */
function Studios({ studios }: { studios: DiscoverStudio[] }) {
  return (
    <Row title="Studios and networks">
      <Rail
        label="Studios and networks"
        items={studios}
        itemKey={(s) => `${s.kind}-${s.id}`}
        render={(s, _i, rail) => (
          <TypeTile
            name={s.name}
            note={`${s.here} ${s.kind === 'series' ? 'series' : s.here === 1 ? 'film' : 'films'} here`}
            rail={rail}
            renderLink={(props, children) => (
              <Link to={studioHref(s)} {...props}>
                {children}
              </Link>
            )}
          />
        )}
      />
    </Row>
  )
}

/** "Browse by genre": chips that open a genre's full grid. */
function Genres({ genres, kind }: { genres: DiscoverGenre[]; kind: DiscoverKind }) {
  const id = useId()
  const groups = (['film', 'series'] as const)
    .filter((k) => kind === 'all' || kind === k)
    .map((k) => ({ kind: k, genres: genres.filter((g) => g.kind === k) }))
    .filter((g) => g.genres.length > 0)
  return (
    <section aria-labelledby={id} className="gut flex flex-col gap-3.5">
      <h2 id={id} className="t-section m-0">
        Browse by genre
      </h2>
      {groups.map((g) => (
        <div key={g.kind} className="flex flex-col gap-2">
          {groups.length > 1 ? (
            <span className="t-label">{g.kind === 'film' ? 'Films' : 'Series'}</span>
          ) : null}
          <div
            className="rail-scroll -mx-[var(--gut)] overflow-x-auto px-[var(--gut)] pb-1 phone:mx-0 phone:overflow-visible phone:px-0"
            tabIndex={0}
            role="region"
            aria-label={`${g.kind === 'film' ? 'Film' : 'Series'} genres (scrolls sideways on a phone)`}
          >
            <ul className="m-0 flex list-none gap-2 p-0 phone:flex-wrap">
              {g.genres.map((genre) => (
                <li key={genre.id} className="flex-none">
                  <GenreChip to={`/discover/genre/${g.kind}/${genre.id}`}>{genre.name}</GenreChip>
                </li>
              ))}
            </ul>
          </div>
        </div>
      ))}
    </section>
  )
}

/** A link styled as a genre chip (40 px target, 44 on a phone). */
export function GenreChip({ to, children }: { to: string; children: React.ReactNode }) {
  return (
    <Link
      to={to}
      className="inline-flex min-h-11 items-center rounded-control border border-line-strong bg-panel px-3.5 text-sm font-semibold text-text-2 no-underline hover:border-text-2 hover:text-text phone:min-h-10"
    >
      {children}
    </Link>
  )
}
