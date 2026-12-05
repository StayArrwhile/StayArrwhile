import { useSyncExternalStore } from 'react'
import { useMotionAllowed } from './useMotionAllowed'

/**
 * Motion 1 of 4 (F25, v0.3.0): poster to page, with the browser's View
 * Transitions. The root cross-fades and one named element, the poster,
 * moves from the row to the title and back. No transition types (Firefox
 * has none), no library.
 *
 * useViewTransition says whether to ask for one. It is false under
 * prefers-reduced-motion and with Settings · General · Animate off, so
 * nothing starts and the page simply cuts; a browser without the API cuts
 * too, because the router only calls startViewTransition when it exists.
 */
export function useViewTransition(): boolean {
  return useMotionAllowed()
}

type Doc = Document & { startViewTransition?: (update: () => void | Promise<void>) => unknown }

/**
 * Runs a change inside a view transition when one is wanted and the browser
 * has them; otherwise just runs it (a cut).
 */
export function inViewTransition(wanted: boolean, update: () => void | Promise<void>) {
  const doc = document as Doc
  if (wanted && typeof doc.startViewTransition === 'function') {
    doc.startViewTransition(update)
    return
  }
  void update()
}

// The poster a title was opened from. Only one element on the page may
// carry the transition's name, so the poster has it while its title is
// closed and the title's own poster has it while it is open.
let active: string | null = null
const listeners = new Set<() => void>()

/** Marks the poster a title is being opened from. */
export function setActivePoster(key: string | null) {
  if (active === key) return
  active = key
  listeners.forEach((l) => l())
}

/** True for the poster a title was last opened from. */
export function useIsActivePoster(key: string): boolean {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => active === key,
    () => false,
  )
}

/** The view-transition-name shared by a poster and its title's poster. */
export const POSTER = 'poster'
