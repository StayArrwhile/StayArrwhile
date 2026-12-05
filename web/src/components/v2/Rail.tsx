import { useCallback, useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { ChevronLeft, ChevronRight, cx } from '@/components/primitives'
import { useMotionAllowed } from '@/lib/useMotionAllowed'

/** What a rail gives each card for its link: one tab stop for the whole rail. */
export interface RailItemProps {
  tabIndex: 0 | -1
  'data-rail-item': ''
  onFocus: () => void
}

export interface RowProps {
  /** The row's heading (an h2 unless `level` says otherwise). */
  title: string
  level?: 2 | 3
  /** A short note after the heading ("1 at sea · 4 wanted"). */
  note?: ReactNode
  /** The link at the right ("See all"). */
  more?: ReactNode
  /** Things before the heading's note, such as a control. */
  children: ReactNode
  className?: string
}

/**
 * A row on a browse page (version 2): a section with a sentence-case
 * heading, an optional note and "See all", and its content (usually a
 * Rail). Rows sit `--row-gap` apart and keep to the page gutter.
 */
export function Row({ title, level = 2, note, more, children, className }: RowProps) {
  const id = useId()
  const Heading = level === 2 ? 'h2' : 'h3'
  return (
    <section aria-labelledby={id} className={cx('gut flex min-w-0 flex-col gap-3.5', className)}>
      <div className="flex min-h-7 flex-wrap items-baseline gap-x-3.5 gap-y-1">
        <Heading id={id} className="t-section m-0 scroll-mt-[calc(var(--topbar-h)+var(--safe-top)+32px)]">
          {title}
        </Heading>
        {note ? <span className="t-small">{note}</span> : null}
        {more ? <span className="ml-auto flex items-center text-sm font-semibold">{more}</span> : null}
      </div>
      {children}
    </section>
  )
}

export interface RailProps<T> {
  /** What the rail holds, for a screen reader ("Trending this week"). */
  label: string
  items: T[]
  itemKey: (item: T, index: number) => string | number
  /** Draws a card. Spread `rail` on the card's link so the rail has one tab stop. */
  render: (item: T, index: number, rail: RailItemProps) => ReactNode
  /** Called when the end comes near (to fetch the next page). */
  onEnd?: () => void
  /** Drawn after the last card (a skeleton while the next page loads). */
  tail?: ReactNode
  className?: string
}

/**
 * A rail (version 2): a sideways row of cards.
 *
 * Keyboard: the rail is one tab stop. Left and Right move along it, Home
 * and End jump to its ends, and Tab moves on to the next row, so 400
 * posters aren't 400 tab stops. A swipe, the wheel or the ‹ › buttons
 * (pointer only, from 640 px) scroll it. It bleeds to the screen's edge,
 * so a part-shown card says there is more to the right.
 */
export function Rail<T>({ label, items, itemKey, render, onEnd, tail, className }: RailProps<T>) {
  const scroller = useRef<HTMLUListElement>(null)
  const end = useRef<HTMLLIElement>(null)
  const [active, setActive] = useState(0)
  const [edges, setEdges] = useState({ back: false, on: false })
  const moving = useMotionAllowed()
  const current = Math.min(active, Math.max(0, items.length - 1))

  const measure = useCallback(() => {
    const el = scroller.current
    if (!el) return
    const back = el.scrollLeft > 4
    const on = el.scrollLeft + el.clientWidth < el.scrollWidth - 4
    setEdges((e) => (e.back === back && e.on === on ? e : { back, on }))
  }, [])
  useEffect(() => {
    measure()
    const el = scroller.current
    if (!el || typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [measure, items.length])

  useEffect(() => {
    const el = end.current
    const root = scroller.current
    if (!el || !root || !onEnd || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver((entries) => entries.some((e) => e.isIntersecting) && onEnd(), {
      root,
      rootMargin: '0px 400px 0px 0px',
    })
    io.observe(el)
    return () => io.disconnect()
  }, [onEnd, items.length])

  const focusAt = (i: number) => {
    const el = scroller.current?.querySelectorAll<HTMLElement>('[data-rail-item]')[i]
    if (!el) return
    setActive(i)
    el.focus({ preventScroll: true })
    el.scrollIntoView({ block: 'nearest', inline: 'nearest', behavior: moving ? 'smooth' : 'auto' })
  }
  const onKeyDown = (e: KeyboardEvent<HTMLUListElement>) => {
    if (e.altKey || e.ctrlKey || e.metaKey) return
    // Only from a card itself, not from a control inside one.
    if (!(e.target as HTMLElement).hasAttribute?.('data-rail-item')) return
    const last = items.length - 1
    const to =
      e.key === 'ArrowRight'
        ? Math.min(last, current + 1)
        : e.key === 'ArrowLeft'
          ? Math.max(0, current - 1)
          : e.key === 'Home'
            ? 0
            : e.key === 'End'
              ? last
              : -1
    if (to < 0) return
    e.preventDefault()
    if (to !== current) focusAt(to)
  }
  const page = (dir: 1 | -1) => {
    const el = scroller.current
    if (!el) return
    el.scrollBy({ left: dir * Math.max(200, el.clientWidth * 0.8), behavior: moving ? 'smooth' : 'auto' })
  }
  const arrow =
    'absolute top-0 z-10 hidden h-[calc(100%-56px)] w-11 items-center justify-center border-0 bg-scrim-strong text-text opacity-0 transition-opacity duration-[var(--dur-quick)] hover:text-text focus-visible:opacity-100 group-hover/rail:opacity-100 phone:flex'

  return (
    <div className={cx('group/rail relative -mx-[var(--gut)]', className)} data-rail="">
      {edges.back ? (
        <button
          type="button"
          tabIndex={-1}
          aria-label={`Scroll ${label} back`}
          onClick={() => page(-1)}
          className={cx(arrow, 'left-0 rounded-r-card')}
        >
          <ChevronLeft size={18} />
        </button>
      ) : null}
      {/* The keys are the cards' (the focusable links); the list hears them
          because it owns the rail's one tab stop. */}
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions */}
      <ul
        ref={scroller}
        aria-label={label}
        onKeyDown={onKeyDown}
        onScroll={measure}
        className="rail-scroll m-0 flex list-none snap-x snap-proximity scroll-px-[var(--gut)] gap-2.5 overflow-x-auto px-[var(--gut)] py-3 phone:gap-4"
        style={{ marginBlock: -12 }}
      >
        {items.map((it, i) => (
          <li key={itemKey(it, i)} className="flex-none snap-start">
            {render(it, i, {
              tabIndex: i === current ? 0 : -1,
              'data-rail-item': '',
              onFocus: () => setActive(i),
            })}
          </li>
        ))}
        {onEnd || tail ? (
          <li ref={end} aria-hidden="true" className="min-w-px flex-none">
            {tail}
          </li>
        ) : null}
      </ul>
      {edges.on ? (
        <button
          type="button"
          tabIndex={-1}
          aria-label={`Scroll ${label} on`}
          onClick={() => page(1)}
          className={cx(arrow, 'right-0 rounded-l-card')}
        >
          <ChevronRight size={18} />
        </button>
      ) : null}
    </div>
  )
}
