import type { CSSProperties, ReactNode } from 'react'
import { cx } from '@/components/primitives'

export interface HeroProps {
  /** The backdrop. Without one, a plain dark ground. */
  image?: string
  /** Load the picture at once (the first slide) or when it is near. */
  eager?: boolean
  /**
   * `tall` (a landing page), `short` (Discover's spotlight) or `banner`
   * (the library pages, so the first row shows under it).
   */
  height?: 'tall' | 'short' | 'banner'
  /** The slow pan (motion 2 of 4). Off for a hero that isn't the current slide. */
  pan?: boolean
  /** Bottom right, from 640 px: slide controls. */
  corner?: ReactNode
  /**
   * A title's poster (v0.3.2), beside the words from 900 px. It and the
   * words share the left of the picture, where the scrim is strong.
   */
  poster?: ReactNode
  /** Top left, under the bar: the way back (a chip on the strong scrim). */
  back?: ReactNode
  className?: string
  children: ReactNode
}

// The least a hero stands. Words that need more (a long title on two
// lines, with a sentence under it) make it taller: they never slide up
// under the top bar.
const heights: Record<NonNullable<HeroProps['height']>, string> = {
  tall: 'min-h-[440px] phone:min-h-[500px]',
  short: 'min-h-[330px] phone:min-h-[400px]',
  banner: 'min-h-[300px] phone:min-h-[340px]',
}

/**
 * How long a title is, for its size: 64, 52 or 40 px (36, 32 or 26 on a
 * phone), so a long title never overflows and a short one fills the space.
 */
export function titleLength(title: string): 's' | 'm' | 'l' {
  const n = [...title].length
  return n <= 14 ? 's' : n <= 26 ? 'm' : 'l'
}

/**
 * The longest word in a title, in letters (4 at least). A hero's title is
 * never larger than fits that word on one line of its column, so a word is
 * never broken ("NORTHLIGH / T").
 */
export function longestWord(title: string): number {
  return Math.max(4, ...title.split(/[\s\u2010-\u2015-]+/).map((w) => [...w].length))
}

/**
 * A hero's title: the one piece of wide, capital display type on the page.
 * With `logo` (TMDB's logo art, from v0.3.2) the picture stands in and the
 * name is kept for screen readers.
 */
export function HeroTitle({
  children,
  as: Tag = 'h2',
  logo,
  id,
}: {
  children: string
  as?: 'h1' | 'h2'
  logo?: string
  id?: string
}) {
  if (logo) {
    return (
      <Tag id={id} className="m-0">
        <img src={logo} alt={children} className="block max-h-[120px] max-w-full object-contain" />
      </Tag>
    )
  }
  return (
    <Tag
      id={id}
      className="t-hero m-0 text-text"
      data-len={titleLength(children)}
      style={{ '--hero-word': longestWord(children) } as CSSProperties}
    >
      {children}
    </Tag>
  )
}

/**
 * Hero (version 2; replaces HeroBackdrop and GlassPanel on the screens that
 * have moved): artwork edge to edge with the words bottom left.
 *
 * Text never sits on the picture itself, only on a scrim token: the side
 * scrim from 900 px (the words keep to the left 52%), the rising scrim
 * below that (the words are at the bottom; only the title stands on it
 * bare), and a band under the top bar. Each is checked against pure white
 * artwork (styles/contrast.test.ts). A sentence in a hero (`t-lead`) is
 * shown from 900 px only.
 *
 * The words stand at the bottom, clear of the top bar: a hero is as tall
 * as its `height` at least, and taller when its words need it.
 */
export function Hero({
  image,
  eager,
  height = 'tall',
  pan,
  corner,
  poster,
  back,
  className,
  children,
}: HeroProps) {
  const words = 'flex flex-col items-start gap-2.5 [container-type:inline-size] wide:gap-3.5'
  return (
    <div
      className={cx(
        'pan-hold relative flex flex-col justify-end overflow-hidden bg-hero-deeper',
        heights[height],
        className,
      )}
    >
      {image ? (
        <img
          src={image}
          alt=""
          loading={eager ? 'eager' : 'lazy'}
          className={cx('absolute -inset-[3%] h-[106%] w-[106%] max-w-none object-cover', pan && 'pan')}
        />
      ) : null}
      <span
        aria-hidden="true"
        className="absolute inset-0 [background:var(--scrim-up)] wide:[background:var(--scrim-left)]"
      />
      <span
        aria-hidden="true"
        className="absolute inset-x-0 bottom-0 top-[55%] hidden [background:var(--scrim-bottom)] wide:block"
      />
      {back ? (
        <div className="absolute left-[max(var(--gut),var(--safe-left))] top-[calc(var(--topbar-h)+var(--safe-top)+12px)] z-[1]">
          {back}
        </div>
      ) : null}
      {poster ? (
        <div
          data-hero-words=""
          className={cx(
            'relative mx-[var(--gut)] mb-5 flex items-end gap-6 phone:mb-8 wide:mb-10 wide:w-[min(660px,calc(52%-var(--gut)))]',
            back
              ? 'mt-[calc(var(--topbar-h)+var(--safe-top)+68px)]'
              : 'mt-[calc(var(--topbar-h)+var(--safe-top)+12px)]',
          )}
        >
          <div className="hidden w-[150px] flex-none wide:block">{poster}</div>
          <div className={cx('min-w-0 flex-1', words)}>{children}</div>
        </div>
      ) : (
        <div
          data-hero-words=""
          className={cx(
            'relative mx-[var(--gut)] mb-5 phone:mb-8 wide:mb-10 wide:w-[min(560px,calc(52%-var(--gut)))]',
            back
              ? 'mt-[calc(var(--topbar-h)+var(--safe-top)+68px)]'
              : 'mt-[calc(var(--topbar-h)+var(--safe-top)+12px)]',
            words,
          )}
        >
          {children}
        </div>
      )}
      {corner ? (
        <div className="absolute bottom-10 right-[var(--gut)] hidden items-center gap-2 wide:flex">
          {corner}
        </div>
      ) : null}
    </div>
  )
}
