import type { Definition, FlareSolverrPing } from '@/api/indexers'
import type { Tone } from '@/components/primitives'

// The Add indexer picker's words and filters (field notes item 62), kept
// apart from the screen so they can be tested: what a site needs, the
// type and media filters, the search, the Popular row, FlareSolverr's
// state and what a failed test offers.

export type SiteType = 'public' | 'semi-private' | 'private'
export type Media = 'films' | 'tv' | 'music'

export const SITE_TYPES: Array<{ value: SiteType; label: string }> = [
  { value: 'public', label: 'Public' },
  { value: 'semi-private', label: 'Semi-private' },
  { value: 'private', label: 'Private' },
]

export const MEDIA: Array<{ value: Media; label: string }> = [
  { value: 'films', label: 'Films' },
  { value: 'tv', label: 'TV' },
  { value: 'music', label: 'Music' },
]

export interface Filters {
  types: SiteType[]
  media: Media[]
}

export const NO_FILTERS: Filters = { types: [], media: [] }

/** The site's type; a definition that doesn't say is public. */
export function siteType(def: Pick<Definition, 'type'>): SiteType {
  const t = def.type.toLowerCase()
  return t === 'private' || t === 'semi-private' ? t : 'public'
}

/** What a site has, from its Newznab categories: 2000s films, 5000s TV, 3000s music. */
export function mediaOf(categories: number[]): Media[] {
  const has = (from: number) => categories.some((c) => c >= from && c < from + 1000)
  const out: Media[] = []
  if (has(2000)) out.push('films')
  if (has(5000)) out.push('tv')
  if (has(3000)) out.push('music')
  return out
}

/** "Films, TV and music". */
export function mediaWords(media: Media[]): string {
  const words = media.map((m, i) => {
    const w = MEDIA.find((x) => x.value === m)!.label
    return i === 0 || m === 'tv' ? w : w.toLowerCase()
  })
  if (words.length <= 1) return words[0] ?? ''
  return `${words.slice(0, -1).join(', ')} and ${words[words.length - 1]}`
}

/**
 * How a site is signed in to: no account, a username and password, a
 * cookie from the browser (its own sign-in, or because the sign-in shows a
 * captcha StayArrwhile can't answer), or an API key from the site.
 */
export type Account = 'none' | 'signin' | 'cookie' | 'captcha' | 'key'

export interface Needs {
  account: Account
  flaresolverr: boolean
}

const KEY = /^(apikey|api_key|passkey|pid|rsskey|authkey|.*token)$/i

export function needsOf(def: Pick<Definition, 'login' | 'captcha' | 'flaresolverr' | 'settings'>): Needs {
  const names = def.settings.filter((s) => !s.type.startsWith('info')).map((s) => s.name.toLowerCase())
  const has = (n: string) => names.includes(n)
  let account: Account = 'none'
  if (def.login === 'cookie' || has('cookie')) account = 'cookie'
  else if (def.login !== 'none' && def.captcha) account = 'captcha'
  else if (has('username') || has('password') || has('email')) account = 'signin'
  else if (names.some((n) => KEY.test(n))) account = 'key'
  else if (def.login !== 'none') account = 'signin'
  return { account, flaresolverr: !!def.flaresolverr }
}

/** A need as a badge: a symbol and a short word. No account needed has none. */
export interface NeedBadge {
  key: string
  symbol: '▲'
  word: string
}

export function needBadges(n: Needs): NeedBadge[] {
  const out: NeedBadge[] = []
  const word: Partial<Record<Account, string>> = {
    signin: 'Sign-in',
    cookie: 'Cookie',
    captcha: 'Cookie',
    key: 'API key',
  }
  const w = word[n.account]
  if (w) out.push({ key: n.account, symbol: '▲', word: w })
  if (n.flaresolverr) out.push({ key: 'flaresolverr', symbol: '▲', word: 'FlareSolverr' })
  return out
}

/** What a site needs, said before saving. */
export function needSentences(n: Needs): Array<{ tone: Tone; text: string }> {
  const account: Record<Account, string> = {
    none: 'No account needed',
    signin: 'Needs your username and password',
    cookie: 'Needs a browser cookie',
    captcha: 'Needs a browser cookie (captcha at sign-in)',
    key: 'Needs your API key from the site',
  }
  const out: Array<{ tone: Tone; text: string }> = [
    { tone: n.account === 'none' ? 'ok' : 'warn', text: account[n.account] },
  ]
  if (n.flaresolverr) out.push({ tone: 'warn', text: 'Behind a browser challenge: needs FlareSolverr' })
  return out
}

const names = (() => {
  try {
    return new Intl.DisplayNames(['en'], { type: 'language' })
  } catch {
    return null
  }
})()

/** "English" for en-US, "Chinese" for zh-CN. */
export function languageName(tag: string): string {
  if (!tag) return ''
  const base = tag.split(/[-_]/)[0]!
  try {
    return names?.of(base) ?? tag
  } catch {
    return tag
  }
}

/** A link's host and path, for showing: "ext.to", "yts.mx/browse". */
export function hostOf(link: string): string {
  try {
    const u = new URL(link)
    const path = u.pathname.replace(/\/+$/, '')
    return u.host + path
  } catch {
    return link.replace(/^https?:\/\//, '').replace(/\/+$/, '')
  }
}

/** The definition's addresses, each once, in its order. */
export function mirrorsOf(def: Pick<Definition, 'links'>): string[] {
  const seen = new Set<string>()
  return def.links.filter((l) => {
    const h = hostOf(l)
    if (!h || seen.has(h)) return false
    seen.add(h)
    return true
  })
}

/** Plain text of a definition's description (some carry HTML). */
export function plainText(s: string): string {
  return s
    .replace(/<br\s*\/?>/gi, ' ')
    .replace(/<[^>]+>/g, '')
    .replace(/\s+/g, ' ')
    .trim()
}

export function passes(def: Pick<Definition, 'type' | 'categories'>, f: Filters): boolean {
  if (f.types.length && !f.types.includes(siteType(def))) return false
  if (f.media.length) {
    const m = mediaOf(def.categories)
    if (!f.media.some((x) => m.includes(x))) return false
  }
  return true
}

/** Lower case without accents, so "nyaa" finds "Nyaa.si" and "ceske" finds "České". */
export function fold(s: string): string {
  return s.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase()
}

const byName = (a: Definition, b: Definition) => a.name.localeCompare(b.name, 'en', { sensitivity: 'base' })

/**
 * How well a site matches a search (lower is better; -1 is no match).
 * Every word must be found in its name, id, addresses, description or
 * language; a name that starts with the search comes first.
 */
export function rank(def: Definition, query: string): number {
  const q = fold(query.trim())
  if (!q) return 0
  const name = fold(def.name)
  const words = q.split(/\s+/)
  const hosts = def.links.map((l) => fold(hostOf(l)))
  const hay = [name, fold(def.id), ...hosts, fold(def.description), fold(languageName(def.language))].join(
    ' ',
  )
  if (!words.every((w) => hay.includes(w))) return -1
  if (name === q) return 0
  if (name.startsWith(q)) return 1
  if (name.split(/[^a-z0-9]+/).some((w) => w.startsWith(q))) return 2
  if (name.includes(q)) return 3
  if (fold(def.id).includes(q) || hosts.some((h) => h.includes(q))) return 4
  if (words.every((w) => name.includes(w))) return 5
  return 6
}

/** The sites that pass the filters and match the search: best first, else A to Z. */
export function findSites(defs: Definition[], query: string, f: Filters): Definition[] {
  const list = defs.filter((d) => passes(d, f))
  if (!query.trim()) return list.sort(byName)
  return list
    .map((d) => [rank(d, query), d] as const)
    .filter(([r]) => r >= 0)
    .sort((a, b) => a[0] - b[0] || byName(a[1], b[1]))
    .map(([, d]) => d)
}

/**
 * The Popular row: public sites, in this order, shown only when bundled
 * (or in the owner's folder). TorrentGalaxy isn't in the bundled snapshot.
 */
export const POPULAR = [
  'ext-to',
  '1337x',
  'thepiratebay',
  'yts',
  'eztv',
  'torrentgalaxy',
  'nyaasi',
  'limetorrents',
] as const

/** The popular sites that pass the filters (none when only Private is picked). */
export function popularSites(defs: Definition[], f: Filters): Definition[] {
  const byId = new Map(defs.map((d) => [d.id, d]))
  return POPULAR.map((id) => byId.get(id)).filter((d): d is Definition => !!d && passes(d, f))
}

/** "559 sites", "12 of 559 sites", "No site matches". */
export function countWords(shown: number, total: number, narrowed: boolean): string {
  if (shown === 0) return 'No site matches'
  const sites = (n: number) => `${n.toLocaleString('en-GB')} ${n === 1 ? 'site' : 'sites'}`
  return narrowed ? `${shown.toLocaleString('en-GB')} of ${sites(total)}` : sites(total)
}

/**
 * While searching, the sites named so (by name or address) are told apart
 * from those whose description only mentions it (v0.3.3, the design review:
 * "tor" is in nearly every "Torrent Tracker"): "8 sites named “tor” · 426
 * more mention it". When every match is named, countWords says it.
 */
export function searchCountWords(sites: Definition[], query: string, total: number): string {
  const q = query.trim()
  const named = q ? sites.filter((d) => rank(d, q) <= 4).length : sites.length
  if (!q || named === sites.length) return countWords(sites.length, total, true)
  const n = (k: number) => k.toLocaleString('en-GB')
  return `${n(named)} ${named === 1 ? 'site' : 'sites'} named “${q}” · ${n(sites.length - named)} more mention it`
}

/** FlareSolverr's state, as a symbol and words, with the fix. */
export interface FlareState {
  tone: Tone
  text: string
  fix?: string
  /** Offer the way to the Indexers page's Search and FlareSolverr section. */
  settings?: boolean
}

export function flareState(p: FlareSolverrPing | undefined): FlareState {
  if (!p) return { tone: 'progress', text: 'Checking FlareSolverr…' }
  switch (p.state) {
    case 'answering':
      return { tone: 'ok', text: 'FlareSolverr is answering' }
    case 'not_answering':
      return {
        tone: 'error',
        text: `FlareSolverr isn't answering at ${p.url}`,
        fix: `${p.cause ? `${p.cause[0]!.toUpperCase()}${p.cause.slice(1)}. ` : ''}Start FlareSolverr, or check its address.`,
        settings: true,
      }
    default:
      return {
        tone: 'warn',
        text: "You haven't set up FlareSolverr",
        fix: 'Add its address on the Indexers page, under Search and FlareSolverr.',
        settings: true,
      }
  }
}

/** Where a failed "Test and save" stopped (the server's Problem.step). */
export type TestStep = 'unreachable' | 'signin' | 'captcha' | 'challenge'

export type StepAction =
  | { kind: 'mirror'; label: string; url: string }
  | { kind: 'route-fs'; label: string }
  | { kind: 'fs-settings'; label: string }
  | { kind: 'save-off'; label: string }

/**
 * What a failed test offers besides its fix: another of the site's
 * addresses, FlareSolverr turned on, the way to FlareSolverr's settings,
 * and, when the site couldn't be reached or the challenge stood in the
 * way, a quiet "Save it switched off" to come back to.
 */
export function stepActions(
  step: TestStep | undefined,
  ctx: { mirrors: string[]; current: string; fsOn: boolean; fs?: FlareSolverrPing['state'] },
): StepAction[] {
  const out: StepAction[] = []
  if (step === 'unreachable') {
    const here = hostOf(ctx.current)
    for (const url of ctx.mirrors.filter((m) => hostOf(m) !== here).slice(0, 3)) {
      out.push({ kind: 'mirror', label: `Try ${hostOf(url)}`, url })
    }
  }
  if (step === 'challenge') {
    if (!ctx.fsOn && ctx.fs !== 'not_set_up' && ctx.fs !== 'not_answering') {
      out.push({ kind: 'route-fs', label: 'Route through FlareSolverr and test again' })
    }
    if (ctx.fs === 'not_set_up' || ctx.fs === 'not_answering' || (ctx.fsOn && !ctx.fs)) {
      out.push({ kind: 'fs-settings', label: 'Open Search and FlareSolverr' })
    }
  }
  if (step === 'unreachable' || step === 'challenge')
    out.push({ kind: 'save-off', label: 'Save it switched off' })
  return out
}
