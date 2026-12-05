import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import type { HTMLAttributes, MouseEvent, ReactNode } from 'react'
import { urlBase } from '@/api/client'
import { imageUrl } from '@/api/films'
import { libraryRowsQuery, type LibraryCard, type LibraryRow, type LibraryRowsKind } from '@/api/library'
import { coverUrl } from '@/api/music'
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
import { parseTitlePath, TitleLink, usePosterName } from '@/features/discover/TitleLink'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { PlayButton } from '@/features/shell/PlayButton'
import { useShell } from '@/features/shell/ShellContext'
import { safeZone } from '@/lib/format'
import { usePeek } from './Browse'
import { cardBadge, cardHint, cardMeta, type Clock } from './libraryWords'

/** The clock a card's words are worked out against (the server's, in its time zone). */
export function useClock(): Clock {
  const { now, summary } = useShell()
  return { now, timeZone: safeZone(summary?.timeZone), clock24: summary?.ui.clock24 ?? true }
}

/**
 * A link to an in-app address that may carry a query and a place on the
 * page ("/films?state=wanted", "/settings/autopilot#vpn": 138 W2-5, the
 * fragment was dropped, so the page opened at its top).
 */
export function HrefLink({
  href,
  children,
  ...rest
}: { href: string; children: ReactNode } & Omit<HTMLAttributes<HTMLAnchorElement>, 'children'>) {
  const u = new URL(href, 'http://app.invalid')
  const search = Object.fromEntries(u.searchParams)
  return (
    <Link to={u.pathname} search={search as never} hash={u.hash ? u.hash.slice(1) : undefined} {...rest}>
      {children}
    </Link>
  )
}

const kindWords: Record<LibraryCard['kind'], string> = {
  film: 'Film',
  series: 'Series',
  artist: 'Artist',
  album: 'Album',
  collection: 'Collection',
}

/**
 * One library title as a version 2 card: a poster (or a square cover, or a
 * 16:9 still) with the corner badge and a line of facts under it. A
 * pointer at rest or keyboard focus opens its preview; a tap on a phone
 * opens the peek sheet; a click or Enter opens the title.
 */
export function LibraryPoster({
  card,
  index,
  rail,
  shape,
  fluid,
}: {
  card: LibraryCard
  index: number
  rail?: RailItemProps
  shape: LibraryRow['shape']
  fluid?: boolean
}) {
  const base = urlBase()
  const clock = useClock()
  const music = card.kind === 'album' || card.kind === 'artist'
  const cover = music
    ? card.coverAlbumId > 0
      ? coverUrl(base, card.coverAlbumId)
      : undefined
    : shape === 'still'
      ? imageUrl(base, 'w780', card.backdropPath)
      : imageUrl(base, 'w342', card.posterPath)
  const badge = cardBadge(card, clock)
  const meta = cardMeta(card, clock)
  const title = parseTitlePath(card.href)
  const name = usePosterName(title?.kind ?? 'film', title?.tmdbId ?? 0)
  const facts = (
    <>
      <Chips>
        {card.year > 0 ? <Chip>{card.year}</Chip> : null}
        <Chip>{kindWords[card.kind]}</Chip>
      </Chips>
      {badge ? <Badge badge={badge} className="self-start !bg-panel-active" /> : null}
    </>
  )
  const actions = (size: 'sm' | 'md', close?: () => void) => (
    <div className="flex flex-wrap items-start gap-2.5">
      {card.playable && (card.kind === 'film' || card.kind === 'series') ? (
        <PlayButton kind={card.kind} id={card.id} size={size} className="rounded-control" />
      ) : null}
      {card.href ? (
        <CardLink
          card={card}
          onClick={close}
          aria-label={`Details: ${card.title}`}
          className={buttonClass('ghost', size, 'rounded-control border-line-strong')}
        >
          Details
        </CardLink>
      ) : null}
    </div>
  )
  const key = `${card.kind}-${card.id}`
  const preview = usePreview(key, card.title, () => (
    <PreviewCard title={card.title} image={music ? undefined : imageUrl(base, 'w780', card.backdropPath)}>
      {facts}
      {meta ? <p className="t-small m-0">{meta}</p> : null}
      {actions('sm')}
    </PreviewCard>
  ))
  const peek = usePeek(key, () => ({
    title: card.title,
    image: music || shape !== 'still' ? cover : imageUrl(base, 'w342', card.posterPath),
    square: music,
    facts,
    body: meta || undefined,
    actions: (close) => actions('md', close),
  }))
  return (
    <PosterCard
      title={card.title}
      meta={meta}
      image={cover}
      artIndex={index}
      shape={shape}
      size={fluid ? 'fluid' : 'md'}
      badge={badge}
      progress={card.progress >= 0 ? card.progress : undefined}
      hint={cardHint(card)}
      rail={rail}
      lifted={preview.lifted}
      transitionName={title ? name : undefined}
      interaction={{
        ...preview.handlers,
        onClick:
          peek && card.href
            ? (e: MouseEvent<HTMLElement>) => {
                e.preventDefault()
                peek()
              }
            : undefined,
      }}
      renderLink={
        card.href
          ? (props, children) => (
              <CardLink card={card} {...props}>
                {children}
              </CardLink>
            )
          : undefined
      }
    />
  )
}

/** A card's link: a title over the page when it has no library page to open, else that page. */
function CardLink({
  card,
  children,
  ...rest
}: { card: LibraryCard; children: ReactNode } & Omit<HTMLAttributes<HTMLAnchorElement>, 'children'>) {
  const title = parseTitlePath(card.href)
  if (title) {
    return (
      <TitleLink kind={title.kind} tmdbId={title.tmdbId} {...rest}>
        {children}
      </TitleLink>
    )
  }
  return (
    <HrefLink href={card.href} {...rest}>
      {children}
    </HrefLink>
  )
}

/** A rail of library cards. */
export function CardRail({
  label,
  cards,
  shape,
}: {
  label: string
  cards: LibraryCard[]
  shape: LibraryRow['shape']
}) {
  return (
    <Rail
      label={label}
      items={cards}
      itemKey={(c) => `${c.kind}-${c.id}`}
      render={(c, i, rail) => <LibraryPoster card={c} index={i} rail={rail} shape={shape} />}
    />
  )
}

/** "See all", as the link at the right of a row's heading. */
export function SeeAll({ href, what }: { href: string; what: string }) {
  return (
    <HrefLink
      href={href}
      aria-label={`See all: ${what}`}
      className="tap text-text-2 no-underline hover:text-text"
    >
      See all <span aria-hidden="true">›</span>
    </HrefLink>
  )
}

/**
 * A library page as rows (v0.3.0): Just docked, At sea and wanted, Next
 * episodes, Recently upgraded and the top genres, from one answer. Rows
 * with nothing in them aren't sent. `empty` shows when there are no rows
 * at all (an empty library).
 */
export function LibraryRowsView({ kind, empty }: { kind: LibraryRowsKind; empty: ReactNode }) {
  const q = useQuery(libraryRowsQuery(kind))
  if (q.error) {
    return (
      <div className="gut">
        <ErrorPanel error={q.error} onRetry={() => void q.refetch()} />
      </div>
    )
  }
  if (!q.data) {
    const of = kind === 'music' ? 'square' : 'card'
    return (
      <div className="gut flex flex-col gap-[var(--row-gap)]" aria-busy="true">
        <span className="sr-only" role="status">
          Loading the library…
        </span>
        <Skeleton shape="row" of={of} />
        <Skeleton shape="row" of={of} />
      </div>
    )
  }
  if (q.data.rows.length === 0) return <div className="gut">{empty}</div>
  return (
    <>
      {q.data.rows.map((row) => (
        <Row
          key={row.id}
          title={row.title}
          note={row.note || undefined}
          more={row.more ? <SeeAll href={row.more} what={row.title} /> : undefined}
        >
          <CardRail label={row.title} cards={row.items} shape={row.shape} />
        </Row>
      ))}
    </>
  )
}
