import { act, fireEvent, render, renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AnimateContext } from '@/lib/motion-context'
import { useCarousel } from './carousel'

// The shared slide logic (F1 banner, Discover spotlight, and the
// Overview's cross-fading Docked hero in v0.2.2).

const still = ({ children }: { children: ReactNode }) => (
  <AnimateContext.Provider value={false}>{children}</AnimateContext.Provider>
)

describe('useCarousel in fade mode', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('advances every advanceMs and wraps round', () => {
    const { result } = renderHook(() => useCarousel(3, { fade: true, advanceMs: 10_000 }))
    expect(result.current.index).toBe(0)
    expect(result.current.auto).toBe(true)
    act(() => void vi.advanceTimersByTime(9_999))
    expect(result.current.index).toBe(0)
    act(() => void vi.advanceTimersByTime(1))
    expect(result.current.index).toBe(1)
    act(() => void vi.advanceTimersByTime(10_000))
    expect(result.current.index).toBe(2)
    act(() => void vi.advanceTimersByTime(10_000))
    expect(result.current.index).toBe(0)
  })

  it('holds on hover and focus, and on Pause', () => {
    const { result } = renderHook(() => useCarousel(3, { fade: true, advanceMs: 10_000 }))
    act(() => result.current.hold.onMouseEnter())
    act(() => void vi.advanceTimersByTime(30_000))
    expect(result.current.index).toBe(0)
    act(() => result.current.hold.onMouseLeave())
    act(() => result.current.setPaused(true))
    act(() => void vi.advanceTimersByTime(30_000))
    expect(result.current.index).toBe(0)
    act(() => result.current.setPaused(false))
    act(() => void vi.advanceTimersByTime(10_000))
    expect(result.current.index).toBe(1)
  })

  it('stays still when motion is off, but the dots still move it', () => {
    const { result } = renderHook(() => useCarousel(3, { fade: true, advanceMs: 10_000 }), { wrapper: still })
    expect(result.current.auto).toBe(false)
    act(() => void vi.advanceTimersByTime(60_000))
    expect(result.current.index).toBe(0)
    act(() => result.current.go(2))
    expect(result.current.index).toBe(2)
    act(() => result.current.go(3))
    expect(result.current.index).toBe(0)
  })

  it('one slide never moves; a shrinking list stays in range', () => {
    const { result, rerender } = renderHook(({ n }) => useCarousel(n, { fade: true }), {
      initialProps: { n: 4 },
    })
    act(() => result.current.go(3))
    rerender({ n: 2 })
    expect(result.current.index).toBe(1)
    rerender({ n: 1 })
    expect(result.current.auto).toBe(false)
  })
})

// Field notes item 111 (v0.4.2): a scrolling track, as the Films banner has.
describe('useCarousel with a scrolling track', () => {
  const width = 1000
  let api: ReturnType<typeof useCarousel>
  function Track({ n }: { n: number }) {
    api = useCarousel(n, { advanceMs: 600_000 })
    return <div data-testid="track" ref={api.track} onScroll={api.onScroll} />
  }
  function setup(n: number) {
    const { getByTestId } = render(<Track n={n} />)
    const el = getByTestId('track')
    Object.defineProperty(el, 'clientWidth', { configurable: true, value: width })
    const calls: number[] = []
    el.scrollTo = ((o: ScrollToOptions) => void calls.push(o.left ?? 0)) as typeof el.scrollTo
    // Where the browser has scrolled to, and its scroll event.
    const at = (left: number) => {
      el.scrollLeft = left
      fireEvent.scroll(el)
    }
    return { calls, at }
  }

  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('Next then Previous during the first smooth scroll ends on the slide asked for', () => {
    const { calls, at } = setup(2)
    act(() => api.go(1))
    at(300) // Next's smooth scroll is on its way
    act(() => api.go(0))
    expect(api.index).toBe(0)
    // The interrupted scroll settles on Next's slide (seen under load, CI-like).
    at(width)
    expect(api.index, 'a scroll position on the way is not the current slide').toBe(0)
    act(() => void vi.advanceTimersByTime(150))
    // It goes back to the slide asked for, at once.
    expect(calls.at(-1)).toBe(0)
    at(0)
    expect(api.index).toBe(0)
  })

  it('Previous before Next has moved at all still ends on the slide asked for', () => {
    // The preflight's run: the keys 18 ms apart, the track not yet moving.
    const { calls, at } = setup(2)
    act(() => api.go(1))
    act(() => api.go(0))
    expect(api.index).toBe(0)
    // Next's scroll carries on and settles on its slide.
    at(400)
    at(width)
    expect(api.index, 'the scroll Next started is not a swipe').toBe(0)
    act(() => void vi.advanceTimersByTime(150))
    expect(calls.at(-1)).toBe(0)
    at(0)
    expect(api.index).toBe(0)
  })

  it('positions on the way are skipped, and arriving ends the wait', () => {
    const { calls, at } = setup(3)
    act(() => api.go(2))
    at(700)
    at(1500)
    expect(api.index).toBe(2)
    at(2 * width)
    act(() => void vi.advanceTimersByTime(2000))
    expect(calls).toEqual([2 * width]) // no correction needed
    // After arriving, a swipe of the viewer's own moves it again.
    at(width)
    expect(api.index).toBe(1)
  })

  it('a swipe with nothing asked for follows the slide most in view', () => {
    const { calls, at } = setup(3)
    at(1600)
    expect(api.index).toBe(2)
    at(400)
    expect(api.index).toBe(0)
    expect(calls).toEqual([])
  })

  it('with no scroll event at all, it still ends on the slide asked for', () => {
    const { calls } = setup(3)
    act(() => api.go(1))
    expect(calls).toEqual([width])
    act(() => void vi.advanceTimersByTime(1500))
    // The track never moved: it is sent there at once.
    expect(calls).toEqual([width, width])
  })
})
