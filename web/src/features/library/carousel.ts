import { useCallback, useEffect, useRef, useState, type FocusEvent, type KeyboardEvent } from 'react'
import { useMotionAllowed } from '@/lib/useMotionAllowed'

/** How long a slide shows before the next, while nothing holds it. */
export const ADVANCE_MS = 7000

/**
 * The slide logic of the F1 banner, shared with Discover's spotlight (F2):
 * a horizontally scrolling track of full-width slides that
 * - advances every 7 s while nothing holds it (hover, focus, the pause
 *   button, a hidden tab) and stays still under prefers-reduced-motion;
 * - follows swipes and scrolls (the slide most in view is the current one);
 * - moves with the arrow keys while focus is inside (the WAI-ARIA carousel
 *   pattern).
 * Spread `hold` on the carousel's <section> and give `track` and `onScroll`
 * to the scrolling element.
 *
 * With `fade` there is no track: slides sit on top of each other and the
 * page cross-fades to `index` (the Overview's Docked hero, F3).
 */
export function useCarousel(n: number, opts: { advanceMs?: number; fade?: boolean } = {}) {
  const advanceMs = opts.advanceMs ?? ADVANCE_MS
  const fade = opts.fade ?? false
  const moving = useMotionAllowed()
  const track = useRef<HTMLDivElement>(null)
  const [index, setIndex] = useState(0)
  const [held, setHeld] = useState(false) // hover or focus
  const [paused, setPaused] = useState(false) // the pause button
  // The slides can change under us (a title was asked for): stay in range.
  const current = n > 0 ? Math.min(index, n - 1) : 0
  // The slide go() asked for, until the track is there (field notes item
  // 111). The scroll positions on the way aren't the current slide: Next
  // then Previous while the first smooth scroll was still moving used to
  // settle on Next's slide, and onScroll took that as the current one.
  const target = useRef<number | null>(null)
  const settle = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(settle.current), [])

  // Once the scroll has been quiet for `ms`: on the slide asked for, done;
  // anywhere else, straight there.
  const settleLater = useCallback((ms: number) => {
    window.clearTimeout(settle.current)
    settle.current = window.setTimeout(() => {
      const el = track.current
      const to = target.current
      target.current = null
      if (!el || to === null || el.clientWidth === 0) return
      if (Math.abs(el.scrollLeft - to * el.clientWidth) > 1)
        el.scrollTo({ left: to * el.clientWidth, behavior: 'auto' })
    }, ms)
  }, [])

  const go = useCallback(
    (i: number) => {
      if (n === 0) return
      const to = ((i % n) + n) % n
      if (fade) {
        setIndex(to)
        return
      }
      const el = track.current
      if (!el) return
      setIndex(to)
      // Already there, with no other scroll on its way: nothing to do. With
      // one on its way (Next, then Previous before the track had moved),
      // that scroll still runs, so wait for it and come back here.
      if (target.current === null && Math.abs(el.scrollLeft - to * el.clientWidth) <= 1) return
      target.current = to
      el.scrollTo({ left: to * el.clientWidth, behavior: moving ? 'smooth' : 'auto' })
      // If no scroll event comes at all, still end up there.
      settleLater(1500)
    },
    [n, moving, fade, settleLater],
  )

  const onScroll = () => {
    const el = track.current
    if (!el || el.clientWidth === 0) return
    if (target.current !== null) {
      // On the way to the slide asked for: arrived, or wait for it to settle.
      if (Math.abs(el.scrollLeft - target.current * el.clientWidth) <= 1) {
        target.current = null
        window.clearTimeout(settle.current)
      } else {
        settleLater(150)
      }
      return
    }
    // A swipe or a scroll of the viewer's own: the slide most in view.
    const i = Math.round(el.scrollLeft / el.clientWidth)
    if (i !== current && i >= 0 && i < n) setIndex(i)
  }

  const auto = moving && !held && !paused && n > 1
  useEffect(() => {
    if (!auto) return
    const t = window.setTimeout(() => {
      if (document.visibilityState === 'visible') go(current + 1)
    }, advanceMs)
    return () => window.clearTimeout(t)
  }, [auto, current, go, advanceMs])

  const hold = {
    onMouseEnter: () => setHeld(true),
    onMouseLeave: () => setHeld(false),
    onFocus: () => setHeld(true),
    onBlur: (e: FocusEvent<HTMLElement>) => {
      if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setHeld(false)
    },
    onKeyDown: (e: KeyboardEvent<HTMLElement>) => {
      if (e.key === 'ArrowRight') {
        e.preventDefault()
        go(current + 1)
      } else if (e.key === 'ArrowLeft') {
        e.preventDefault()
        go(current - 1)
      }
    },
  }

  return { track, index: current, go, onScroll, auto, moving, paused, setPaused, hold }
}

// The scrim keeps text on the artwork at 4.5:1 or better: the bottom and
// left, where the words sit, fade to the page colour (tokens, mixed).
export const heroScrim = [
  'linear-gradient(to top, var(--bg) 0%, color-mix(in srgb, var(--bg) 88%, transparent) 34%, color-mix(in srgb, var(--bg) 35%, transparent) 70%, transparent 100%)',
  'linear-gradient(to right, color-mix(in srgb, var(--bg) 92%, transparent) 0%, color-mix(in srgb, var(--bg) 60%, transparent) 45%, transparent 75%)',
].join(', ')
