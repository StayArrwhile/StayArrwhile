const KEY = 'stayarr.signedIn'

/**
 * This tab has been signed in (item 98), so a missing session means it
 * ended rather than that nobody signed in yet. Kept in sessionStorage so a
 * reload after the end still says so; cleared by Sign out.
 */
export const signedInHere = {
  set(on: boolean) {
    try {
      if (on) sessionStorage.setItem(KEY, '1')
      else sessionStorage.removeItem(KEY)
    } catch {
      // Storage refused (private mode): the reason is only left out.
    }
  },
  get(): boolean {
    try {
      return sessionStorage.getItem(KEY) === '1'
    } catch {
      return false
    }
  },
}
