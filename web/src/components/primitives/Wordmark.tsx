import type { CSSProperties } from 'react'
import { SOFA, WORDMARK } from './brand.gen'
import { cx } from './cx'

// The brand (F28, docs/brand): a line-drawn sofa on a teal wave, and the name
// in lowercase Fraunces with "arr" in brass italic and the i of "while" drawn
// as a brass anchor. The shapes come from docs/brand/masters.cjs (brand.gen.ts);
// the colours are tokens. The sofa is decorative; the wordmark's accessible name
// is "StayArrwhile".

const { width: WM_W, height: WM_H, descent: WM_DESCENT } = WORDMARK

/**
 * The sofa on its wave. `height` is in pixels; the lines thicken as it shrinks,
 * so they stay at least 1.5 px wide.
 */
export function Logo({ height = 22, className }: { height?: number; className?: string }) {
  const stroke = Math.round(Math.max(3, (1.5 * 66) / height) * 100) / 100
  return (
    <svg
      aria-hidden="true"
      height={height}
      width={Math.round((height * 130) / 66)}
      viewBox={SOFA.viewBox}
      fill="none"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={cx('flex-none', className)}
    >
      <path d={SOFA.lines} stroke="var(--text)" strokeWidth={stroke} />
      <path d={SOFA.wave} stroke="var(--teal)" strokeWidth={stroke} />
    </svg>
  )
}

/**
 * "stay" + brass italic "arr" + "while" with the anchor-i, as outlines. `size`
 * is the font size in pixels; the letters take the current text colour, and it
 * sits on the baseline when set inline in a sentence.
 */
export function Wordmark({
  className,
  size = 19,
  style,
}: {
  className?: string
  size?: number
  style?: CSSProperties
}) {
  const h = (size * WM_H) / 100
  return (
    <svg
      role="img"
      aria-label="StayArrwhile"
      height={Math.round(h * 100) / 100}
      width={Math.round(((h * WM_W) / WM_H) * 100) / 100}
      viewBox={WORDMARK.viewBox}
      className={cx('flex-none', className)}
      style={{ verticalAlign: `${-Math.round(((size * WM_DESCENT) / 100) * 100) / 100}px`, ...style }}
    >
      <path d={WORDMARK.text} fill="currentColor" />
      <path d={WORDMARK.brass} fill="var(--brass-house)" />
    </svg>
  )
}

/**
 * The stacked lockup: the sofa, the name close below it, and the tagline. For
 * the sign-in and setup screens. `size` is the name's font size.
 */
export function BrandLockup({
  size = 34,
  tagline = false,
  className,
}: {
  size?: number
  tagline?: boolean
  className?: string
}) {
  // the sofa spans a little over half the name; the wave's lowest point sits
  // about a tenth of the font size above the tallest letter (X1, "close")
  const sofaH = Math.round(size * 1.69)
  return (
    <div className={cx('flex flex-col items-center text-text', className)}>
      <Logo height={sofaH} />
      <Wordmark size={size} style={{ marginTop: -Math.round(size * 0.05) }} />
      {tagline ? <Tagline size={size} /> : null}
    </div>
  )
}

/** "Drop anchor. Stay a while." in Fraunces italic, under a name of font size `size`. */
export function Tagline({ size = 34, className }: { size?: number; className?: string }) {
  return (
    <p
      className={cx('m-0 font-brand italic text-text-2', className)}
      style={{ fontSize: Math.round(size * 0.38 * 10) / 10, marginTop: Math.round(size * 0.12) }}
    >
      Drop anchor. Stay a while.
    </p>
  )
}
