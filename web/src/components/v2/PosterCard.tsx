import type { HTMLAttributes, ReactNode } from 'react'
import { cx, SegmentedProgress, toneSymbol, toneText, type Tone } from '@/components/primitives'
import { SHAPES, type CardShape } from './posterShapes'
import type { RailItemProps } from './Rail'

/** Where a title stands, as a symbol and a word (never colour alone). */
export interface CardBadge {
  tone: Tone
  text: string
  /** Override the tone's symbol (✓ for "Asked"). */
  symbol?: string
}

/**
 * A corner badge on artwork (version 2): a symbol and a word in the status
 * colour, on the strong scrim so it reads on any picture.
 */
export function Badge({ badge, className }: { badge: CardBadge; className?: string }) {
  return (
    <span
      data-badge=""
      className={cx(
        'inline-flex h-[22px] max-w-[calc(100%-12px)] items-center gap-[5px] rounded-chip bg-scrim-strong px-[7px] text-[11.5px] font-semibold tracking-[0.02em]',
        toneText[badge.tone],
        className,
      )}
    >
      <span aria-hidden="true">{badge.symbol ?? toneSymbol[badge.tone]}</span>
      <span className="truncate">{badge.text}</span>
    </span>
  )
}

/** A fact as a chip ("2025", "12A", "1 h 58 min"). `onArt` puts it on the strong scrim. */
export function Chip({
  children,
  onArt,
  className,
}: {
  children: ReactNode
  onArt?: boolean
  className?: string
}) {
  return (
    <span
      className={cx(
        'inline-flex h-[26px] items-center gap-1.5 whitespace-nowrap rounded-chip border px-[9px] text-[13px] font-semibold text-text',
        onArt ? 'border-line-on-hero bg-scrim-strong' : 'border-line-strong',
        className,
      )}
    >
      {children}
    </span>
  )
}

/** A row of chips, wrapping. */
export function Chips({ children, className }: { children: ReactNode; className?: string }) {
  return <span className={cx('flex flex-wrap items-center gap-1.5', className)}>{children}</span>
}

/** What a card hands its link: the class, its name, and the rail's and preview's handlers. */
export type CardLinkProps = HTMLAttributes<HTMLElement> & {
  className: string
  'data-poster'?: string
  'data-lifted'?: 'true'
}

const widths: Record<CardShape, Record<'md' | 'fluid', string>> = {
  poster: { md: 'w-[104px] phone:w-[168px]', fluid: 'w-full' },
  square: { md: 'w-[104px] phone:w-[168px]', fluid: 'w-full' },
  still: { md: 'w-[224px] phone:w-[288px]', fluid: 'w-full' },
}
const ratios: Record<CardShape, string> = {
  poster: 'aspect-[2/3]',
  square: 'aspect-square',
  still: 'aspect-video',
}

export interface PosterCardProps {
  title: string
  /** The line under the title ("2 hours ago · Blu-ray 1080p"). */
  meta?: ReactNode
  image?: string
  /** Which placeholder shape to draw when there is no picture. */
  artIndex?: number
  /** 2:3 poster (default), square cover (music) or 16:9 still. */
  shape?: CardShape
  /** `md`: 104 px on a phone, 168 from 640 px. `fluid`: the width it is given. */
  size?: 'md' | 'fluid'
  badge?: CardBadge
  /** 0 to 1: a download's progress, as segments along the bottom of the art. */
  progress?: number
  /**
   * Words only a screen reader gets, after the card's own ("film", "2024
   * film"). The card's name is what it shows, in reading order, then this:
   * "Fathom, Out 26 Nov, 2026 · ★ 7.4, film". Every word on the card is in
   * its name (WCAG 2.5.3), so "click Fathom" works by voice.
   */
  hint?: string
  /** One tab stop for the rail this card is in. */
  rail?: RailItemProps
  /** Hover, focus and click handlers (the preview card's, the peek sheet's). */
  interaction?: HTMLAttributes<HTMLElement>
  /** Its preview is open: keep the lift on. */
  lifted?: boolean
  /** Set on the poster a title is opened from, so it can move to its page. */
  transitionName?: string
  /** A control marked `data-overlay`, drawn over the art's top right (Search on a wanted poster). */
  overlay?: ReactNode
  /** Lets the router supply its <Link>: called with the link's props and its contents. */
  renderLink?: (props: CardLinkProps, children: ReactNode) => ReactNode
  href?: string
  className?: string
}

/**
 * Poster card, version 2: the artwork with one corner badge, and the title
 * and a line of facts underneath. No bar across the picture and no button
 * under it: a pointer at rest, or keyboard focus, lifts it (the brass ring)
 * and opens its preview card, and a click or Enter opens the title.
 */
export function PosterCard({
  title,
  meta,
  image,
  artIndex = 0,
  shape = 'poster',
  size = 'md',
  badge,
  progress,
  hint,
  rail,
  interaction,
  lifted,
  transitionName,
  overlay,
  renderLink,
  href,
  className,
}: PosterCardProps) {
  // With plain words under it the card gets one sentence with pauses; a
  // richer line of facts is read from the card as it stands.
  const plain = meta === undefined || meta === null || meta === '' || typeof meta === 'string'
  const name = plain
    ? [title, badge?.text, meta as string | undefined, hint].filter(Boolean).join(', ')
    : undefined
  // The title comes first in the page's order and the artwork is drawn
  // above it (`order`), so the card reads title, badge, facts. The spaces
  // between the parts keep its words apart for anything that reads the
  // card's text (axe's label-in-name check does).
  const body: ReactNode = (
    <>
      <span className="order-2 mt-2 line-clamp-2 text-[12.5px] font-semibold leading-tight text-text phone:text-sm">
        {title}
      </span>{' '}
      <span
        className={cx('lift relative order-1 block overflow-hidden rounded-card bg-hero', ratios[shape])}
        style={transitionName ? { viewTransitionName: transitionName } : undefined}
      >
        {image ? (
          <img
            src={image}
            alt=""
            loading="lazy"
            decoding="async"
            className="absolute inset-0 h-full w-full object-cover"
          />
        ) : (
          <span
            aria-hidden="true"
            className="absolute block bg-brass/80"
            style={SHAPES[shape][artIndex % SHAPES[shape].length]}
          />
        )}
        {badge ? (
          <Badge
            badge={badge}
            // In select mode the title's checkbox (44 px, at the top left)
            // takes the corner: the badge sits just below it.
            className="absolute left-1.5 top-1.5 phone:left-2 phone:top-2 group-data-[selecting]/select:top-[54px]"
          />
        ) : null}
        {progress !== undefined ? (
          <span className="absolute inset-x-0 bottom-0 bg-scrim-strong px-2 py-1.5">
            <SegmentedProgress value={progress} segments={12} height={5} decorative />
          </span>
        ) : null}
      </span>{' '}
      {meta ? (
        <span className="order-3 mt-0.5 line-clamp-2 text-[11.5px] leading-snug text-text-2 phone:text-[13px]">
          {meta}
        </span>
      ) : null}{' '}
      {hint && !plain ? <span className="sr-only">{hint}</span> : null}
    </>
  )
  const { onFocus: railFocus, ...railRest } = rail ?? ({} as Partial<RailItemProps>)
  const { onFocus: actFocus, ...actRest } = interaction ?? {}
  const props: CardLinkProps = {
    ...railRest,
    ...actRest,
    onFocus: (e) => {
      railFocus?.()
      actFocus?.(e)
    },
    'aria-label': name,
    'data-poster': shape,
    'data-lifted': lifted ? 'true' : undefined,
    className: cx(
      'lift-on relative flex flex-none flex-col text-text no-underline hover:text-text',
      widths[shape][size],
      className,
    ),
  }
  const card = renderLink ? (
    renderLink(props, body)
  ) : href ? (
    <a href={href} {...props}>
      {body}
    </a>
  ) : (
    <span {...props}>{body}</span>
  )
  if (!overlay) return <>{card}</>
  return (
    <span
      className={cx(
        'relative block [&>[data-overlay]]:absolute [&>[data-overlay]]:right-1.5 [&>[data-overlay]]:top-1.5 [&>[data-overlay]]:z-[1]',
        widths[shape][size],
      )}
    >
      {card}
      {overlay}
    </span>
  )
}

/**
 * A still (version 2): a 16:9 picture with the same badge and caption as a
 * poster. Series' "Next episodes" use it, one card per series.
 */
export function StillCard(props: Omit<PosterCardProps, 'shape'>) {
  return <PosterCard {...props} shape="still" />
}
