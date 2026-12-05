import { DropdownMenu } from 'radix-ui'
import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { cx, SearchIcon } from '@/components/primitives'
import { plainLink, type NavEntry, type RenderNavLink } from './nav'
import { linksThatFit } from './topbarFit'

const linkClass = (current: boolean | undefined, mode: TopBarProps['mode']) =>
  cx(
    'relative flex h-10 flex-none items-center whitespace-nowrap rounded-control px-2.5 text-[15px] no-underline',
    'after:absolute after:inset-x-3 after:bottom-0.5 after:h-0.5 after:rounded-full',
    current
      ? 'font-semibold text-text after:bg-brass hover:text-text'
      : cx('font-medium hover:text-text', mode === 'clear' ? 'text-text' : 'text-text-2'),
  )

export interface TopBarProps {
  /**
   * `clear` over a hero (on a scrim band), `glass` once the page has
   * scrolled 20 px under it, `solid` on pages without a hero.
   */
  mode: 'clear' | 'glass' | 'solid'
  /** The logo and wordmark, as a link home. */
  home: ReactNode
  /** The places everyone goes, already narrowed to what this person may open. */
  items: NavEntry[]
  renderLink?: RenderNavLink
  /** On a phone the bar shrinks to this title, search and the avatar. */
  title?: string
  onSearch: () => void
  /** "Ctrl K" or "⌘K", and the same for aria-keyshortcuts. */
  searchKey: string
  searchShortcut: string
  /** The status chip (owners and admins). */
  status?: ReactNode
  /** The door to The bridge (owners and admins). */
  bridge?: ReactNode
  /** The account menu's avatar. */
  account: ReactNode
}

/** Controls that sit in the bar take their surface from its mode. */
export function barSurface(mode: TopBarProps['mode']): string {
  return mode === 'clear' ? 'border-line-on-hero bg-scrim-strong' : 'border-line-strong bg-panel'
}

/**
 * Top bar (version 2): the app's frame for everyone. Left to right: home,
 * the pages this person may open, one search button (the palette; Ctrl K
 * does the same), the status chip, The bridge, the account. Fixed to the
 * top; on a phone it is the title, search and the avatar, and the tab bar
 * carries the pages.
 */
export function TopBar({
  mode,
  home,
  items,
  renderLink = plainLink,
  title,
  onSearch,
  searchKey,
  searchShortcut,
  status,
  bridge,
  account,
}: TopBarProps) {
  const surface = barSurface(mode)
  // Item 73: the links that fit stay in the bar, the rest go into More.
  // A hidden copy of every link (and of More) is measured against the
  // nav's width, which is what is left beside search, the chip and the
  // account, so the links give way before they touch them.
  const navRef = useRef<HTMLElement>(null)
  const measureRef = useRef<HTMLSpanElement>(null)
  const [fit, setFit] = useState(items.length)
  const key = items.map((i) => i.label).join('|')
  useLayoutEffect(() => {
    const nav = navRef.current
    const m = measureRef.current
    if (!nav || !m) return
    const measure = () => {
      if (nav.clientWidth === 0) return // hidden (a phone): the tab bar has the pages
      const kids = Array.from(m.children) as HTMLElement[]
      const more = kids.pop()
      setFit(
        linksThatFit(
          kids.map((k) => k.getBoundingClientRect().width),
          more?.getBoundingClientRect().width ?? 0,
          nav.clientWidth,
        ),
      )
    }
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(measure)
    ro.observe(nav)
    return () => ro.disconnect()
  }, [key])
  // What was measured can differ from the real bar by a pixel or a font:
  // if a link or More still reaches past the nav's edge, one more link
  // goes into More (after each new fit; it only ever lowers it, until the
  // bar is resized and measured again).
  useLayoutEffect(() => {
    const nav = navRef.current
    if (!nav || nav.clientWidth === 0 || fit === 0) return
    const edge = nav.getBoundingClientRect().right + 0.5
    const over = Array.from(nav.querySelectorAll('a, button')).some(
      (el) => el.getBoundingClientRect().right > edge,
    )
    if (over) setFit((f) => Math.max(0, f - 1))
  }, [fit, key])
  const shown = items.slice(0, fit)
  const rest = items.slice(fit)
  const restCurrent = rest.find((i) => i.current)
  return (
    <header
      data-topbar={mode}
      className={cx(
        // Below the status bar and clear of a notch held sideways (item 70):
        // the bar grows by the inset; its controls keep their size.
        'fixed inset-x-0 top-0 z-30 flex h-[calc(var(--topbar-h)+var(--safe-top))] items-center gap-2 pt-[var(--safe-top)] pl-[max(var(--gut),var(--safe-left))] pr-[max(var(--gut),var(--safe-right))] phone:gap-3',
        'transition-[background-color,border-color] duration-[var(--dur-move)]',
        mode === 'solid' && 'border-b border-line bg-bg',
        mode === 'glass' && 'border-b border-line bg-glass backdrop-blur-md',
        mode === 'clear' && 'border-b border-transparent',
      )}
    >
      {mode === 'clear' ? (
        // The band the bar's words sit on while it is over artwork.
        <span
          aria-hidden="true"
          className="pointer-events-none absolute inset-x-0 top-0 -z-10 h-[calc(var(--topbar-h)+var(--safe-top)+28px)] [background:var(--scrim-bar)]"
        />
      ) : null}
      {home}
      <nav
        ref={navRef}
        aria-label="Main"
        className="relative hidden min-w-0 flex-1 basis-0 gap-1 overflow-hidden phone:flex"
      >
        {shown.map((it) => (
          <span key={it.to} className="contents">
            {renderLink(
              it,
              { 'aria-current': it.current ? 'page' : undefined, className: linkClass(it.current, mode) },
              it.label,
            )}
          </span>
        ))}
        {rest.length ? (
          <DropdownMenu.Root>
            <DropdownMenu.Trigger asChild>
              <button
                type="button"
                className={cx(linkClass(!!restCurrent, mode), 'gap-1 border-0 bg-transparent font-sans')}
              >
                More
                <span aria-hidden="true" className="text-xs">
                  ▾
                </span>
                {restCurrent ? (
                  <span className="sr-only">, where {restCurrent.label} is: you are there</span>
                ) : null}
              </button>
            </DropdownMenu.Trigger>
            <DropdownMenu.Portal>
              <DropdownMenu.Content
                align="start"
                sideOffset={6}
                collisionPadding={12}
                className="settle z-50 flex min-w-[200px] flex-col gap-0.5 rounded-card border border-line-strong bg-raised p-1.5 text-text shadow-lift"
              >
                {rest.map((it) => (
                  <DropdownMenu.Item key={it.to} asChild>
                    {renderLink(
                      it,
                      {
                        'aria-current': it.current ? 'page' : undefined,
                        className: cx(
                          'flex min-h-11 items-center rounded-control px-3 text-[15px] no-underline outline-none data-[highlighted]:bg-panel-active',
                          it.current
                            ? 'font-semibold text-text shadow-[inset_3px_0_0_var(--brass)]'
                            : 'font-medium text-text-2',
                        ),
                      },
                      it.label,
                    )}
                  </DropdownMenu.Item>
                ))}
              </DropdownMenu.Content>
            </DropdownMenu.Portal>
          </DropdownMenu.Root>
        ) : null}
        {/* What every link would take, measured (never seen or read). */}
        <span
          ref={measureRef}
          aria-hidden="true"
          className="pointer-events-none invisible absolute left-0 top-0 flex gap-1"
        >
          {items.map((it) => (
            <span key={it.to} className={linkClass(it.current, mode)}>
              {it.label}
            </span>
          ))}
          <span className={cx(linkClass(false, mode), 'gap-1')}>
            More<span className="text-xs">▾</span>
          </span>
        </span>
      </nav>
      {title ? (
        <span className="min-w-0 truncate text-lg font-bold phone:hidden" data-topbar-title="">
          {title}
        </span>
      ) : null}
      <span className="flex-1 phone:hidden" />
      <button
        type="button"
        onClick={onSearch}
        aria-keyshortcuts={searchShortcut}
        className={cx(
          'flex h-11 w-11 flex-none items-center justify-center gap-2.5 rounded-control border text-[13px] text-text-2 hover:text-text',
          'phone:h-10 phone:w-10 bar:w-[170px] bar:justify-start bar:px-3',
          'max-phone:border-transparent max-phone:bg-transparent max-phone:text-text',
          surface,
        )}
      >
        <SearchIcon size={18} />
        {/* Its name is its words: "Search", and the shortcut where that shows. */}
        <span className="sr-only bar:not-sr-only">Search</span>
        <kbd className="ml-auto hidden rounded-chip border border-line-strong px-1.5 py-0.5 text-[11px] font-medium text-text bar:inline">
          {searchKey}
        </kbd>
      </button>
      {status ? <span className="hidden flex-none phone:block">{status}</span> : null}
      {bridge ? <span className="hidden flex-none phone:block">{bridge}</span> : null}
      {account}
    </header>
  )
}
