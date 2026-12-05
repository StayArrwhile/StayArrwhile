import { useEffect, useState } from 'react'

/** Follows a media query. */
export function useMediaQuery(query: string): boolean {
  const [on, setOn] = useState(() =>
    typeof window !== 'undefined' && window.matchMedia ? window.matchMedia(query).matches : false,
  )
  useEffect(() => {
    if (!window.matchMedia) return
    const mq = window.matchMedia(query)
    const sync = () => setOn(mq.matches)
    sync()
    mq.addEventListener?.('change', sync)
    return () => mq.removeEventListener?.('change', sync)
  }, [query])
  return on
}

/** True below 640 px (the phone layout: bottom tabs, sheets from the bottom). */
export function useIsPhone(): boolean {
  return useMediaQuery('(max-width: 639.98px)')
}

/**
 * True where a tap, not a resting pointer, is how things are opened: a
 * phone's width, or a touch screen with no hover. Posters there open the
 * peek sheet instead of the preview card.
 */
export function useTapToPeek(): boolean {
  const phone = useIsPhone()
  const touch = useMediaQuery('(hover: none) and (pointer: coarse)')
  return phone || touch
}
