import { useWindowVirtualizer } from '@tanstack/react-virtual'
import { useLayoutEffect, useState, type ReactNode } from 'react'
import { cx } from '@/components/primitives'

/**
 * A window-virtualised grid of fixed-size cards (Series and Music, phase 9;
 * Films has its own because it pages from the server). Only the rows near
 * the viewport are in the DOM, so a library of thousands scrolls smoothly.
 * Each card is a listitem in one list, so screen readers still hear "list,
 * N items".
 */
interface GridProps<T> {
  items: T[]
  itemKey: (item: T) => string | number
  render: (item: T, index: number) => ReactNode
  label: string
  /** Fixed card width (Series posters), or… */
  cardWidth?: number
  /** …cards that stretch to fill, at least this wide (Music squares). */
  minCardWidth?: number
  /** Height of one row of cards, or a function of the card width. */
  rowHeight: number | ((cardWidth: number) => number)
  gapX?: number
  gapY?: number
  /** Up to this many cards render plainly (find-in-page works); more are virtualised. */
  plainUpTo?: number
}

/**
 * A grid of cards. Up to plainUpTo (200) it is an ordinary list, so the
 * browser's find-in-page sees every title; beyond that only the rows near
 * the viewport are in the DOM.
 */
export function VirtualCardGrid<T>(props: GridProps<T>) {
  const {
    items,
    itemKey,
    render,
    label,
    cardWidth,
    minCardWidth,
    gapX = 16,
    gapY = 28,
    plainUpTo = 200,
  } = props
  if (items.length <= plainUpTo) {
    return (
      <ul
        aria-label={label}
        // v0.2.4: fixed-width cards make two columns on a phone (the cards
        // fill them, see PosterCard's fluid), not one with half the screen empty.
        className={cx('m-0 grid list-none p-0', !!cardWidth && 'max-phone:!grid-cols-2')}
        style={{
          gridTemplateColumns: cardWidth
            ? `repeat(auto-fill, ${cardWidth}px)`
            : `repeat(auto-fill, minmax(${minCardWidth ?? 176}px, 1fr))`,
          columnGap: gapX,
          rowGap: gapY,
        }}
      >
        {items.map((it, i) => (
          <li key={itemKey(it)}>{render(it, i)}</li>
        ))}
      </ul>
    )
  }
  return <Virtual {...props} />
}

function Virtual<T>({
  items,
  itemKey,
  render,
  label,
  cardWidth,
  rowHeight,
  minCardWidth,
  gapX = 16,
  gapY = 28,
}: GridProps<T>) {
  const [el, setEl] = useState<HTMLDivElement | null>(null)
  const [box, setBox] = useState({ width: 0, top: 0 })
  useLayoutEffect(() => {
    if (!el) return
    const measure = () =>
      setBox({ width: el.clientWidth, top: el.getBoundingClientRect().top + window.scrollY })
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    ro.observe(document.body)
    return () => ro.disconnect()
  }, [el])
  const min = cardWidth ?? minCardWidth ?? 176
  const fit = Math.max(1, Math.floor((box.width + gapX) / (min + gapX)))
  // At least two fixed-width cards a row on a phone, shrunk to fit (v0.2.4).
  const cols = cardWidth && fit < 2 && box.width >= 240 + gapX ? 2 : fit
  const width =
    cols > fit ? (box.width - gapX) / 2 : (cardWidth ?? Math.max(min, (box.width - gapX * (cols - 1)) / cols))
  const rowH = typeof rowHeight === 'function' ? rowHeight(width) : rowHeight
  const lines = Math.ceil(items.length / cols)
  const v = useWindowVirtualizer({
    count: lines,
    estimateSize: () => rowH + gapY,
    overscan: 3,
    scrollMargin: box.top,
  })
  return (
    <div
      ref={setEl}
      role="list"
      aria-label={`${label}, ${items.length}`}
      style={{ height: v.getTotalSize(), position: 'relative', overflowX: 'clip' }}
    >
      {box.width > 0
        ? v.getVirtualItems().map((line) => (
            <div
              key={line.key}
              className="absolute left-0 top-0 flex w-full"
              style={{ transform: `translateY(${line.start - v.options.scrollMargin}px)`, gap: gapX }}
            >
              {Array.from({ length: cols }, (_, c) => {
                const i = line.index * cols + c
                const it = items[i]
                if (it === undefined) return null
                return (
                  <div key={itemKey(it)} role="listitem" style={{ width, flex: 'none' }}>
                    {render(it, i)}
                  </div>
                )
              })}
            </div>
          ))
        : null}
    </div>
  )
}
