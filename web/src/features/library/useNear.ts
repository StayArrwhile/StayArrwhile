import { useEffect, useRef, useState } from 'react'

/**
 * Starts true once the element comes within `margin` of the screen, so a
 * row below the fold doesn't load until it is about to be seen. `start`
 * makes it true from the beginning (the first rows).
 */
export function useNear<T extends HTMLElement>(margin: string, start: boolean) {
  const ref = useRef<T>(null)
  const [near, setNear] = useState(start)
  useEffect(() => {
    if (near) return
    const el = ref.current
    if (!el || typeof IntersectionObserver === 'undefined') {
      setNear(true)
      return
    }
    const io = new IntersectionObserver((entries) => entries.some((e) => e.isIntersecting) && setNear(true), {
      rootMargin: margin,
    })
    io.observe(el)
    return () => io.disconnect()
  }, [near, margin])
  return [ref, near] as const
}
