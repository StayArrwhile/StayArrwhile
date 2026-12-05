import {
  BellIcon,
  CalendarIcon,
  DiscoverIcon,
  FilmIcon,
  FolderIcon,
  GearIcon,
  HomeIcon,
  InboxIcon,
  LibraryIcon,
  LinkIcon,
  CompassIcon,
  MusicIcon,
  PulseIcon,
  RadarIcon,
  ServerIcon,
  SlidersIcon,
  TvIcon,
  UsersIcon,
} from '@/components/primitives'
import type { Page } from '@/app/pages'
import { sectionPath } from './sectionPath'

type Icon = typeof HomeIcon

/** Each section's icon ("Clean classic": v0.2.4 for the main pages, v0.2.6
 * for the rest), by its path. One icon per section everywhere: the sidebar
 * (and the phone menu, which is the sidebar), the phone tabs, ⌘K and the
 * page headers. */
const byPath: Record<string, Icon> = {
  '/': HomeIcon,
  '/overview': HomeIcon,
  '/discover': DiscoverIcon,
  '/films': FilmIcon,
  '/series': TvIcon,
  '/music': MusicIcon,
  '/forecast': CalendarIcon,
  '/activity': PulseIcon,
  '/requests': InboxIcon,
  '/indexers': RadarIcon,
  '/profiles': SlidersIcon,
  '/settings': GearIcon,
  '/system': ServerIcon,
}
const pagePaths: Record<Page, string> = {
  overview: '/',
  discover: '/discover',
  requests: '/requests',
  forecast: '/forecast',
  films: '/films',
  series: '/series',
  music: '/music',
}

/** Decorative (always beside the page's name). A path outside the sections
 * shows the fallback. */
export function PageIcon({
  page,
  path,
  size,
  className,
  fallback = null,
}: {
  page?: Page
  path?: string
  size?: number
  className?: string
  fallback?: React.ReactNode
}) {
  const key = page ? pagePaths[page] : path !== undefined ? sectionPath(path) : undefined
  const Icon = key ? byPath[key] : undefined
  return Icon ? <Icon size={size} className={className} /> : fallback
}

// v0.3.0: the bridge's own pages, and the phone's Library tab.
const byPlace: Record<string, Icon> = {
  '/library': LibraryIcon,
  '/settings/connections': LinkIcon,
  '/settings/autopilot': CompassIcon,
  '/settings/media': FolderIcon,
  '/library/found': FolderIcon,
  '/settings/notifications': BellIcon,
  '/settings/users': UsersIcon,
  '/settings/general': GearIcon,
}

/** The icon of a place in the new shell: a bridge page's own, else its section's. */
export function PlaceIcon({ path, size, className }: { path: string; size?: number; className?: string }) {
  const Own = byPlace[path]
  return Own ? (
    <Own size={size} className={className} />
  ) : (
    <PageIcon path={path} size={size} className={className} />
  )
}
