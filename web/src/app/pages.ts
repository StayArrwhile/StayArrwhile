import type { Schemas } from '@/api/client'

/** A page a member or kids account can be given (field notes F7). */
export type Page = Schemas['Page']

export const allPages: Page[] = ['discover', 'requests', 'overview', 'films', 'series', 'music', 'forecast']

export const pageLabels: Record<Page, string> = {
  discover: 'Discover',
  requests: 'Requests',
  // v0.3.0 (F25): "overview" is labelled Home and "forecast" Coming up;
  // the codes and the addresses stay as they were.
  overview: 'Home',
  films: 'Films',
  series: 'Series',
  music: 'Music',
  forecast: 'Coming up',
}

/**
 * The address of a page. The Overview lives at / for whoever lands on it;
 * someone who lands elsewhere opens it at /overview (/ takes them to their
 * landing page).
 */
export function pagePath(page: Page | '' | undefined, landing: Page | '' | undefined): string {
  if (!page) return '/account'
  if (page === 'overview') return landing === 'overview' ? '/' : '/overview'
  return `/${page}`
}

/** The page a top-level path belongs to, if any. */
export function pageOfPath(path: string): Page | undefined {
  if (path === '/' || path === '/overview') return 'overview'
  const first = path.split('/')[1] ?? ''
  if (first === 'ask') return 'discover'
  return (allPages as string[]).includes(first) ? (first as Page) : undefined
}

/** Who may open what: the owner and admins see every page. */
export interface PageAccess {
  admin: boolean
  pages: Page[]
  landing: Page | ''
}

export function canSeePage(a: PageAccess, page: Page): boolean {
  return a.admin || a.pages.includes(page)
}

/** Where someone arrives: their landing page (the Overview for admins). */
export function landingPath(a: PageAccess): string {
  return a.admin ? '/' : pagePath(a.landing, a.landing)
}

/** The library page a title opens on: films for a film, series for a series. */
export function kindPage(kind: string): Page {
  return kind === 'series' ? 'series' : kind === 'music' || kind === 'album' ? 'music' : 'films'
}
