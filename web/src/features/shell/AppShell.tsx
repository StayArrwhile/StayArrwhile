import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Link, Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import { DropdownMenu } from 'radix-ui'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useLiveEvents } from '@/api/events'
import { summaryQuery, useLogout } from '@/api/queries'
import { titleQuery } from '@/api/titles'
import {
  bridgeGroups,
  bridgePlace,
  homePath,
  onBridge,
  phoneTabs,
  placeCurrent,
  titleAt,
  placeTitle,
  tabCurrent,
  topPlaces,
} from '@/app/nav'
import { canSeePage, kindPage, landingPath, type PageAccess } from '@/app/pages'
import { cx, HelmIcon, Logo, MoreIcon, Wordmark } from '@/components/primitives'
import {
  BridgeNav,
  MoreSheet,
  Sheet,
  StatusChip,
  TabBar,
  TopBar,
  barSurface,
  type BridgeGroup,
  type MoreGroup,
  type NavEntry,
  type RenderNavLink,
  type TabEntry,
  HashLink,
} from '@/components/v2'
import { parseTitlePath } from '@/features/title/titlePaths'
import { formatStamp, formatWhen } from '@/lib/format'
import { paletteKey, paletteShortcut } from '@/lib/keys'
import { MotionPreference } from '@/lib/motion'
import { CommandPalette } from './CommandPalette'
import { navNote, needsYou, statusParts } from './navNotes'
import { PlaceIcon } from './pageIcons'
import { ShellContext, type ShellState } from './ShellContext'
import { TitleSheetHost } from './TitleSheetHost'
import { useHashTarget } from './useHashTarget'
import { TrayContents } from './Tray'
import { useMediaQuery } from './useIsPhone'

const appApi = getRouteApi('/app')

/**
 * Keeps a ticking server clock: the summary's `now` minus the moment it was
 * fetched gives the offset between the server and this browser.
 */
function useServerNow(serverNow: number | undefined, fetchedAt: number): number {
  const offset = serverNow && fetchedAt ? serverNow - fetchedAt : 0
  const [tick, setTick] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => setTick(Date.now()), 15_000)
    return () => window.clearInterval(id)
  }, [])
  return tick + offset
}

/** Applies the owner's accent and motion preference to <html>. */
function useInterfacePrefs(ui?: { accent: string; animate: boolean }) {
  useEffect(() => {
    if (!ui) return
    document.documentElement.dataset.accent = ui.accent
    document.documentElement.dataset.motion = ui.animate ? 'on' : 'off'
  }, [ui])
}

/** True once the page has scrolled past `px`. */
function useScrolled(px: number): boolean {
  const [past, setPast] = useState(false)
  useEffect(() => {
    const on = () => setPast(window.scrollY > px)
    on()
    window.addEventListener('scroll', on, { passive: true })
    return () => window.removeEventListener('scroll', on)
  }, [px])
  return past
}

const renderLink: RenderNavLink = (entry, props, children) => (
  <Link to={entry.to ?? '/'} {...props}>
    {children}
  </Link>
)

/**
 * App shell (F25, v0.3.0): a top bar for everyone, The bridge's side list
 * on the admin pages, and on a phone a tab bar with a More sheet. The
 * sidebar and the drawer are gone; every address they led to still works.
 */
export function AppShell() {
  const { me, admin, pages, landing } = appApi.useRouteContext()
  const { data: summary, dataUpdatedAt } = useQuery(summaryQuery)
  const live = useLiveEvents(true)
  useHashTarget()
  const now = useServerNow(summary?.now, dataUpdatedAt)
  const navigate = useNavigate()
  const logout = useLogout()
  const real = useRouterState({ select: (s) => s.location.pathname })
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [moreOpen, setMoreOpen] = useState(false)
  const [bridgeOpen, setBridgeOpen] = useState(false)
  const [heroes, setHeroes] = useState(0)
  const scrolled = useScrolled(20)
  const wide = useMediaQuery('(min-width: 900px)')
  useInterfacePrefs(summary?.ui)

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setPaletteOpen((o) => !o)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const access: PageAccess = useMemo(() => ({ admin, pages, landing }), [admin, pages, landing])
  const heroTop = useCallback((on: boolean) => setHeroes((n) => Math.max(0, n + (on ? 1 : -1))), [])
  const state: ShellState = useMemo(
    () => ({
      me,
      admin,
      canSee: (page) => canSeePage(access, page),
      home: landingPath(access),
      landing,
      summary,
      now,
      live,
      openPalette: () => setPaletteOpen(true),
      heroTop,
    }),
    [me, admin, access, landing, summary, now, live, heroTop],
  )

  // A title's page is under Films or Series when the library has it, and
  // under Discover when it doesn't: the bar agrees with the page's Back chip.
  const onTitle = parseTitlePath(real)
  const shown = useQuery({
    ...titleQuery(onTitle?.kind ?? 'film', onTitle?.tmdbId ?? 0),
    enabled: !!onTitle,
  })
  const titleHere =
    onTitle && shown.data
      ? shown.data.library && shown.data.itemId > 0 && canSeePage(access, kindPage(onTitle.kind))
      : undefined
  const pathname = titleAt(real, titleHere, canSeePage(access, 'discover'))

  const counts = summary?.counts as Record<string, number> | undefined
  const mode = heroes > 0 ? (scrolled ? 'glass' : 'clear') : 'solid'
  const bridge = onBridge(pathname, admin)
  const here = bridgePlace(pathname)
  const signOut = () =>
    logout.mutate(undefined, { onSettled: () => void navigate({ to: '/login', search: { reason: 'out' } }) })

  const topItems: NavEntry[] = topPlaces(access).map((p) => ({
    to: p.path,
    label: p.label,
    current: placeCurrent(p.path, pathname) && !(p.path === '/requests' && admin),
    note: p.path === '/requests' ? navNote('/requests', counts, admin) : undefined,
  }))
  const groups: BridgeGroup[] = bridgeGroups.map((g) => ({
    label: g.label,
    items: g.places.map((p) => ({
      to: p.path,
      label: p.label,
      icon: <PlaceIcon path={p.path} size={18} />,
      current: bridge && here === p.path,
      note: navNote(p.path, counts),
    })),
  }))
  const tabs: TabEntry[] = phoneTabs(access).map((t) => ({
    to: t.path,
    label: t.label,
    icon: t.key === 'more' ? <MoreIcon /> : <PlaceIcon path={t.path ?? ''} />,
    current: t.key === 'more' ? moreOpen : tabCurrent(t, pathname),
    onSelect: t.key === 'more' ? () => setMoreOpen(true) : undefined,
    expanded: t.key === 'more' ? moreOpen : undefined,
    badge:
      t.key === 'activity' && (counts?.activity ?? 0) > 0
        ? { count: counts!.activity!, said: `${counts!.activity} at sea` }
        : t.key === 'requests' && (counts?.requests ?? 0) > 0
          ? { count: counts!.requests!, said: `${counts!.requests} ready to watch` }
          : t.key === 'more' && needsYou(counts) > 0
            ? { count: needsYou(counts), said: `${needsYou(counts)} need you` }
            : undefined,
  }))
  // More (owners and admins): what isn't a tab. Requests and Coming up, the
  // bridge's other pages, then the account.
  const more: MoreGroup[] = admin
    ? [
        {
          items: [
            {
              to: '/requests',
              label: 'Requests',
              icon: <PlaceIcon path="/requests" />,
              current: pathname.startsWith('/requests'),
              note: navNote('/requests', counts),
            },
            {
              to: '/forecast',
              label: 'Coming up',
              icon: <PlaceIcon path="/forecast" />,
              current: pathname.startsWith('/forecast'),
              note:
                (counts?.forecast ?? 0) > 0
                  ? { tone: 'idle', text: `${counts!.forecast} this week`, symbol: '○' }
                  : undefined,
            },
          ],
        },
        {
          label: 'The bridge',
          items: groups
            .flatMap((g) => g.items)
            .filter((it) => it.to !== '/activity' && it.to !== '/requests')
            .map((it) => ({ ...it, icon: <PlaceIcon path={it.to ?? ''} /> })),
        },
        {
          label: me.displayName,
          items: [
            { to: '/account', label: 'Your account', current: pathname === '/account' },
            { label: 'Sign out', onSelect: signOut },
          ],
        },
      ]
    : []

  const tz = summary?.timeZone ?? 'UTC'
  const clock24 = summary?.ui.clock24 ?? true
  const rss =
    summary?.rss.state === 'running'
      ? 'RSS running'
      : summary?.rss.state === 'off'
        ? 'RSS off'
        : summary?.rss.nextRun
          ? `RSS ${formatWhen(summary.rss.nextRun, now, tz, clock24)}`
          : 'RSS idle'

  return (
    <ShellContext.Provider value={state}>
      <MotionPreference animate={summary?.ui.animate ?? true}>
        <HashLink
          to="main"
          className="sr-only-focusable fixed left-[calc(var(--safe-left)+8px)] top-[calc(var(--safe-top)+8px)] z-50 rounded-control bg-brass px-4 py-2 font-bold text-brass-ink"
        >
          Skip to content
        </HashLink>
        <TopBar
          mode={mode}
          home={
            <Link
              to={homePath(access)}
              aria-label="StayArrwhile home"
              className="flex min-h-11 min-w-11 flex-none items-center justify-center gap-2.5 text-text no-underline hover:text-text phone:min-h-10 phone:min-w-10 bar:justify-start"
            >
              <Logo height={20} />
              <Wordmark className="hidden bar:inline" size={20} />
            </Link>
          }
          items={topItems}
          renderLink={renderLink}
          title={placeTitle(pathname, admin)}
          onSearch={() => setPaletteOpen(true)}
          searchKey={paletteKey}
          searchShortcut={paletteShortcut}
          status={
            <span className="flex items-center gap-2">
              {live === 'offline' ? (
                <span
                  role="status"
                  className="hidden whitespace-nowrap text-xs font-semibold text-warn wide:inline"
                >
                  <span aria-hidden="true">▲ </span>Live updates paused
                </span>
              ) : null}
              {admin ? (
                <StatusChip parts={statusParts(counts)} onArt={mode === 'clear'}>
                  <TrayContents footer={`${summary ? formatStamp(now, tz, clock24) : '—'} · ${rss}`} />
                </StatusChip>
              ) : null}
            </span>
          }
          bridge={
            admin ? (
              wide ? (
                <Link
                  to="/bridge"
                  title="Settings and upkeep"
                  aria-current={bridge ? 'true' : undefined}
                  className={cx(
                    'flex h-10 items-center gap-2 whitespace-nowrap rounded-control border px-3 text-[13.5px] font-semibold no-underline',
                    bridge
                      ? 'border-brass bg-brass-wash text-brass-light hover:text-brass-light'
                      : cx('text-text hover:text-text', barSurface(mode)),
                  )}
                >
                  <HelmIcon size={18} />
                  The bridge
                </Link>
              ) : (
                <button
                  type="button"
                  title="Settings and upkeep"
                  aria-label="The bridge"
                  aria-haspopup="dialog"
                  onClick={() => setBridgeOpen(true)}
                  className={cx(
                    'flex h-10 w-10 items-center justify-center rounded-control border',
                    bridge
                      ? 'border-brass bg-brass-wash text-brass-light'
                      : cx('text-text', barSurface(mode)),
                  )}
                >
                  <HelmIcon size={18} />
                </button>
              )
            ) : undefined
          }
          account={
            <AccountMenu name={me.displayName} role={me.role} onArt={mode === 'clear'} onSignOut={signOut} />
          }
        />
        <div
          className={cx(
            'flex min-h-screen bg-bg text-text',
            heroes === 0 && 'pt-[calc(var(--topbar-h)+var(--safe-top))]',
            'pb-[calc(var(--tabbar-h)+12px+env(safe-area-inset-bottom))] phone:pb-0',
          )}
        >
          {bridge ? (
            <aside className="sticky top-[calc(var(--topbar-h)+var(--safe-top))] hidden h-[calc(100vh-var(--topbar-h)-var(--safe-top))] w-[248px] flex-none overflow-y-auto border-r border-line bg-sidebar px-3 py-5 wide:block">
              <BridgeNav groups={groups} renderLink={renderLink} />
            </aside>
          ) : null}
          <main id="main" tabIndex={-1} className="flex min-w-0 flex-1 flex-col outline-none">
            <Outlet />
          </main>
        </div>
        <TabBar items={tabs} renderLink={renderLink} />
        {admin ? (
          <>
            <MoreSheet open={moreOpen} onOpenChange={setMoreOpen} groups={more} renderLink={renderLink} />
            <Sheet open={bridgeOpen && !wide} onOpenChange={setBridgeOpen} title="The bridge" from="side">
              <BridgeNav
                groups={groups}
                renderLink={renderLink}
                variant="sheet"
                onNavigate={() => setBridgeOpen(false)}
              />
            </Sheet>
          </>
        ) : null}
        <TitleSheetHost />
        <CommandPalette open={paletteOpen} onOpenChange={setPaletteOpen} />
      </MotionPreference>
    </ShellContext.Provider>
  )
}

function AccountMenu({
  name,
  role,
  onArt,
  onSignOut,
}: {
  name: string
  role: string
  onArt: boolean
  onSignOut: () => void
}) {
  const navigate = useNavigate()
  const initial = name.slice(0, 1).toUpperCase()
  const item =
    'flex min-h-11 phone:min-h-10 cursor-pointer items-center rounded-chip px-3 text-sm text-text outline-none data-[highlighted]:bg-panel-active'
  return (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger
        aria-label={`Signed in as ${name}, ${role}. Account menu`}
        className={cx(
          'flex h-11 w-11 flex-none items-center justify-center rounded-full border border-brass font-mono text-sm font-semibold text-brass phone:h-10 phone:w-10',
          onArt ? 'bg-scrim-strong' : 'bg-transparent',
        )}
      >
        {initial}
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          align="end"
          sideOffset={6}
          className="settle z-50 min-w-[220px] rounded-card border border-line-strong bg-raised p-1 shadow-lift"
        >
          <DropdownMenu.Label className="px-3 py-2 text-xs font-semibold text-text-2">
            {name} · {role}
          </DropdownMenu.Label>
          <DropdownMenu.Separator className="my-1 h-px bg-line-strong" />
          <DropdownMenu.Item className={item} onSelect={() => void navigate({ to: '/account' })}>
            Your account
          </DropdownMenu.Item>
          <DropdownMenu.Item className={item} onSelect={onSignOut}>
            Sign out
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  )
}
