import { describe, expect, it } from 'vitest'
import type { LibraryCard } from '@/api/library'
import { airsWord, cardBadge, cardHint, cardMeta, librarySentence } from './libraryWords'

const clock = { now: Date.UTC(2026, 10, 20, 10, 58), timeZone: 'Europe/London', clock24: true }

const card = (over: Partial<LibraryCard>): LibraryCard => ({
  kind: 'film',
  id: 1,
  tmdbId: 812003,
  title: 'Kestrel',
  href: '/films/1',
  posterPath: '',
  backdropPath: '',
  coverAlbumId: 0,
  year: 2024,
  tone: 'ok',
  badge: 'Here',
  meta: '',
  progress: -1,
  at: 0,
  atWord: '',
  playable: true,
  ...over,
})

describe('librarySentence', () => {
  it('opens Films with what is here and what is moving', () => {
    expect(librarySentence('film', { total: 416, wanted: 4, atSea: 1, upcoming: 2 })).toBe(
      "416 films. 4 are wanted, 1 is at sea and 2 aren't out yet.",
    )
    expect(librarySentence('film', { total: 1, wanted: 1, atSea: 0, upcoming: 0 })).toBe(
      '1 film. 1 is wanted.',
    )
    expect(librarySentence('film', { total: 10416, wanted: 0, atSea: 0, upcoming: 0 })).toBe(
      '10,416 films. Nothing is wanted or at sea.',
    )
    expect(librarySentence('film', {})).toBe('Nothing here yet.')
  })

  it('opens Series and Music the same way', () => {
    expect(librarySentence('series', { total: 88, episodes: 1204, wanted: 3, atSea: 1 })).toBe(
      '88 series, 1,204 episodes. 3 have episodes missing and 1 is at sea.',
    )
    expect(librarySentence('music', { total: 57, albums: 312, wanted: 1 })).toBe(
      '57 artists, 312 albums. 1 album is wanted.',
    )
    expect(librarySentence('music', { total: 1, albums: 1 })).toBe(
      '1 artist, 1 album. Nothing is wanted or at sea.',
    )
  })
})

describe('a card', () => {
  it('says it docked, and when, in the line under it: an event, not the badge (item 107)', () => {
    const c = card({ badge: '', meta: '4K Blu-ray remux', atWord: 'docked', at: clock.now - 2 * 3600_000 })
    expect(cardMeta(c, clock)).toBe('Docked 2 h ago · 4K Blu-ray remux')
    expect(cardBadge(c, clock)).toBeUndefined()
    const up = card({ badge: '', meta: '1080p web', atWord: 'upgraded', at: clock.now - 13 * 3600_000 })
    expect(cardMeta(up, clock)).toBe('Upgraded 13 h ago · 1080p web')
  })

  it('says when a wanted title was searched, or that it never was', () => {
    expect(cardMeta(card({ atWord: 'searched', at: clock.now - 6 * 3600_000 }), clock)).toBe(
      'searched 6 h ago',
    )
    expect(cardMeta(card({ atWord: 'searched', at: 0 }), clock)).toBe('not searched yet')
  })

  it('gives a next episode its air time as the badge', () => {
    const tonight = Date.UTC(2026, 10, 20, 21, 0)
    expect(airsWord(tonight, clock)).toBe('Today 21:00')
    expect(airsWord(tonight + 86_400_000, clock)).toBe('Sat 21:00')
    const c = card({
      kind: 'series',
      title: 'Undertow',
      badge: '',
      tone: 'idle',
      atWord: 'airs',
      at: tonight,
      meta: 'S2E5 · Low Water',
    })
    expect(cardBadge(c, clock)).toEqual({ tone: 'idle', text: 'Today 21:00' })
    expect(cardMeta(c, clock)).toBe('S2E5 · Low Water')
  })

  it('has no badge when the server says nothing', () => {
    expect(cardBadge(card({ badge: '' }), clock)).toBeUndefined()
  })

  it('adds its year and kind for a screen reader', () => {
    expect(cardHint(card({}))).toBe('2024 film')
    expect(cardHint(card({ kind: 'artist', year: 0 }))).toBe('artist')
  })
})
