import { Link, useRouterState } from '@tanstack/react-router'
import type { HTMLAttributes, MouseEvent, ReactNode } from 'react'
import { POSTER, setActivePoster, useIsActivePoster, useViewTransition } from '@/lib/viewTransition'
import { parseTitlePath, titlePath, type TitleKind, type TitleTab } from '@/features/title/titlePaths'
import { titleKey } from './words'

export { parseTitlePath, titlePath }

/** Whether a title is open over the page (the shell's ?sheet=). */
export function useTitleOpen(): boolean {
  return useRouterState({
    select: (s) => typeof (s.location.search as { sheet?: string }).sheet === 'string',
  })
}

/**
 * The view-transition-name for a poster a title can be opened from: set
 * while it is the one last opened and its title is closed (the title's own
 * poster carries the name while it is open).
 */
export function usePosterName(kind: string, tmdbId: number): string | undefined {
  const active = useIsActivePoster(titleKey(kind, tmdbId))
  const open = useTitleOpen()
  return active && !open ? POSTER : undefined
}

/**
 * A link that opens a title over the page you are on (F25 decision 3).
 *
 * The title has its own address, /title/film/123. From a link it opens as
 * a sheet over the current page, which stays where it was, so Back returns
 * to the same scroll position with focus on the same poster. Opened
 * directly, reloaded or shared, the same address is a full page. (The
 * router keeps the page underneath and shows the title's address: route
 * masking, unmasked on reload.)
 *
 * Since v0.3.2 every poster opens this way, the library's included.
 */
export function TitleLink({
  kind,
  tmdbId,
  children,
  onClick,
  ...rest
}: {
  kind: TitleKind
  tmdbId: number
  children: ReactNode
} & Omit<HTMLAttributes<HTMLAnchorElement>, 'children'>) {
  const moving = useViewTransition()
  const key = titleKey(kind, tmdbId)
  return (
    <Link
      to="."
      search={(prev: Record<string, unknown>) => ({ ...prev, sheet: key, tab: undefined })}
      mask={{
        to: '/title/$kind/$tmdbId',
        params: { kind, tmdbId: String(tmdbId) },
        unmaskOnReload: true,
      }}
      resetScroll={false}
      viewTransition={moving}
      onClick={(e: MouseEvent<HTMLAnchorElement>) => {
        onClick?.(e)
        if (!e.defaultPrevented) setActivePoster(key)
      }}
      {...rest}
    >
      {children}
    </Link>
  )
}

/**
 * A link to one of a title's tabs. On the title's own page it goes to the
 * tab's address; over a row it switches the sheet's tab in place and the
 * address bar follows. Either way it replaces the history entry, so Back
 * leaves the title in one step however many tabs were looked at.
 */
export function TitleTabLink({
  kind,
  tmdbId,
  tab,
  base,
  sheet,
  children,
  ...rest
}: {
  kind: TitleKind
  tmdbId: number
  tab: TitleTab
  /** The tab is the title's first: its address has no tab in it. */
  base: boolean
  /** The title is open over a page. */
  sheet: boolean
  children: ReactNode
} & Omit<HTMLAttributes<HTMLAnchorElement>, 'children'>) {
  const params = { kind, tmdbId: String(tmdbId) }
  const target = base
    ? ({ to: '/title/$kind/$tmdbId', params } as const)
    : ({ to: '/title/$kind/$tmdbId/$tab', params: { ...params, tab } } as const)
  if (sheet) {
    return (
      <Link
        to="."
        search={(prev: Record<string, unknown>) => ({
          ...prev,
          sheet: titleKey(kind, tmdbId),
          tab: base ? undefined : tab,
        })}
        mask={{ ...target, unmaskOnReload: true }}
        replace
        resetScroll={false}
        {...rest}
      >
        {children}
      </Link>
    )
  }
  return (
    <Link {...target} replace resetScroll={false} {...rest}>
      {children}
    </Link>
  )
}
