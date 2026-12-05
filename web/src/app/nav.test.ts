import { beforeEach, describe, expect, it } from 'vitest'
import {
  bridgeGroups,
  bridgePlace,
  homeOf,
  homePath,
  libraryKindOf,
  libraryPath,
  onBridge,
  phoneTabs,
  placeCurrent,
  titleAt,
  placeTitle,
  rememberLibraryKind,
  tabCurrent,
  topPlaces,
} from './nav'
import type { PageAccess } from './pages'

const owner: PageAccess = { admin: true, pages: [], landing: 'overview' }
// A new member since v0.3.0: Discover, Requests and Home, landing on Home.
const member: PageAccess = { admin: false, pages: ['discover', 'requests', 'overview'], landing: 'overview' }
const everything: PageAccess = {
  admin: false,
  pages: ['discover', 'requests', 'overview', 'films', 'series', 'music', 'forecast'],
  landing: 'overview',
}

const labels = (list: Array<{ label: string }>) => list.map((p) => p.label)

describe('the top bar', () => {
  it('shows the owner Home, Discover, the library and Coming up; Requests is on the bridge', () => {
    expect(labels(topPlaces(owner))).toEqual(['Home', 'Discover', 'Films', 'Series', 'Music', 'Coming up'])
  })

  it('shows a member only the pages they may open, with Requests', () => {
    expect(labels(topPlaces(member))).toEqual(['Home', 'Discover', 'Requests'])
    expect(labels(topPlaces(everything))).toEqual([
      'Home',
      'Discover',
      'Films',
      'Series',
      'Music',
      'Requests',
      'Coming up',
    ])
  })

  it('never says Overview, Forecast or Manage', () => {
    const all = [
      ...labels(topPlaces(owner)),
      ...labels(topPlaces(everything)),
      ...bridgeGroups.flatMap((g) => [g.label, ...labels(g.places)]),
      ...labels(phoneTabs(owner)),
      ...labels(phoneTabs(everything)),
    ]
    for (const word of ['Overview', 'Forecast', 'Manage']) {
      expect(all.join(' ')).not.toContain(word)
    }
  })

  it('puts Home at / for whoever lands on it, and at /overview otherwise', () => {
    expect(homePath(owner)).toBe('/')
    expect(homePath(member)).toBe('/')
    expect(homePath({ ...everything, landing: 'discover' })).toBe('/overview')
  })

  it('knows the current place', () => {
    expect(placeCurrent('/', '/')).toBe(true)
    expect(placeCurrent('/', '/overview')).toBe(true)
    expect(placeCurrent('/overview', '/')).toBe(true)
    expect(placeCurrent('/films', '/films/12')).toBe(true)
    expect(placeCurrent('/films', '/filmstrip')).toBe(false)
    expect(placeCurrent('/discover', '/discover/title/film/1')).toBe(true)
  })
})

describe('the bridge', () => {
  it('is for owners and admins only', () => {
    expect(onBridge('/activity', true)).toBe(true)
    expect(onBridge('/activity', false)).toBe(false)
    expect(onBridge('/requests', true)).toBe(true)
    expect(onBridge('/requests', false)).toBe(false)
    expect(onBridge('/films', true)).toBe(false)
  })

  it('finds the page an address belongs to, the old settings tabs included', () => {
    expect(bridgePlace('/settings/users/3')).toBe('/settings/users')
    expect(bridgePlace('/settings/indexers')).toBe('/indexers')
    expect(bridgePlace('/settings/profiles')).toBe('/profiles')
    expect(bridgePlace('/settings')).toBe('/settings/general')
    expect(bridgePlace('/system')).toBe('/system')
    expect(bridgePlace('/discover')).toBeUndefined()
  })

  it('has three groups: Now, Set up, Health', () => {
    expect(bridgeGroups.map((g) => g.label)).toEqual(['Now', 'Set up', 'Health'])
    expect(labels(bridgeGroups[1]!.places)).toEqual([
      'Indexers',
      'Connections',
      'Autopilot',
      'Profiles',
      'Files and naming',
      'Notifications',
      'People',
      'General',
    ])
  })
})

describe('the phone tabs', () => {
  beforeEach(() => window.localStorage.clear())

  it('gives the owner Home, Discover, Library, Activity and More', () => {
    expect(labels(phoneTabs(owner))).toEqual(['Home', 'Discover', 'Library', 'Activity', 'More'])
  })

  it('gives a new member Home, Discover and Requests', () => {
    expect(labels(phoneTabs(member))).toEqual(['Home', 'Discover', 'Requests'])
  })

  it('gives a member with everything five tabs and no More', () => {
    expect(labels(phoneTabs(everything))).toEqual(['Home', 'Discover', 'Library', 'Requests', 'Coming up'])
  })

  it('lights Library for Films, Series and Music', () => {
    const lib = phoneTabs(owner).find((t) => t.key === 'library')!
    for (const path of ['/films', '/series/4', '/music', '/library']) {
      expect(tabCurrent(lib, path)).toBe(true)
    }
    expect(tabCurrent(lib, '/discover')).toBe(false)
  })

  it('opens the Library tab on the kind used last, if it is still allowed', () => {
    expect(libraryPath(owner)).toBe('/films')
    rememberLibraryKind('music')
    expect(libraryPath(owner)).toBe('/music')
    expect(libraryPath({ admin: false, pages: ['series'], landing: 'series' })).toBe('/series')
    expect(libraryPath(member)).toBeUndefined()
  })
})

describe('the phone top bar title', () => {
  it('names the place', () => {
    expect(placeTitle('/', true)).toBe('Home')
    expect(placeTitle('/films/3', false)).toBe('Library')
    expect(placeTitle('/forecast', false)).toBe('Coming up')
    expect(placeTitle('/settings/media', true)).toBe('Files and naming')
    expect(placeTitle('/settings/users/3', true)).toBe('People')
    expect(placeTitle('/requests', false)).toBe('Requests')
    expect(placeTitle('/settings/media', false)).toBe('')
  })
})

describe('a title’s place (v0.3.2)', () => {
  it('a film’s page is under Films, a series’ under Series, a person under Discover', () => {
    expect(homeOf('/title/film/812001/releases')).toBe('/films/title/film/812001/releases')
    expect(placeCurrent('/films', '/title/film/812001')).toBe(true)
    expect(placeCurrent('/series', '/title/film/812001')).toBe(false)
    expect(placeCurrent('/series', '/title/series/91001/cast')).toBe(true)
    expect(placeCurrent('/films', '/collection/5001')).toBe(true)
    expect(placeCurrent('/discover', '/person/7000000')).toBe(true)
    expect(libraryKindOf('/title/series/91001')).toBe('series')
    expect(placeTitle('/title/film/812001', false)).toBe('Library')
    expect(placeTitle('/person/7000000', false)).toBe('Discover')
  })

  it('a title the library doesn’t have is under Discover, like its Back chip', () => {
    const at = titleAt('/title/film/812020', false, true)
    expect(placeCurrent('/discover', at)).toBe(true)
    expect(placeCurrent('/films', at)).toBe(false)
    expect(libraryKindOf(at)).toBeUndefined()
    expect(placeTitle(at, false)).toBe('Discover')
    // In the library, still loading, or with no Discover to be under: as it was.
    expect(titleAt('/title/film/812001', true, true)).toBe('/title/film/812001')
    expect(titleAt('/title/film/812001', undefined, true)).toBe('/title/film/812001')
    expect(titleAt('/title/film/812020', false, false)).toBe('/title/film/812020')
    expect(titleAt('/films', false, true)).toBe('/films')
  })
})
