import type { QueryClient } from '@tanstack/react-query'
import {
  createRootRouteWithContext,
  createRoute,
  createRouter,
  Outlet,
  redirect,
  type ErrorComponentProps,
} from '@tanstack/react-router'
import { meQuery, setupStatusQuery } from '@/api/queries'
import { signedInHere } from './signedIn'
import { LoginPage } from '@/features/auth/LoginPage'
import { ActivityPage } from '@/features/activity/ActivityPage'
import { FoundOnDiskPage } from '@/features/library/FoundOnDiskPage'
import { MusicInboxPage } from '@/features/music/MusicInboxPage'
import { FilmsPage } from '@/features/films/FilmsPage'
import { ForecastPage } from '@/features/forecast/ForecastPage'
import { SeriesPage } from '@/features/series/SeriesPage'
import { ArtistPage } from '@/features/music/ArtistPage'
import { MusicPage } from '@/features/music/MusicPage'
import { ImportPage } from '@/features/import/ImportPage'
import { IndexersPage } from '@/features/indexers/IndexersPage'
import { SystemPage } from '@/features/system/SystemPage'
import { HomePage } from '@/features/home/HomePage'
import { ProfilesPage } from '@/features/profiles/ProfilesPage'
import { ConnectionsPage } from '@/features/settings/ConnectionsPage'
import { AutopilotPage } from '@/features/settings/AutopilotPage'
import { MediaSettingsPage } from '@/features/settings/MediaSettingsPage'
import { GeneralSettingsPage } from '@/features/settings/GeneralSettingsPage'
import { NotificationsPage } from '@/features/settings/NotificationsPage'
import { RequestsPage } from '@/features/requests/RequestsPage'
import { AccountPage } from '@/features/users/AccountPage'
import { DiscoverPage } from '@/features/discover/DiscoverPage'
import { GenrePage, NetworkPage, StudioPage } from '@/features/discover/GenrePage'
import { CollectionPage } from '@/features/collections/CollectionPage'
import { PersonPage } from '@/features/people/PersonPage'
import { LibraryRedirect, TitlePage } from '@/features/title/TitlePage'
import { UserPage } from '@/features/users/UserPage'
import { UsersSettingsPage } from '@/features/users/UsersSettingsPage'
import { SetupPage } from '@/features/setup/SetupPage'
import { AppShell } from '@/features/shell/AppShell'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { NotFound } from '@/features/shell/NotFound'
import { bridgeHome, libraryPath } from './nav'
import { canSeePage, landingPath, type Page, type PageAccess } from './pages'

interface RouterContext {
  queryClient: QueryClient
}

const rootRoute = createRootRouteWithContext<RouterContext>()({
  component: Outlet,
  notFoundComponent: NotFound,
  errorComponent: ({ error, reset }: ErrorComponentProps) => (
    <ErrorPanel error={error} onRetry={reset} fullPage />
  ),
})

const setupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/setup',
  beforeLoad: async ({ context }) => {
    const st = await context.queryClient.fetchQuery(setupStatusQuery)
    if (st.needsOwner) return
    const me = await context.queryClient.fetchQuery(meQuery)
    if (!me) throw redirect({ to: '/login', search: { next: '/setup' } })
    if (st.completed) throw redirect({ to: '/' })
  },
  component: SetupPage,
})

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  // reason (item 98): "out" after Sign out, "expired" when the session ended mid-use.
  validateSearch: (s: Record<string, unknown>): { next?: string; reason?: 'out' | 'expired' } => ({
    ...(typeof s.next === 'string' && s.next.startsWith('/') && !s.next.startsWith('//')
      ? { next: s.next }
      : {}),
    ...(s.reason === 'out' || s.reason === 'expired' ? { reason: s.reason } : {}),
  }),
  beforeLoad: async ({ context }) => {
    const st = await context.queryClient.fetchQuery(setupStatusQuery)
    if (st.needsOwner) throw redirect({ to: '/setup' })
  },
  component: LoginPage,
})

/** Import review: full screen like setup, reachable during setup (step 4) and after. */
const importRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/import',
  beforeLoad: async ({ context }) => {
    const st = await context.queryClient.fetchQuery(setupStatusQuery)
    if (st.needsOwner) throw redirect({ to: '/setup' })
    const me = await context.queryClient.fetchQuery(meQuery)
    if (!me) throw redirect({ to: '/login', search: { next: '/import' } })
    if (me.role !== 'owner' && me.role !== 'admin') throw redirect({ to: '/' })
  },
  component: ImportPage,
})

/**
 * Signed-in area: the top bar, The bridge's list on the admin pages, the
 * phone's tabs (v0.3.0). ?sheet=film-812010 is a title opened over
 * whatever page is showing (the shell draws it; the address bar shows the
 * title's own address, see TitleLink), and ?tab= is the tab it is on
 * (v0.3.2).
 */
const appRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'app',
  validateSearch: (s: Record<string, unknown>): { sheet?: string; tab?: string } =>
    typeof s.sheet === 'string' && /^(film|series)-\d{1,9}$/.test(s.sheet)
      ? {
          sheet: s.sheet,
          ...(typeof s.tab === 'string' && /^[a-z]{1,12}$/.test(s.tab) ? { tab: s.tab } : {}),
        }
      : {},
  beforeLoad: async ({ context, location }) => {
    const st = await context.queryClient.fetchQuery(setupStatusQuery)
    if (st.needsOwner) throw redirect({ to: '/setup' })
    const me = await context.queryClient.fetchQuery(meQuery)
    if (!me) {
      // Item 98: signed in in this tab before, so the session ended.
      const ended = signedInHere.get()
      signedInHere.set(false)
      throw redirect({
        to: '/login',
        search: { next: location.href, ...(ended ? { reason: 'expired' as const } : {}) },
      })
    }
    signedInHere.set(true)
    const admin = me.role === 'owner' || me.role === 'admin'
    if (admin && !st.completed) throw redirect({ to: '/setup' })
    // F7: the pages this account may open, and where it lands.
    const access: PageAccess = { admin, pages: me.pages ?? [], landing: me.landingPage ?? '' }
    return { me, ...access }
  },
  component: AppShell,
})

// F7: a page someone can't open sends them to their landing page, before
// anything loads (no error flash).
const requirePage =
  (page: Page) =>
  ({ context }: { context: PageAccess }) => {
    if (!canSeePage(context, page)) throw redirect({ to: landingPath(context), replace: true })
  }

// / is Home for whoever lands there (since v0.3.0, everyone by default);
// someone the owner gave another landing page goes there, and opens Home
// (if allowed) at /overview. The page's code and addresses are unchanged.
const overviewRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/',
  beforeLoad: ({ context }) => {
    if (!context.admin && context.landing !== 'overview')
      throw redirect({ to: landingPath(context), replace: true })
  },
  component: HomePage,
})
const overviewAliasRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/overview',
  beforeLoad: requirePage('overview'),
  component: HomePage,
})

const requireAdmin = ({ context }: { context: PageAccess }) => {
  if (!context.admin) throw redirect({ to: landingPath(context), replace: true })
}

const settingsIndexRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings',
  beforeLoad: (opts) => {
    requireAdmin(opts)
    throw redirect({ to: '/settings/general' })
  },
})

const generalRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings/general',
  beforeLoad: requireAdmin,
  component: GeneralSettingsPage,
})

const mediaRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings/media',
  beforeLoad: requireAdmin,
  component: MediaSettingsPage,
})

const connectionsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings/connections',
  beforeLoad: requireAdmin,
  component: ConnectionsPage,
})

// v0.4.0: Settings · Autopilot (F8, F13, F15).
const autopilotRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings/autopilot',
  beforeLoad: requireAdmin,
  component: AutopilotPage,
})

// v0.3.3: Settings · Indexers folded into Indexers, as its "Search and
// FlareSolverr" group and the ones after it.
const indexersSettingsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings/indexers',
  beforeLoad: (opts) => {
    requireAdmin(opts)
    throw redirect({ to: '/indexers', hash: 'search-settings', replace: true })
  },
})

const indexersRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/indexers',
  beforeLoad: requireAdmin,
  // Your indexers' sort, and the Cardigann definitions' own (137 W1-17).
  validateSearch: (s: Record<string, unknown>) => ({ ...sortSearch(s), ...prefixedSort(s, 'def') }),
  component: IndexersPage,
})

const systemRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/system',
  beforeLoad: requireAdmin,
  component: SystemPage,
})

// Profiles are served here, under the settings tab bar, and at /profiles
// for the sidebar (field notes item 4: the tab bar used to vanish here).
const profilesSearch = (s: Record<string, unknown>): { id?: number; kind?: 'music' } => ({
  ...(typeof s.id === 'number'
    ? { id: s.id }
    : typeof s.id === 'string' && /^\d+$/.test(s.id)
      ? { id: Number(s.id) }
      : {}),
  ...(s.kind === 'music' ? { kind: 'music' as const } : {}),
})
const settingsProfilesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings/profiles',
  validateSearch: profilesSearch,
  beforeLoad: requireAdmin,
  component: ProfilesPage,
})

const filmSorts = ['title', 'added', 'year', 'rating', 'size', 'status', 'quality', 'profile'] as const
// A list's sort, kept in the address so it survives a reload (field-notes
// item 19): ?sort=<column>&dir=asc|desc.
type SortSearch = { sort?: string; dir?: 'asc' | 'desc' }
/** A second table's sort on the same page: ?defSort=…&defDir=… (useUrlSort's prefix). */
function prefixedSort(s: Record<string, unknown>, prefix: string): Record<string, string> {
  const by = s[`${prefix}Sort`]
  const dir = s[`${prefix}Dir`]
  return {
    ...(typeof by === 'string' && /^[a-zA-Z]{1,24}$/.test(by) ? { [`${prefix}Sort`]: by } : {}),
    ...(dir === 'asc' || dir === 'desc' ? { [`${prefix}Dir`]: dir } : {}),
  }
}
function sortSearch(s: Record<string, unknown>): SortSearch {
  return {
    ...(typeof s.sort === 'string' && /^[a-zA-Z]{1,24}$/.test(s.sort) ? { sort: s.sort } : {}),
    ...(s.dir === 'asc' || s.dir === 'desc' ? { dir: s.dir } : {}),
  }
}
// The library's state filters, kept in the address so a link can open a page
// already filtered (field notes item 5: the Overview's Wanted rail).
const libraryStates = ['ondisk', 'downloading', 'wanted', 'upcoming', 'unmonitored'] as const
type LibraryState = (typeof libraryStates)[number]
const stateSearch = (s: Record<string, unknown>): { state?: LibraryState } =>
  libraryStates.includes(s.state as LibraryState) ? { state: s.state as LibraryState } : {}
const filmsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/films',
  beforeLoad: requirePage('films'),
  component: FilmsPage,
  // ?sort=size comes from the disk storm warning's "Review large files";
  // ?state=wanted from the Overview's Wanted rail.
  validateSearch: (
    s: Record<string, unknown>,
  ): { sort?: (typeof filmSorts)[number]; dir?: 'asc' | 'desc'; state?: LibraryState; genre?: string } => ({
    ...(filmSorts.includes(s.sort as (typeof filmSorts)[number])
      ? { sort: s.sort as (typeof filmSorts)[number] }
      : {}),
    ...(s.dir === 'asc' || s.dir === 'desc' ? { dir: s.dir } : {}),
    ...stateSearch(s),
    ...(typeof s.genre === 'string' && s.genre.length > 0 && s.genre.length <= 40 ? { genre: s.genre } : {}),
  }),
})
// A film's address before v0.3.2 (the library's id): it goes on to the
// title's own address, /title/film/<TMDB id>.
const filmRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/films/$id',
  beforeLoad: requirePage('films'),
  component: () => <LibraryRedirect kind="film" />,
})
const seriesListRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/series',
  validateSearch: (s: Record<string, unknown>) => ({ ...stateSearch(s), ...sortSearch(s) }),
  beforeLoad: requirePage('series'),
  component: SeriesPage,
})
const seriesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/series/$id',
  beforeLoad: requirePage('series'),
  component: () => <LibraryRedirect kind="series" />,
})
// Phase 8: music. ?missing=1 shows the artists with albums still to get.
const musicRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/music',
  validateSearch: (s: Record<string, unknown>): { missing?: boolean } =>
    s.missing === true || s.missing === 1 || s.missing === '1' || s.missing === 'true'
      ? { missing: true }
      : {},
  beforeLoad: requirePage('music'),
  component: MusicPage,
})
const artistRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/music/$id',
  // ?manual=1 opens the album's manual search (Music · Missing albums, item 18):
  // since v0.3.3 the Releases tab, searching. ?tab= opens the owner's other tabs.
  validateSearch: (
    s: Record<string, unknown>,
  ): { album?: number; manual?: true; tab?: 'releases' | 'history' } => {
    const album =
      typeof s.album === 'number'
        ? s.album
        : typeof s.album === 'string' && /^\d+$/.test(s.album)
          ? Number(s.album)
          : undefined
    const out: { album?: number; manual?: true; tab?: 'releases' | 'history' } = {}
    if (album !== undefined) {
      out.album = album
      if (s.manual === true || s.manual === 1 || s.manual === '1') out.manual = true
    }
    if (s.tab === 'releases' || s.tab === 'history') out.tab = s.tab
    return out
  },
  beforeLoad: requirePage('music'),
  component: ArtistPage,
})
const forecastRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/forecast',
  beforeLoad: requirePage('forecast'),
  component: ForecastPage,
})
// v0.3.3: Lately's sort (sort, dir) and the queue's Table view with its
// own sort (view=table, qsort, qdir), all in the address.
const activityRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/activity',
  beforeLoad: requireAdmin,
  validateSearch: (
    s: Record<string, unknown>,
  ): SortSearch & { view?: 'table'; qsort?: string; qdir?: 'asc' | 'desc' } => ({
    ...sortSearch(s),
    ...(s.view === 'table' ? { view: 'table' as const } : {}),
    ...(typeof s.qsort === 'string' && /^[a-zA-Z]{1,24}$/.test(s.qsort) ? { qsort: s.qsort } : {}),
    ...(s.qdir === 'asc' || s.qdir === 'desc' ? { qdir: s.qdir } : {}),
  }),
  component: ActivityPage,
})
// v0.4.1 (item 97): what the disk scan found that no title owns.
const foundRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/library/found',
  beforeLoad: requireAdmin,
  component: FoundOnDiskPage,
})
// The music inbox (#93): unsorted music identified and filed.
const musicInboxRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/music/inbox',
  beforeLoad: requireAdmin,
  component: MusicInboxPage,
})
const profilesRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/profiles',
  validateSearch: profilesSearch,
  beforeLoad: requireAdmin,
  component: ProfilesPage,
})

const notificationsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings/notifications',
  beforeLoad: requireAdmin,
  component: NotificationsPage,
})

const usersSettingsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings/users',
  beforeLoad: requireAdmin,
  validateSearch: sortSearch,
  component: UsersSettingsPage,
})

const userRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings/users/$id',
  beforeLoad: requireAdmin,
  component: UserPage,
})

const requestsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/requests',
  validateSearch: sortSearch,
  beforeLoad: requirePage('requests'),
  component: RequestsPage,
})
// F2: Discover, for everyone; ?kind picks films or series. Up to v0.2.6 a
// title's detail lived in ?title=film-812010; v0.3.0 gave it its own
// address (/discover/title/film/812010) and v0.3.2 made that the one page
// for every title (/title/film/812010). Both old forms redirect there.
type TitleSearch = { title?: string }
const titleSearch = (s: Record<string, unknown>): TitleSearch =>
  typeof s.title === 'string' && /^(film|series)-\d{1,9}$/.test(s.title) ? { title: s.title } : {}
const oldTitle = (search: TitleSearch) => {
  const m = /^(film|series)-(\d{1,9})$/.exec(search.title ?? '')
  if (m) {
    throw redirect({
      to: '/title/$kind/$tmdbId',
      params: { kind: m[1]!, tmdbId: m[2]! },
      replace: true,
    })
  }
}
const discoverRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/discover',
  validateSearch: (s: Record<string, unknown>): TitleSearch & { kind?: 'film' | 'series'; ask?: true } => ({
    ...(s.kind === 'film' || s.kind === 'series' ? { kind: s.kind } : {}),
    ...(s.ask === true || s.ask === 1 || s.ask === '1' ? { ask: true as const } : {}),
    ...titleSearch(s),
  }),
  beforeLoad: (opts) => {
    requirePage('discover')(opts)
    oldTitle(opts.search)
  },
  component: DiscoverPage,
})
const genreRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/discover/genre/$kind/$genre',
  validateSearch: titleSearch,
  beforeLoad: (opts) => {
    requirePage('discover')(opts)
    oldTitle(opts.search)
  },
  component: GenrePage,
})
// v0.3.0: a studio's films and a network's series (Discover's type tiles).
const studioRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/discover/studio/$id',
  beforeLoad: requirePage('discover'),
  component: StudioPage,
})
const networkRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/discover/network/$id',
  beforeLoad: requirePage('discover'),
  component: NetworkPage,
})
// One page per title (v0.3.2, F25 decision 3), in the library or not: a
// full page when opened directly or reloaded, over the page it was opened
// from otherwise (TitleLink). Anyone with Discover may open any title; a
// library title is also open to whoever has that library page (the API
// decides which it is; the route lets either in).
const requireTitle = (context: PageAccess, kind: string) => {
  if (kind !== 'film' && kind !== 'series') throw redirect({ to: landingPath(context), replace: true })
  const page: Page = kind === 'series' ? 'series' : 'films'
  if (!canSeePage(context, 'discover') && !canSeePage(context, page))
    throw redirect({ to: landingPath(context), replace: true })
}
const titleRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/title/$kind/$tmdbId',
  beforeLoad: ({ context, params }) => requireTitle(context, params.kind),
  component: TitlePage,
})
// A title's tabs have their own addresses: /title/film/812010/releases.
const titleTabRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/title/$kind/$tmdbId/$tab',
  beforeLoad: ({ context, params }) => requireTitle(context, params.kind),
  component: TitlePage,
})
// v0.3.0's address for a title.
const oldTitleRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/discover/title/$kind/$tmdbId',
  beforeLoad: ({ params }) => {
    throw redirect({ to: '/title/$kind/$tmdbId', params, replace: true })
  },
})
// A person's titles and a collection's films (v0.3.2).
const personRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/person/$id',
  beforeLoad: ({ context }) => {
    if (!(['discover', 'films', 'series'] as Page[]).some((p) => canSeePage(context, p)))
      throw redirect({ to: landingPath(context), replace: true })
  },
  component: PersonPage,
})
const collectionRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/collection/$id',
  beforeLoad: ({ context }) => {
    if (!(['discover', 'films'] as Page[]).some((p) => canSeePage(context, p)))
      throw redirect({ to: landingPath(context), replace: true })
  },
  component: CollectionPage,
})
// The phone's Library tab: Films, Series or Music, whichever was open last.
const libraryRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/library',
  beforeLoad: ({ context }) => {
    throw redirect({ to: libraryPath(context) ?? landingPath(context), replace: true })
  },
})
// The bridge itself (the admin side) opens on its first page.
const bridgeRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/bridge',
  beforeLoad: (opts) => {
    requireAdmin(opts)
    throw redirect({ to: bridgeHome, replace: true })
  },
})
// The Ask page moved into the top of Discover (F2): /ask opens it with the
// search box ready.
const askRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/ask',
  beforeLoad: () => {
    throw redirect({ to: '/discover', search: { ask: true } })
  },
})
const accountRoute = createRoute({ getParentRoute: () => appRoute, path: '/account', component: AccountPage })

// Every settings section has its own route; anything else lands on General.
const settingsSectionRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings/$section',
  beforeLoad: (opts) => {
    requireAdmin(opts)
    throw redirect({ to: '/settings/general' })
  },
})

const routeTree = rootRoute.addChildren([
  setupRoute,
  loginRoute,
  importRoute,
  appRoute.addChildren([
    overviewRoute,
    overviewAliasRoute,
    settingsIndexRoute,
    generalRoute,
    mediaRoute,
    connectionsRoute,
    autopilotRoute,
    indexersSettingsRoute,
    notificationsRoute,
    usersSettingsRoute,
    userRoute,
    requestsRoute,
    askRoute,
    discoverRoute,
    genreRoute,
    studioRoute,
    networkRoute,
    titleRoute,
    titleTabRoute,
    oldTitleRoute,
    personRoute,
    collectionRoute,
    libraryRoute,
    bridgeRoute,
    accountRoute,
    settingsProfilesRoute,
    settingsSectionRoute,
    filmsRoute,
    filmRoute,
    seriesListRoute,
    seriesRoute,
    musicRoute,
    artistRoute,
    forecastRoute,
    activityRoute,
    foundRoute,
    musicInboxRoute,
    profilesRoute,
    indexersRoute,
    systemRoute,
  ]),
])

export function createAppRouter(queryClient: QueryClient) {
  const base = document.querySelector<HTMLMetaElement>('meta[name="stayarr-base"]')?.content ?? ''
  return createRouter({
    routeTree,
    context: { queryClient },
    basepath: base || '/',
    defaultPreload: 'intent',
    scrollRestoration: true,
  })
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof createAppRouter>
  }
}
