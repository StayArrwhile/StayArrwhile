import { canSeePage, pagePath, type Page, type PageAccess } from './pages'

/**
 * The app's navigation (F25, v0.3.0): a top bar for the places everyone
 * goes, and The bridge (the admin side) behind one door. Page codes and
 * addresses are unchanged from v0.2.x; only the labels and where the links
 * sit are new ("overview" is labelled Home, "forecast" Coming up).
 */
export interface Place {
  path: string
  label: string
  /** The F7 page a member needs to open it; none for the bridge's pages. */
  page?: Page
}

/** The top bar, in order. Requests is here only for the household: admins have it on the bridge. */
const top: Place[] = [
  { path: '/', label: 'Home', page: 'overview' },
  { path: '/discover', label: 'Discover', page: 'discover' },
  { path: '/films', label: 'Films', page: 'films' },
  { path: '/series', label: 'Series', page: 'series' },
  { path: '/music', label: 'Music', page: 'music' },
  { path: '/requests', label: 'Requests', page: 'requests' },
  { path: '/forecast', label: 'Coming up', page: 'forecast' },
]

/** Where Home is for this account: / when they land on it, /overview otherwise. */
export function homePath(a: PageAccess): string {
  return a.admin ? '/' : pagePath('overview', a.landing)
}

/** The top bar's places for this account. */
export function topPlaces(a: PageAccess): Place[] {
  return top
    .filter((p) => (p.page === 'requests' ? !a.admin : true))
    .filter((p) => !p.page || canSeePage(a, p.page))
    .map((p) => (p.path === '/' ? { ...p, path: homePath(a) } : p))
}

export interface BridgePlaces {
  label: string
  places: Place[]
}

/** The bridge: the admin side's pages, in three groups. Owners and admins only. */
export const bridgeGroups: BridgePlaces[] = [
  {
    label: 'Now',
    places: [
      { path: '/activity', label: 'Activity' },
      { path: '/requests', label: 'Requests' },
    ],
  },
  {
    label: 'Set up',
    places: [
      { path: '/indexers', label: 'Indexers' },
      { path: '/settings/connections', label: 'Connections' },
      { path: '/settings/autopilot', label: 'Autopilot' },
      { path: '/profiles', label: 'Profiles' },
      { path: '/settings/media', label: 'Files and naming' },
      { path: '/settings/notifications', label: 'Notifications' },
      { path: '/settings/users', label: 'People' },
      { path: '/settings/general', label: 'General' },
    ],
  },
  { label: 'Health', places: [{ path: '/system', label: 'System' }] },
]

/** Where "The bridge" itself goes: its first page. */
export const bridgeHome = '/activity'

/** Addresses that belong to a bridge page without being its own (the old settings tabs). */
const bridgeAliases: Record<string, string> = {
  '/settings/indexers': '/indexers',
  '/settings/profiles': '/profiles',
}

/** The bridge page a path belongs to, if any ("/settings/users/3" → "/settings/users"). */
export function bridgePlace(pathname: string): string | undefined {
  for (const [from, to] of Object.entries(bridgeAliases)) {
    if (pathname === from || pathname.startsWith(from + '/')) return to
  }
  for (const g of bridgeGroups) {
    for (const p of g.places) {
      if (pathname === p.path || pathname.startsWith(p.path + '/')) return p.path
    }
  }
  return pathname === '/settings' ? '/settings/general' : undefined
}

/** Whether a path is on the bridge for this account (Requests is, for admins only). */
export function onBridge(pathname: string, admin: boolean): boolean {
  if (!admin) return false
  return bridgePlace(pathname) !== undefined
}

/**
 * The place a title's page belongs to (v0.3.2): a film's page is under
 * Films, a series' under Series, a collection under Films and a person
 * under Discover. Other paths are returned as they are.
 */
export function homeOf(pathname: string): string {
  if (pathname.startsWith('/title/film/') || pathname.startsWith('/collection/')) return '/films' + pathname
  if (pathname.startsWith('/title/series/')) return '/series' + pathname
  if (pathname.startsWith('/person/')) return '/discover' + pathname
  return pathname
}

/**
 * Where the bar says a title's page is. A title the library has (and whose
 * library page the viewer may open) is under Films or Series; any other is
 * under Discover, like its Back chip. `here` is undefined until the title
 * has loaded: the path is left as it is.
 */
export function titleAt(pathname: string, here: boolean | undefined, discover: boolean): string {
  if (here === false && discover && /^\/title\/(film|series)\//.test(pathname)) return '/discover' + pathname
  return pathname
}

/** Whether a top-bar place is the current one. */
export function placeCurrent(place: string, pathname: string): boolean {
  if (place === '/' || place === '/overview') return pathname === '/' || pathname === '/overview'
  const at = homeOf(pathname)
  return at === place || at.startsWith(place + '/')
}

export type LibraryKind = 'films' | 'series' | 'music'
const libraryKinds: LibraryKind[] = ['films', 'series', 'music']
const kindLabels: Record<LibraryKind, string> = { films: 'Films', series: 'Series', music: 'Music' }

/** The library kinds this account may open (the phone's Library tab holds them). */
export function libraryPlaces(a: PageAccess): Place[] {
  return libraryKinds
    .filter((k) => canSeePage(a, k))
    .map((k) => ({ path: `/${k}`, label: kindLabels[k], page: k }))
}

/** The library kind a path is in, if any. */
export function libraryKindOf(pathname: string): LibraryKind | undefined {
  const first = homeOf(pathname).split('/')[1] ?? ''
  return (libraryKinds as string[]).includes(first) ? (first as LibraryKind) : undefined
}

const LAST_KIND = 'stayarr.library.kind'

/** The Library tab remembers which of Films, Series and Music was open last. */
export function rememberLibraryKind(kind: LibraryKind) {
  try {
    window.localStorage.setItem(LAST_KIND, kind)
  } catch {
    // A private window: the tab opens on the first kind each time.
  }
}

/** Where the Library tab (/library) goes: the kind opened last, else the first one allowed. */
export function libraryPath(a: PageAccess): string | undefined {
  const allowed = libraryPlaces(a)
  if (allowed.length === 0) return undefined
  let last: string | null = null
  try {
    last = window.localStorage.getItem(LAST_KIND)
  } catch {
    last = null
  }
  return (allowed.find((p) => p.path === `/${last}`) ?? allowed[0]!).path
}

/** A phone tab: a place, the Library tab, or More. */
export interface Tab {
  key: 'home' | 'discover' | 'library' | 'activity' | 'requests' | 'forecast' | 'more'
  label: string
  /** Where it goes; none for More, which opens a sheet. */
  path?: string
}

/**
 * The phone's tabs. Owners and admins: Home, Discover, Library, Activity
 * and More. The household: Home, then Discover, Library, Requests and
 * Coming up as allowed, which is five at most, so they never need More.
 */
export function phoneTabs(a: PageAccess): Tab[] {
  const lib = libraryPath(a)
  if (a.admin) {
    return [
      { key: 'home', label: 'Home', path: '/' },
      { key: 'discover', label: 'Discover', path: '/discover' },
      { key: 'library', label: 'Library', path: '/library' },
      { key: 'activity', label: 'Activity', path: '/activity' },
      { key: 'more', label: 'More' },
    ]
  }
  const tabs: Tab[] = []
  if (canSeePage(a, 'overview')) tabs.push({ key: 'home', label: 'Home', path: homePath(a) })
  if (canSeePage(a, 'discover')) tabs.push({ key: 'discover', label: 'Discover', path: '/discover' })
  if (lib) tabs.push({ key: 'library', label: 'Library', path: '/library' })
  if (canSeePage(a, 'requests')) tabs.push({ key: 'requests', label: 'Requests', path: '/requests' })
  if (canSeePage(a, 'forecast')) tabs.push({ key: 'forecast', label: 'Coming up', path: '/forecast' })
  return tabs
}

/** Whether a phone tab is the current one. */
export function tabCurrent(tab: Tab, pathname: string): boolean {
  switch (tab.key) {
    case 'home':
      return pathname === '/' || pathname === '/overview'
    case 'library':
      return pathname === '/library' || libraryKindOf(pathname) !== undefined
    case 'more':
      return false
    default: {
      const at = homeOf(pathname)
      return !!tab.path && (at === tab.path || at.startsWith(tab.path + '/'))
    }
  }
}

/** The name the phone's top bar shows for a path. */
export function placeTitle(pathname: string, admin: boolean): string {
  if (pathname === '/' || pathname === '/overview') return 'Home'
  if (libraryKindOf(pathname) || pathname === '/library') return 'Library'
  if (homeOf(pathname).startsWith('/discover')) return 'Discover'
  if (pathname.startsWith('/forecast')) return 'Coming up'
  if (pathname.startsWith('/account')) return 'Your account'
  if (pathname.startsWith('/requests')) return 'Requests'
  if (admin) {
    const on = bridgePlace(pathname)
    for (const g of bridgeGroups) {
      const p = g.places.find((x) => x.path === on)
      if (p) return p.label
    }
  }
  return ''
}
