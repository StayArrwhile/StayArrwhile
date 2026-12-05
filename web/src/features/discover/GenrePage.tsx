import { useInfiniteQuery } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useEffect, useRef } from 'react'
import { discoverRowQuery } from '@/api/discover'
import { ChevronLeft } from '@/components/primitives'
import { Skeleton } from '@/components/v2'
import { BrowseProvider } from '@/features/library/Browse'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { DiscoverPoster } from './DiscoverRow'
import { joinPages } from './pages'

const genreRoute = getRouteApi('/app/discover/genre/$kind/$genre')
const studioRoute = getRouteApi('/app/discover/studio/$id')
const networkRoute = getRouteApi('/app/discover/network/$id')

/** A genre's titles (a chip under "Browse by genre", or a genre row's See all). */
export function GenrePage() {
  const { kind, genre } = genreRoute.useParams()
  return (
    <TitleGrid row={`genre-${kind}-${genre}`} kind={kind === 'series' ? 'series' : 'film'} what="Genre" />
  )
}

/** A studio's films (a tile in Studios and networks, v0.3.0). */
export function StudioPage() {
  const { id } = studioRoute.useParams()
  return <TitleGrid row={`studio-film-${id}`} kind="film" what="Studio" />
}

/** A network's series. */
export function NetworkPage() {
  const { id } = networkRoute.useParams()
  return <TitleGrid row={`network-series-${id}`} kind="series" what="Network" />
}

/**
 * One Discover row as a full grid, page by page as you scroll: TMDB's
 * list, most popular first, each title a version 2 poster with its badge
 * and preview. Kids see only the titles within their limit (the server
 * filters every row the same way).
 */
function TitleGrid({ row, kind, what }: { row: string; kind: 'film' | 'series'; what: string }) {
  const q = useInfiniteQuery(discoverRowQuery(row))
  const title = q.data?.pages[0]?.title ?? ''
  usePageTitle(title || 'Discover')
  const items = joinPages(q.data?.pages)
  const end = useRef<HTMLDivElement>(null)
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = q

  useEffect(() => {
    const el = end.current
    if (!el || !hasNextPage || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting) && !isFetchingNextPage) void fetchNextPage()
      },
      { rootMargin: '800px 0px' },
    )
    io.observe(el)
    return () => io.disconnect()
  }, [hasNextPage, isFetchingNextPage, fetchNextPage, items.length])

  return (
    <BrowseProvider>
      <div className="gut flex flex-col gap-6 pb-14 pt-7">
        <header className="flex flex-col items-start gap-2">
          <Link
            to="/discover"
            search={{ kind }}
            className="tap -ml-1 inline-flex items-center gap-1 text-[13.5px] font-semibold text-text-2 no-underline hover:text-text"
          >
            <ChevronLeft />
            Discover
          </Link>
          <p className="t-label m-0">{what}</p>
          <h1 className="t-page m-0 break-words">{title || what}</h1>
        </header>
        {q.error ? <ErrorPanel error={q.error} onRetry={() => void q.refetch()} /> : null}
        {q.isSuccess && items.length === 0 ? (
          <p className="t-body m-0 text-text-2">Nothing to show here right now.</p>
        ) : null}
        <ul
          aria-label={title || 'Titles'}
          aria-busy={q.isPending || isFetchingNextPage || undefined}
          className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(104px,1fr))] gap-x-2.5 gap-y-6 p-0 phone:grid-cols-[repeat(auto-fill,minmax(168px,1fr))] phone:gap-x-4"
        >
          {items.map((it, i) => (
            <li key={`${it.kind}-${it.tmdbId}`}>
              <DiscoverPoster item={it} index={i} fluid />
            </li>
          ))}
          {q.isPending || isFetchingNextPage
            ? Array.from({ length: 6 }, (_, i) => (
                <li key={`skeleton-${i}`} aria-hidden="true">
                  <Skeleton shape="card" className="!w-full" />
                </li>
              ))
            : null}
        </ul>
        <div ref={end} aria-hidden="true" />
        {hasNextPage ? (
          <p role="status" className="t-small m-0">
            {isFetchingNextPage ? 'Loading more…' : `${items.length} shown · more as you scroll`}
          </p>
        ) : items.length > 0 ? (
          <p className="t-small m-0">All {items.length} shown.</p>
        ) : null}
      </div>
    </BrowseProvider>
  )
}
