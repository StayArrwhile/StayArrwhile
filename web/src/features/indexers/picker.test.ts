import { describe, expect, it } from 'vitest'
import type { Definition } from '@/api/indexers'
import {
  countWords,
  searchCountWords,
  findSites,
  flareState,
  hostOf,
  languageName,
  mediaOf,
  mediaWords,
  mirrorsOf,
  needBadges,
  needSentences,
  needsOf,
  NO_FILTERS,
  passes,
  plainText,
  popularSites,
  POPULAR,
  rank,
  siteType,
  stepActions,
} from './picker'

/** A definition as the API sends it, with only what a test cares about. */
function def(p: Partial<Definition> & { id: string }): Definition {
  return {
    name: p.id,
    description: '',
    language: 'en-US',
    type: 'public',
    links: [`https://${p.id}.example/`],
    source: 'bundled',
    file: `${p.id}.yml`,
    modes: ['search'],
    login: 'none',
    captcha: false,
    flaresolverr: false,
    settings: [],
    categories: [2000, 5000],
    ...p,
  }
}

const setting = (name: string, type = 'text') => ({
  name,
  type,
  label: name,
  default: '',
  secret: false,
  options: [],
})

const ext = def({
  id: 'ext-to',
  name: 'EXT',
  description: 'EXT (ext.to) is a public torrent index for films, TV, music.',
  links: ['https://ext.to/'],
  flaresolverr: true,
  categories: [2000, 5000, 5070, 3000],
})
const x1337 = def({
  id: '1337x',
  name: '1337x',
  links: ['https://1337x.to/', 'https://1337x.st/', 'https://x1337x.ws/'],
  flaresolverr: true,
})
const tpb = def({ id: 'thepiratebay', name: 'The Pirate Bay', links: ['https://thepiratebay.org/'] })
const yts = def({ id: 'yts', name: 'YTS', categories: [2000, 2040, 2045] })
const eztv = def({ id: 'eztv', name: 'EZTV', categories: [5000, 5040] })
const nyaa = def({ id: 'nyaasi', name: 'Nyaa.si', language: 'en-US', categories: [5070, 3000] })
const lime = def({ id: 'limetorrents', name: 'LimeTorrents' })
const pier = def({
  id: 'pier',
  name: 'Pier',
  type: 'private',
  login: 'cookie',
  settings: [setting('cookie'), setting('info', 'info')],
})
const marina = def({
  id: 'marina',
  name: 'Marina',
  type: 'private',
  login: 'post',
  settings: [setting('username'), setting('password', 'password')],
})
const lockkeeper = def({
  id: 'lockkeeper',
  name: 'Lockkeeper',
  type: 'private',
  login: 'post',
  captcha: true,
  settings: [setting('username'), setting('password', 'password')],
})
const apiSite = def({
  id: 'zeta-api',
  name: 'Zeta',
  type: 'private',
  login: 'get',
  settings: [setting('apikey')],
})
const kinozal = def({
  id: 'kinozal',
  name: 'Kinozal',
  type: 'semi-private',
  language: 'ru-RU',
  login: 'post',
  settings: [setting('username'), setting('password', 'password')],
  categories: [2000, 5000, 3000],
})
const all = [ext, x1337, tpb, yts, eztv, nyaa, lime, pier, marina, lockkeeper, apiSite, kinozal]

describe('what a site needs', () => {
  it.each([
    [ext, 'none', true, [], ['No account needed', 'Behind a browser challenge: needs FlareSolverr']],
    [tpb, 'none', false, [], ['No account needed']],
    [pier, 'cookie', false, ['▲ Cookie'], ['Needs a browser cookie']],
    [marina, 'signin', false, ['▲ Sign-in'], ['Needs your username and password']],
    [lockkeeper, 'captcha', false, ['▲ Cookie'], ['Needs a browser cookie (captcha at sign-in)']],
    [apiSite, 'key', false, ['▲ API key'], ['Needs your API key from the site']],
    [
      x1337,
      'none',
      true,
      ['▲ FlareSolverr'],
      ['No account needed', 'Behind a browser challenge: needs FlareSolverr'],
    ],
  ])('%s', (d, account, fs, badges, sentences) => {
    const n = needsOf(d)
    expect(n).toEqual({ account, flaresolverr: fs })
    expect(needBadges(n).map((b) => `${b.symbol} ${b.word}`)).toEqual(d === ext ? ['▲ FlareSolverr'] : badges)
    expect(needSentences(n).map((s) => s.text)).toEqual(sentences)
  })

  it('a site with no account gets no badge, and says so in words with ●', () => {
    expect(needBadges(needsOf(tpb))).toEqual([])
    expect(needSentences(needsOf(tpb))).toEqual([{ tone: 'ok', text: 'No account needed' }])
  })

  it('a private site behind a challenge has both badges', () => {
    const n = needsOf({ ...marina, flaresolverr: true })
    expect(needBadges(n).map((b) => b.word)).toEqual(['Sign-in', 'FlareSolverr'])
  })
})

describe('filters', () => {
  it('reads the type, public when the definition does not say', () => {
    expect([pier, kinozal, tpb, def({ id: 'x', type: '' })].map(siteType)).toEqual([
      'private',
      'semi-private',
      'public',
      'public',
    ])
  })

  it('derives films, TV and music from the categories', () => {
    expect(mediaOf([2000, 2040])).toEqual(['films'])
    expect(mediaOf([5070])).toEqual(['tv'])
    expect(mediaOf([3000, 3010, 2000])).toEqual(['films', 'music'])
    expect(mediaOf([7000, 8000])).toEqual([])
    expect(mediaWords(['films', 'tv', 'music'])).toBe('Films, TV and music')
    expect(mediaWords(['tv', 'music'])).toBe('TV and music')
  })

  it('a type or medium picked keeps only those; several in a group are any of them', () => {
    expect(passes(pier, { types: ['private'], media: [] })).toBe(true)
    expect(passes(tpb, { types: ['private'], media: [] })).toBe(false)
    expect(passes(kinozal, { types: ['private', 'semi-private'], media: [] })).toBe(true)
    expect(passes(yts, { types: [], media: ['tv'] })).toBe(false)
    expect(passes(yts, { types: [], media: ['tv', 'films'] })).toBe(true)
    expect(passes(nyaa, { types: ['public'], media: ['music'] })).toBe(true)
    expect(passes(nyaa, { types: ['private'], media: ['music'] })).toBe(false)
  })
})

describe('search', () => {
  it('finds by name first, then by address, description and language', () => {
    expect(findSites(all, 'ext', NO_FILTERS)[0]).toBe(ext)
    expect(findSites(all, 'ext.to', NO_FILTERS)).toEqual([ext])
    expect(findSites(all, 'pirate bay', NO_FILTERS)).toEqual([tpb])
    expect(findSites(all, 'russian', NO_FILTERS)).toEqual([kinozal])
    expect(findSites(all, 'NYAA', NO_FILTERS)).toEqual([nyaa])
    expect(findSites(all, 'zzz', NO_FILTERS)).toEqual([])
  })

  it('a name that starts with the search beats one that only contains it', () => {
    const a = def({ id: 'a', name: 'Lime' })
    const b = def({ id: 'b', name: 'SubLime' })
    expect(rank(a, 'lime')).toBeLessThan(rank(b, 'lime'))
    expect(findSites([b, lime, a], 'lime', NO_FILTERS).map((d) => d.name)).toEqual([
      'Lime',
      'LimeTorrents',
      'SubLime',
    ])
  })

  it('with no search, every site that passes the filters, A to Z', () => {
    expect(findSites(all, '', { types: ['private'], media: [] }).map((d) => d.name)).toEqual([
      'Lockkeeper',
      'Marina',
      'Pier',
      'Zeta',
    ])
    expect(findSites(all, '  ', NO_FILTERS)).toHaveLength(all.length)
  })

  it('follows the filters while searching', () => {
    expect(findSites(all, 'pier', { types: ['semi-private'], media: [] })).toEqual([])
    expect(findSites(all, 'kino', { types: ['semi-private'], media: [] })).toEqual([kinozal])
  })

  it('counts in words', () => {
    expect(countWords(559, 559, false)).toBe('559 sites')
    expect(countWords(12, 559, true)).toBe('12 of 559 sites')
    expect(countWords(1, 1, false)).toBe('1 site')
    expect(countWords(0, 559, true)).toBe('No site matches')
  })

  it('tells sites named so from those that only mention it (v0.3.3)', () => {
    const found = findSites(all, 'kino', { types: [], media: [] })
    expect(searchCountWords(found, 'kino', all.length)).toBe(countWords(found.length, all.length, true))
    const mentioned = {
      ...kinozal,
      id: 'other',
      name: 'Other',
      links: ['https://other.example/'],
      description: 'Like Kinozal',
    }
    const both = findSites([kinozal, mentioned], 'kinozal', { types: [], media: [] })
    expect(searchCountWords(both, 'kinozal', 2)).toBe('1 site named “kinozal” · 1 more mention it')
  })
})

describe('the Popular row', () => {
  it('lists the popular public sites that are loaded, in order', () => {
    expect(POPULAR).toEqual([
      'ext-to',
      '1337x',
      'thepiratebay',
      'yts',
      'eztv',
      'torrentgalaxy',
      'nyaasi',
      'limetorrents',
    ])
    // TorrentGalaxy isn't bundled, so it isn't listed.
    expect(popularSites(all, NO_FILTERS).map((d) => d.id)).toEqual([
      'ext-to',
      '1337x',
      'thepiratebay',
      'yts',
      'eztv',
      'nyaasi',
      'limetorrents',
    ])
  })

  it('follows the filters, and is empty when only Private is picked', () => {
    expect(popularSites(all, { types: [], media: ['music'] }).map((d) => d.id)).toEqual(['ext-to', 'nyaasi'])
    expect(popularSites(all, { types: ['private'], media: [] })).toEqual([])
    expect(popularSites(all, { types: ['semi-private'], media: [] })).toEqual([])
    expect(popularSites(all, { types: ['private', 'public'], media: [] })).toHaveLength(7)
  })
})

describe('addresses and words', () => {
  it('shows a link as its host', () => {
    expect(hostOf('https://ext.to/')).toBe('ext.to')
    expect(hostOf('https://yts.example/browse/')).toBe('yts.example/browse')
    expect(hostOf('not a url/')).toBe('not a url')
  })

  it('lists each mirror once', () => {
    expect(
      mirrorsOf(def({ id: 'm', links: ['https://a.example/', 'https://a.example', 'https://b.example/'] })),
    ).toEqual(['https://a.example/', 'https://b.example/'])
  })

  it('names languages', () => {
    expect(languageName('en-US')).toBe('English')
    expect(languageName('ru-RU')).toBe('Russian')
    expect(languageName('')).toBe('')
  })

  it('reads a description as plain text', () => {
    expect(plainText('A <b>tracker</b><br>for films')).toBe('A tracker for films')
  })
})

describe('FlareSolverr', () => {
  it.each([
    [undefined, 'progress', 'Checking FlareSolverr…', false],
    [{ state: 'answering', url: 'http://fs:8191', checkedAt: 1 }, 'ok', 'FlareSolverr is answering', false],
    [
      { state: 'not_answering', url: 'http://192.0.2.50:8191', cause: 'connection refused', checkedAt: 1 },
      'error',
      "FlareSolverr isn't answering at http://192.0.2.50:8191",
      true,
    ],
    [{ state: 'not_set_up', url: '', checkedAt: 1 }, 'warn', "You haven't set up FlareSolverr", true],
  ] as const)('%o', (p, tone, text, settings) => {
    const s = flareState(p)
    expect(s.tone).toBe(tone)
    expect(s.text).toBe(text)
    expect(!!s.settings).toBe(settings)
  })

  it('not answering says why and what to do', () => {
    expect(
      flareState({ state: 'not_answering', url: 'http://fs:8191', cause: 'connection refused', checkedAt: 1 })
        .fix,
    ).toBe('Connection refused. Start FlareSolverr, or check its address.')
  })
})

describe('a failed test', () => {
  const mirrors = mirrorsOf(x1337)
  it('could not reach the site: the other mirrors, then save it switched off', () => {
    expect(
      stepActions('unreachable', { mirrors, current: 'https://1337x.to/', fsOn: true, fs: 'answering' }),
    ).toEqual([
      { kind: 'mirror', label: 'Try 1337x.st', url: 'https://1337x.st/' },
      { kind: 'mirror', label: 'Try x1337x.ws', url: 'https://x1337x.ws/' },
      { kind: 'save-off', label: 'Save it switched off' },
    ])
    expect(stepActions('unreachable', { mirrors: [], current: 'http://127.0.0.1:1', fsOn: false })).toEqual([
      { kind: 'save-off', label: 'Save it switched off' },
    ])
  })

  it('a challenge with FlareSolverr off: turn it on; down or not set up: its settings', () => {
    expect(
      stepActions('challenge', { mirrors: [], current: '', fsOn: false, fs: 'answering' }).map((a) => a.kind),
    ).toEqual(['route-fs', 'save-off'])
    expect(
      stepActions('challenge', { mirrors: [], current: '', fsOn: true, fs: 'not_answering' }).map(
        (a) => a.kind,
      ),
    ).toEqual(['fs-settings', 'save-off'])
    expect(
      stepActions('challenge', { mirrors: [], current: '', fsOn: false, fs: 'not_set_up' }).map(
        (a) => a.kind,
      ),
    ).toEqual(['fs-settings', 'save-off'])
  })

  it('sign-in and captcha are fixed in the fields: nothing else, and no saving switched off', () => {
    expect(stepActions('signin', { mirrors, current: 'https://1337x.to/', fsOn: false })).toEqual([])
    expect(stepActions('captcha', { mirrors, current: 'https://1337x.to/', fsOn: false })).toEqual([])
    expect(stepActions(undefined, { mirrors, current: '', fsOn: false })).toEqual([])
  })
})
