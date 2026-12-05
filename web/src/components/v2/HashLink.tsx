import type { AnchorHTMLAttributes, MouseEvent } from 'react'

/**
 * A link to a place on the current page (field notes item 94).
 *
 * The served page carries `<base href>` so assets load under a URL base, and
 * a bare `href="#id"` resolves against that base, not the current page: it
 * opened Home. This link's address is the current page's own path with the
 * fragment, and a click moves to the fragment in place, so the browser
 * scrolls, the router (and useHashTarget) hears it, and a target that takes
 * focus (the skip link's `main`) gets it.
 */
export function HashLink({
  to,
  onClick,
  children,
  ...rest
}: Omit<AnchorHTMLAttributes<HTMLAnchorElement>, 'href'> & {
  /** The id of the element on this page. */
  to: string
}) {
  const here = typeof window === 'undefined' ? '' : `${window.location.pathname}${window.location.search}`
  const go = (e: MouseEvent<HTMLAnchorElement>) => {
    onClick?.(e)
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) {
      return
    }
    e.preventDefault()
    if (window.location.hash === `#${to}`) {
      document.getElementById(to)?.scrollIntoView({ block: 'start' })
    } else {
      window.location.hash = to
    }
    const target = document.getElementById(to)
    if (target && (target.tabIndex >= 0 || target.hasAttribute('tabindex'))) {
      target.focus({ preventScroll: true })
    }
  }
  return (
    <a {...rest} href={`${here}#${to}`} onClick={go}>
      {children}
    </a>
  )
}
