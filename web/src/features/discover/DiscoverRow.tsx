import { useInfiniteQuery } from '@tanstack/react-query'
import { useCallback, type MouseEvent } from 'react'
import { urlBase } from '@/api/client'
import { discoverRowQuery, type DiscoverItem } from '@/api/discover'
import { imageUrl } from '@/api/films'
import { buttonClass } from '@/components/primitives'
import {
  Badge,
  Chip,
  Chips,
  PosterCard,
  PreviewCard,
  Rail,
  Row,
  Skeleton,
  usePreview,
  type RailItemProps,
} from '@/components/v2'
import { usePeek } from '@/features/library/Browse'
import { useNear } from '@/features/library/useNear'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { TitleAction } from './TitleAction'
import { TitleLink, usePosterName } from './TitleLink'
import { useAsking } from './useAsking'
import { factsLine, stateBadge, titleKey } from './words'
import { joinPages } from './pages'

/** The facts a preview card and a peek sheet share: chips, then where it stands. */
export function TitleFacts({ item }: { item: DiscoverItem }) {
  const { today } = useAsking()
  return (
    <>
      <Chips>
        {item.year > 0 ? <Chip>{item.year}</Chip> : null}
        <Chip>{item.kind === 'series' ? 'Series' : 'Film'}</Chip>
        {item.rating > 0 ? <Chip>★ {item.rating.toFixed(1)}</Chip> : null}
      </Chips>
      <Badge badge={stateBadge(item, today)} className="self-start !bg-panel-active" />
    </>
  )
}

/**
 * The one action (TitleAction decides which: Add, Ask, Me too, Asked or
 * Play) and Details, which opens the title's page.
 */
export function TitleActions({
  item,
  size,
  onDetails,
}: {
  item: DiscoverItem
  size: 'sm' | 'md'
  /** Called as Details is followed (a peek sheet closes first). */
  onDetails?: () => void
}) {
  const { autoApprove, noneLeft } = useAsking()
  return (
    <div className="flex flex-wrap items-start gap-2.5">
      <TitleAction item={item} size={size} autoApprove={autoApprove} noneLeft={noneLeft(item.kind)} v2 />
      <TitleLink
        kind={item.kind}
        tmdbId={item.tmdbId}
        onClick={onDetails}
        aria-label={`Details: ${item.title}`}
        className={buttonClass('ghost', size, 'rounded-control border-line-strong')}
      >
        Details
      </TitleLink>
    </div>
  )
}

/**
 * One Discover title as a version 2 poster: the corner badge says where it
 * stands, and there is no button under it. A pointer at rest or keyboard
 * focus opens its preview card; a tap on a phone opens the peek sheet; a
 * click or Enter opens the title over the page.
 */
export function DiscoverPoster({
  item,
  index,
  rail,
  fluid,
  meta,
}: {
  item: DiscoverItem
  index: number
  rail?: RailItemProps
  /** Fill a grid cell (the genre and studio pages). */
  fluid?: boolean
  /** The line under the title, in place of the year and rating (a person's part in it). */
  meta?: string
}) {
  const base = urlBase()
  const { today } = useAsking()
  const key = titleKey(item.kind, item.tmdbId)
  const overview = item.overview ? (
    <p className="m-0 line-clamp-3 text-[13px] leading-normal text-text">{item.overview}</p>
  ) : null
  const preview = usePreview(key, item.title, () => (
    <PreviewCard title={item.title} image={imageUrl(base, 'w780', item.backdropPath)}>
      <TitleFacts item={item} />
      {overview}
      <TitleActions item={item} size="sm" />
    </PreviewCard>
  ))
  const name = usePosterName(item.kind, item.tmdbId)
  const poster = imageUrl(base, 'w342', item.posterPath)
  const peek = usePeek(key, () => ({
    title: item.title,
    image: poster,
    facts: <TitleFacts item={item} />,
    body: item.overview || undefined,
    actions: (close) => <TitleActions item={item} size="md" onDetails={close} />,
  }))
  return (
    <PosterCard
      title={item.title}
      meta={meta ?? factsLine(item.year, item.rating)}
      image={poster}
      artIndex={index}
      size={fluid ? 'fluid' : 'md'}
      badge={stateBadge(item, today)}
      progress={item.state === 'downloading' ? item.progress : undefined}
      hint={item.kind === 'series' ? 'series' : 'film'}
      rail={rail}
      lifted={preview.lifted}
      transitionName={name}
      interaction={{
        ...preview.handlers,
        onClick: peek
          ? (e: MouseEvent<HTMLElement>) => {
              // A tap peeks first; Details in the sheet opens the title.
              e.preventDefault()
              peek()
            }
          : undefined,
      }}
      renderLink={(props, children) => (
        <TitleLink kind={item.kind} tmdbId={item.tmdbId} {...props}>
          {children}
        </TitleLink>
      )}
    />
  )
}

/**
 * A row of Discover (version 2): a heading and a rail of posters. It loads
 * when it comes near the screen (the Row's skeleton holds its place) and
 * fetches further pages as it is scrolled to its end. A row that comes
 * back empty (a kids account's, say) isn't shown.
 */
export function DiscoverRow({
  id,
  title,
  eager,
  level = 2,
  more,
  extra,
}: {
  id: string
  title: string
  eager?: boolean
  level?: 2 | 3
  more?: React.ReactNode
  /**
   * The row is an extra on someone else's page ("More like this" under a
   * title): when it can't be loaded it isn't shown at all, where a row of
   * Discover's own says what went wrong.
   */
  extra?: boolean
}) {
  const [near, isNear] = useNear<HTMLDivElement>('600px 0px', !!eager)
  const q = useInfiniteQuery({ ...discoverRowQuery(id), enabled: isNear })
  const items = joinPages(q.data?.pages)
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = q
  const onEnd = useCallback(() => {
    if (hasNextPage && !isFetchingNextPage) void fetchNextPage()
  }, [hasNextPage, isFetchingNextPage, fetchNextPage])
  if (q.isSuccess && items.length === 0) return null
  if (extra && q.error) return null
  return (
    <div ref={near} className="min-w-0">
      <Row title={title} level={level} more={items.length > 0 ? more : undefined}>
        {q.error ? (
          <ErrorPanel error={q.error} onRetry={() => void q.refetch()} />
        ) : items.length === 0 ? (
          <div aria-busy="true" className="flex gap-2.5 overflow-hidden phone:gap-4">
            <span className="sr-only" role="status">
              Loading {title}…
            </span>
            {Array.from({ length: 9 }, (_, i) => (
              <Skeleton key={i} shape="card" />
            ))}
          </div>
        ) : (
          <Rail
            label={title}
            items={items}
            itemKey={(it) => `${it.kind}-${it.tmdbId}`}
            render={(it, i, rail) => <DiscoverPoster item={it} index={i} rail={rail} />}
            onEnd={hasNextPage ? onEnd : undefined}
            tail={isFetchingNextPage ? <Skeleton shape="card" /> : undefined}
          />
        )}
      </Row>
    </div>
  )
}
