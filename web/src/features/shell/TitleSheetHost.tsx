import { useRouter, useRouterState } from '@tanstack/react-router'
import { TitleSheet } from '@/features/title/TitlePage'
import { inViewTransition, useViewTransition } from '@/lib/viewTransition'

/**
 * Shows a title over whatever page is open (F25 decision 3, interim).
 *
 * A row's poster links to the page it is on with ?sheet=film-123 added,
 * shown in the address bar as the title's own address (TitleLink). The
 * page underneath never unloads, so closing goes Back to the same scroll
 * position and the sheet hands focus back to the poster it came from.
 * Closing is the browser's Back, so Back, Escape and the close button all
 * do the same thing; the poster moves back into its row on the way.
 */
export function TitleSheetHost() {
  const router = useRouter()
  const moving = useViewTransition()
  const sheet = useRouterState({ select: (s) => (s.location.search as { sheet?: string }).sheet })
  const tab = useRouterState({ select: (s) => (s.location.search as { tab?: string }).tab })
  if (!sheet) return null
  const close = () =>
    inViewTransition(moving, () => {
      // Resolved when the router has drawn the page without the sheet.
      const done = new Promise<void>((resolve) => {
        const stop = router.subscribe('onResolved', () => {
          stop()
          resolve()
        })
        window.setTimeout(resolve, 600)
      })
      router.history.back()
      return done
    })
  return <TitleSheet key={sheet} titleKey={sheet} tab={tab} onClose={close} />
}
