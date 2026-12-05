import { createContext, useContext, useLayoutEffect } from 'react'
import type { Schemas } from '@/api/client'
import type { LiveState } from '@/api/events'
import type { Page } from '@/app/pages'

export interface ShellState {
  me: Schemas['Me']
  admin: boolean
  /** F7: whether this account may open a page (the owner and admins: all). */
  canSee: (page: Page) => boolean
  /** Where this account lands (its landing page's address). */
  home: string
  /** The landing page itself ('' when no page is allowed). */
  landing: Page | ''
  summary?: Schemas['ShellSummary']
  /** Server time now (ms), ticking. */
  now: number
  live: LiveState
  openPalette: () => void
  /**
   * A page with a hero at its top says so (useHeroTop): the top bar is
   * then clear over the artwork and the page starts under it.
   */
  heroTop: (on: boolean) => void
}

export const ShellContext = createContext<ShellState | null>(null)

export function useShell(): ShellState {
  const s = useContext(ShellContext)
  if (!s) throw new Error('useShell outside AppShell')
  return s
}

/**
 * For a page whose first thing is a hero: the top bar sits clear over the
 * artwork (glass once the page scrolls) instead of on a solid ground.
 */
export function useHeroTop(on = true) {
  const { heroTop } = useShell()
  useLayoutEffect(() => {
    if (!on) return
    heroTop(true)
    return () => heroTop(false)
  }, [on, heroTop])
}
