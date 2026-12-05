import type { CSSProperties, ReactNode } from 'react'
import { cx } from './cx'

export interface HeroBackdropProps {
  /**
   * Placeholder artwork until real TMDB/Plex art is wired in (phase 2):
   * "sun" (brass disc + rings), "rings" (outline rings, idle), or "none".
   */
  art?: 'sun' | 'rings' | 'none'
  /** Real backdrop image URL; replaces the placeholder geometry. */
  image?: string
  /**
   * Artwork drawn by the caller in place of image (the Overview's
   * cross-fading Docked backdrops, F3). It fills the hero, under the
   * content.
   */
  layer?: ReactNode
  /** Where the sun/rings sit: right offset (%) and top (px). */
  sun?: { right: string; top: number; size: number }
  /** Extra classes for the sun disc, e.g. to hide it on phones. */
  sunClassName?: string
  /** Stepped horizon bands (Empty) or rolling hills (Overview, Setup). */
  ground?: 'hills' | 'bands'
  minHeight?: number
  className?: string
  labelledBy?: string
  label?: string
  children: ReactNode
}

/**
 * Full-width hero backdrop. Content sits bottom-left, instruments on the
 * right in glass panels. The only gradient allowed is the dark fade under
 * real artwork for legibility.
 */
export function HeroBackdrop({
  art = 'sun',
  image,
  layer,
  sun = { right: '-3%', top: -90, size: 480 },
  sunClassName,
  ground = 'hills',
  minHeight = 640,
  className,
  labelledBy,
  label,
  children,
}: HeroBackdropProps) {
  const ring = (extra: number, line: string): CSSProperties => ({
    width: sun.size + extra,
    height: sun.size + extra,
    right: `calc(${sun.right} - ${extra / 2}px)`,
    top: sun.top - extra / 2,
    borderColor: line,
  })
  return (
    <section
      aria-labelledby={labelledBy}
      aria-label={label}
      className={cx('relative flex flex-col overflow-clip bg-hero', className)}
      style={{ minHeight }}
    >
      {layer ? (
        <div aria-hidden="true" className="pointer-events-none absolute inset-0">
          {layer}
        </div>
      ) : image ? (
        <>
          <img src={image} alt="" className="absolute inset-0 h-full w-full object-cover" />
          <div
            aria-hidden="true"
            className="absolute inset-x-0 bottom-0 h-2/3"
            style={{ background: 'linear-gradient(to bottom, transparent, var(--bg))' }}
          />
        </>
      ) : (
        <div aria-hidden="true" className="pointer-events-none absolute inset-0">
          {art === 'sun' && (
            <div
              className={cx('absolute rounded-full bg-brass transition-[top] duration-500', sunClassName)}
              style={{ width: sun.size, height: sun.size, right: sun.right, top: sun.top }}
            />
          )}
          {art === 'rings' && (
            <div
              className="absolute box-border rounded-full border-2 border-brass"
              style={{ width: sun.size, height: sun.size, right: sun.right, top: sun.top }}
            />
          )}
          {art !== 'none' && (
            <>
              <div
                className="absolute box-border rounded-full border transition-[top] duration-500"
                style={ring(240, 'var(--line-on-hero-strong)')}
              />
              <div
                className="absolute box-border rounded-full border transition-[top] duration-500"
                style={ring(480, 'var(--line-on-hero-faint)')}
              />
            </>
          )}
          {ground === 'hills' ? (
            <>
              <div
                className="absolute h-[600px] rounded-[50%] bg-hero-deep"
                style={{ left: '-15%', right: '-5%', bottom: -330 }}
              />
              <div
                className="absolute h-[600px] rounded-[50%] bg-hero-deeper"
                style={{ left: '-5%', right: '-25%', bottom: -420 }}
              />
              <div
                className="absolute h-[600px] rounded-[50%] bg-bg"
                style={{ left: '-20%', right: '-20%', bottom: -520 }}
              />
            </>
          ) : (
            <>
              <div className="absolute inset-x-0 bottom-0 h-[150px] border-t border-line-on-hero-strong bg-hero-deep" />
              <div className="absolute inset-x-0 bottom-0 h-24 border-t border-line-on-hero-faint bg-hero-deeper" />
              <div className="absolute inset-x-0 bottom-0 h-11 border-t border-line-on-hero-faint bg-bg" />
            </>
          )}
        </div>
      )}
      <div className="relative flex flex-1 flex-col">{children}</div>
    </section>
  )
}
