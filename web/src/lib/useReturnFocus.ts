import { useCallback, useLayoutEffect, useRef } from 'react'

/**
 * Focus back where it was when a dialog closes (137 W1-10). A Radix dialog
 * opened without its own Trigger (the settings pages' Edit buttons set
 * state) has nothing to return to, so on close keyboard focus fell to the
 * page and the next Tab started from the top. Spread the handler on
 * Dialog.Content's onCloseAutoFocus. `open` is for a dialog that stays
 * mounted; one mounted only while open can leave it out.
 */
export function useReturnFocus(open = true): (e: Event) => void {
  const opener = useRef<HTMLElement | null>(null)
  // Before Radix moves focus into the dialog (its focus scope does that in
  // an effect, after layout effects).
  useLayoutEffect(() => {
    if (open) opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
  }, [open])
  return useCallback((e: Event) => {
    const el = opener.current
    if (!el || !el.isConnected || el === document.body) return
    e.preventDefault()
    el.focus({ preventScroll: true })
  }, [])
}
