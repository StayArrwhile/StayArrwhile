import { useRouterState } from '@tanstack/react-router'
import { useEffect } from 'react'

/** How long a page's data may take before the group appears. */
const WAIT_MS = 5000

/**
 * After a link to a group on a page (On this page, ⌘K, an old address such
 * as /settings/indexers → /indexers#search-settings), scroll to the group
 * once it is there (v0.3.3). The router scrolls at once, before the page's
 * data has arrived and the group exists, so this waits for it to appear.
 */
export function useHashTarget() {
  const hash = useRouterState({ select: (s) => s.location.hash.replace(/^#/, '') })
  const path = useRouterState({ select: (s) => s.location.pathname })
  useEffect(() => {
    if (!hash) return
    const go = () => {
      const el = document.getElementById(hash)
      if (!el) return false
      el.scrollIntoView({ block: 'start' })
      return true
    }
    if (go()) return
    const watch = new MutationObserver(() => {
      if (go()) watch.disconnect()
    })
    watch.observe(document.body, { childList: true, subtree: true })
    const stop = window.setTimeout(() => watch.disconnect(), WAIT_MS)
    return () => {
      watch.disconnect()
      window.clearTimeout(stop)
    }
  }, [hash, path])
}
