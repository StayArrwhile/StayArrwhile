import type { QueryClient } from '@tanstack/react-query'
import { ApiError } from '@/api/client'
import { meQuery } from '@/api/queries'
import type { createAppRouter } from './router'
import { signedInHere } from './signedIn'

export type AppRouter = ReturnType<typeof createAppRouter>

/**
 * Item 98: when the session ends while the app is open (it expired, or the
 * owner was signed out everywhere by `stayarrwhile reset-owner`), the next
 * call answers 401. Ask the server who is signed in; if nobody is, go to
 * sign-in with "Your session ended" and back to this page afterwards. A
 * 401 for a wrong password (sign-in, Account) leaves the session as it is.
 */
export function sessionEnded(
  qc: QueryClient,
  router: () => AppRouter | undefined,
  /** Who the server says is signed in (null: nobody). */
  whoAmI: () => Promise<unknown> = () => qc.fetchQuery({ ...meQuery, staleTime: 0 }),
) {
  let checking = false
  return async (err: unknown) => {
    if (!(err instanceof ApiError) || err.status !== 401 || checking) return
    const r = router()
    if (!r) return
    const at = r.state.location
    if (at.pathname === '/login' || at.pathname.startsWith('/setup')) return
    checking = true
    try {
      const me = await whoAmI()
      if (me) return
      signedInHere.set(false)
      void r.navigate({ to: '/login', search: { next: at.href, reason: 'expired' }, replace: true })
    } catch {
      // The server didn't answer: the page's own error says so.
    } finally {
      checking = false
    }
  }
}
