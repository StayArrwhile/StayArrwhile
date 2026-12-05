import { useEffect, type RefObject } from 'react'
import { ApiError } from '@/api/client'

/**
 * After a save the server refused, move focus to the first field it flagged
 * and bring it into view (field notes item 8: the field at fault was off
 * screen at the top of a long form). Fields mark themselves aria-invalid.
 */
export function useFocusFirstInvalid(error: unknown, scope?: RefObject<HTMLElement | null>) {
  useEffect(() => {
    if (!(error instanceof ApiError) || !error.problem.fields?.length) return
    const id = window.requestAnimationFrame(() => {
      const el = (scope?.current ?? document).querySelector<HTMLElement>('[aria-invalid="true"]')
      if (!el) return
      const still = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
      el.scrollIntoView?.({ block: 'center', behavior: still ? 'auto' : 'smooth' })
      el.focus({ preventScroll: true })
    })
    return () => window.cancelAnimationFrame(id)
  }, [error, scope])
}
