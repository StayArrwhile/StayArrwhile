import type { CSSProperties, ReactNode } from 'react'
import { cx, toneBorder, toneText, type Tone } from './cx'
import { SegmentedProgress } from './SegmentedProgress'

/** Placeholder art shapes (CSS geometry) until real posters arrive in phase 2. */
const SHAPES: CSSProperties[] = [
  { width: 109, height: 109, borderRadius: '50%', top: 26, left: 33 },
  { width: 229, height: 114, borderRadius: '176px 176px 0 0', top: 79, left: -26 },
  { width: 123, height: 123, borderRadius: '50%', top: 21, left: 26 },
  { width: 299, height: 299, borderRadius: '50%', top: 111, left: -62 },
]

export interface PosterCardProps {
  title: string
  /** Line under the poster, e.g. "S2E4 · eta 00:48 · qBit". */
  status?: string
  href?: string
  /** Real poster image. */
  image?: string
  /** Index into placeholder shapes, for variety in rails. */
  artIndex?: number
  /** Corner tag, e.g. "↓ 62%", "▲ WANTED", "REQ · MIA". */
  tag?: { text: string; tone: Tone }
  /** 0–1 download progress, shown as segments in the title bar. */
  progress?: number
  /** Dashed outline with no title: an empty slot in an empty rail. */
  placeholder?: boolean
  /** Square artwork (album covers, phase 8): 176×176. */
  square?: boolean
  /** 128×192 below 640 px, so a phone rail shows two and a half (Discover, F2). */
  compact?: boolean
  /**
   * Fills the width it is given, at 2:3 (or square), below 640 px: a
   * phone grid of two columns (v0.2.4). 176 px wide from 640 px.
   */
  fluid?: boolean
  /**
   * Lets the router supply its own link (client-side navigation) in place of
   * the plain <a href>: called with the card's class list and its contents.
   */
  renderLink?: (className: string, children: ReactNode) => ReactNode
  className?: string
}

/** Poster card: 176×264, 4 px radius, dark glass title bar, optional overlays. */
export function PosterCard({
  title,
  status,
  href,
  image,
  artIndex = 0,
  tag,
  progress,
  placeholder,
  square,
  compact,
  fluid,
  renderLink,
  className,
}: PosterCardProps) {
  const width = fluid ? 'w-full phone:w-[176px]' : compact ? 'w-[128px] phone:w-[176px]' : 'w-[176px]'
  const height = fluid
    ? square
      ? 'aspect-square phone:aspect-auto phone:h-[176px]'
      : 'aspect-[2/3] phone:aspect-auto phone:h-[264px]'
    : square
      ? compact
        ? 'h-[128px] phone:h-[176px]'
        : 'h-[176px]'
      : compact
        ? 'h-[192px] phone:h-[264px]'
        : 'h-[264px]'
  if (placeholder) {
    const shape = SHAPES[artIndex % SHAPES.length]
    return (
      <span aria-hidden="true" className={cx('flex flex-none flex-col gap-2', width, className)}>
        <span
          className={cx(
            'relative block overflow-hidden rounded-md border border-dashed border-line-strong',
            width,
            height,
          )}
        >
          <span className="absolute box-border block border border-line-strong" style={shape} />
          <span className="absolute inset-x-3 bottom-3.5 flex flex-col gap-[7px]">
            <span
              className="block h-2.5 rounded-[1px] bg-line"
              style={{ width: `${70 + (artIndex % 3) * 14}%` }}
            />
            <span
              className="block h-1.5 rounded-[1px] bg-panel-active"
              style={{ width: `${40 + (artIndex % 2) * 20}%` }}
            />
          </span>
        </span>
        <span className="mt-1 block h-2 w-24 rounded-[1px] bg-panel-active" />
      </span>
    )
  }

  const body: ReactNode = (
    <>
      <span
        className={cx('relative block overflow-hidden rounded-md border border-line bg-hero', width, height)}
      >
        {image ? (
          <img src={image} alt="" className="absolute inset-0 h-full w-full object-cover" loading="lazy" />
        ) : (
          <span
            aria-hidden="true"
            className="absolute box-border block bg-brass/80"
            style={SHAPES[artIndex % SHAPES.length]}
          />
        )}
        {tag ? (
          <span
            className={cx(
              'absolute left-2.5 top-2.5 rounded-sm border bg-glass px-[7px] py-[3px] font-mono text-[11px] font-semibold tracking-[0.06em]',
              toneBorder[tag.tone],
              toneText[tag.tone],
            )}
          >
            {tag.text}
          </span>
        ) : null}
        <span
          className={cx(
            'absolute inset-x-0 bottom-0 flex flex-col gap-[7px] border-t border-line-on-hero bg-glass pb-3 pt-2.5',
            compact ? 'px-2.5 phone:px-3' : 'px-3',
          )}
        >
          <span
            className={cx(
              'type-display break-words leading-[1.05] hyphens-auto',
              compact ? 'text-[12px] phone:text-[15px]' : 'text-[15px]',
            )}
            style={{ fontStretch: '118%' }}
          >
            {title}
          </span>
          {progress !== undefined ? (
            <SegmentedProgress value={progress} segments={12} height={6} decorative />
          ) : null}
        </span>
      </span>
      {status ? <span className="font-mono text-xs leading-[1.4] text-text-2">{status}</span> : null}
    </>
  )
  const cls = cx('flex flex-none flex-col gap-2 text-text no-underline hover:text-text', width, className)
  if (renderLink) return <>{renderLink(cls, body)}</>
  return href ? (
    <a href={href} className={cls}>
      {body}
    </a>
  ) : (
    <span className={cls}>{body}</span>
  )
}

export interface AddCardProps {
  label: string
  note?: string
  href?: string
  onClick?: () => void
}

/** Brass-outlined "add" slot that leads an empty rail. */
export function AddCard({ label, note, href, onClick }: AddCardProps) {
  const inner = (
    <>
      <span className="relative box-border flex h-[264px] w-[176px] flex-col items-center justify-center gap-3.5 rounded-md border border-brass bg-panel p-4 text-center">
        <span
          aria-hidden="true"
          className="flex h-14 w-14 items-center justify-center rounded-full border border-brass text-brass"
        >
          <svg
            width="22"
            height="22"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="2"
            strokeLinecap="round"
          >
            <path d="M12 5v14M5 12h14" />
          </svg>
        </span>
        <span className="type-display text-[15px] leading-[1.1]" style={{ fontStretch: '118%' }}>
          {label}
        </span>
      </span>
      {note ? <span className="font-mono text-xs leading-[1.4] text-text-2">{note}</span> : null}
    </>
  )
  const cls = 'flex w-[176px] flex-none flex-col gap-2 text-left text-text no-underline hover:text-text'
  return href ? (
    <a href={href} className={cls}>
      {inner}
    </a>
  ) : (
    <button type="button" onClick={onClick} className={cx(cls, 'border-0 bg-transparent p-0 font-sans')}>
      {inner}
    </button>
  )
}
