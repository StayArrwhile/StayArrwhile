import { describe, expect, it } from 'vitest'
import type { Schemas } from '@/api/client'
import type { AlbumCard, AlbumDetail } from '@/api/music'
import {
  albumBadge,
  albumFacts,
  albumMeta,
  albumSentence,
  albumStanding,
  albumYear,
  alsoBadge,
  artistChips,
  artistStanding,
  artistTab,
  artistTabs,
  followLine,
  followNote,
  outDay,
  parseAlbumHref,
  trackMatch,
  trackStanding,
  wantedFormat,
} from './artistWords'

// Fri 27 Nov 2026, noon UTC.
const now = Date.UTC(2026, 10, 27, 12)
const ctx = { timeZone: 'UTC', clock24: true }

function card(over: Partial<AlbumCard> = {}): AlbumCard {
  return {
    id: 31,
    mbid: 'mb-31',
    title: 'Glass Weather',
    year: 2022,
    releaseDate: '2022-03-04',
    releaseAt: Date.UTC(2022, 2, 4),
    type: 'album',
    secondary: [],
    monitored: true,
    state: 'ondisk',
    tag: '● FLAC 16/44',
    tone: 'ok',
    status: '8 tracks · 312 MB',
    format: 'FLAC 16/44',
    tracks: 8,
    trackFiles: 8,
    size: 312_000_000,
    durationMs: 2_280_000,
    cover: true,
    lastSearchAt: 0,
    ...over,
  }
}

function detail(over: Partial<AlbumDetail> = {}): AlbumDetail {
  return {
    ...card(),
    artistId: 7,
    artistName: 'The Northern Arc',
    meta: '2022 · 8 tracks · 38:00 · FLAC 16/44',
    headline: '● On disk · cutoff met',
    body: 'All 8 tracks imported and matched to MusicBrainz. Nothing to do.',
    primary: 'Search again',
    primaryAction: 'search',
    facts: [
      { k: 'released', v: '2022' },
      { k: 'files', v: '8 of 8' },
      { k: 'format', v: 'FLAC 16/44' },
      { k: 'size', v: '312.0 MB' },
      { k: 'edition', v: '2022 · GB · CD · 8 tracks' },
      { k: 'path', v: '/media/music/The Northern Arc/Glass Weather (2022)' },
    ],
    trackRows: [],
    releases: [],
    releaseLocked: false,
    ...over,
  }
}

function queued(over: Partial<Schemas['QueueItem']> = {}): Schemas['QueueItem'] {
  return {
    id: 5,
    itemKind: 'album',
    itemId: 31,
    title: 'The Northern Arc - Glass Weather (2022) [FLAC]',
    quality: 'FLAC',
    score: 40,
    indexer: 'Fake',
    client: 'qBittorrent',
    protocol: 'torrent',
    status: 'downloading',
    state: 'inflight',
    progress: 0.62,
    size: 300_000_000,
    sizeLeft: 114_000_000,
    etaS: 0,
    speedBps: 0,
    seeders: 4,
    error: '',
    grabbedAt: 0,
    updatedAt: 0,
    finishedAt: 0,
    ...over,
  }
}

describe('artist tabs', () => {
  it('gives owners Albums, then Releases and History after a hairline; the household none', () => {
    expect(artistTabs(true)).toEqual([
      { value: 'albums', label: 'Albums' },
      { value: 'releases', label: 'Releases', divide: true },
      { value: 'history', label: 'History' },
    ])
    expect(artistTabs(false)).toEqual([])
  })
  it('reads the tab from the address; a manual search is Releases', () => {
    expect(artistTab({}, true)).toBe('albums')
    expect(artistTab({ tab: 'history' }, true)).toBe('history')
    expect(artistTab({ manual: true }, true)).toBe('releases')
    expect(artistTab({ tab: 'nonsense' }, true)).toBe('albums')
    expect(artistTab({ tab: 'releases', manual: true }, false)).toBe('albums')
  })
})

describe('dates', () => {
  it('says the year only when it is not this one', () => {
    expect(outDay('2026-12-02', now)).toBe('2 Dec')
    expect(outDay('2027-02-03', now)).toBe('3 Feb 2027')
    expect(outDay('', now)).toBe('')
    expect(outDay('2026', now)).toBe('')
  })
  it('names a kind that is not an album', () => {
    expect(albumYear(card())).toBe('2022')
    expect(albumYear(card({ type: 'ep', year: 2016 }))).toBe('2016 · EP')
    expect(albumYear(card({ type: 'broadcast', year: 0 }))).toBe('release')
  })
})

describe('artist standing', () => {
  const base = {
    albumCount: 6,
    albumsOnDisk: 4,
    missingCount: 0,
    monitored: true,
    refreshing: false,
    albums: [] as Array<{ state: AlbumCard['state'] }>,
  }
  it('counts what is here, then what is at sea or wanted, never "missing"', () => {
    expect(artistStanding(base)).toEqual({ tone: 'ok', text: '4 of 6 albums here' })
    expect(artistStanding({ ...base, missingCount: 2 })).toEqual({
      tone: 'warn',
      text: '4 of 6 albums here · 2 wanted',
    })
    expect(artistStanding({ ...base, missingCount: 1, albums: [{ state: 'downloading' }] })).toEqual({
      tone: 'progress',
      text: '4 of 6 albums here · 1 at sea',
    })
    expect(artistStanding({ ...base, albumsOnDisk: 6 })).toEqual({ tone: 'ok', text: 'All 6 albums here' })
    expect(artistStanding({ ...base, albumCount: 1, albumsOnDisk: 1 })).toEqual({
      tone: 'ok',
      text: '1 of 1 album here',
    })
  })
  it('says when the artist is not followed', () => {
    expect(artistStanding({ ...base, monitored: false, albumsOnDisk: 0 })).toEqual({
      tone: 'idle',
      text: 'Not followed',
    })
    expect(artistStanding({ ...base, monitored: false }).text).toBe('4 of 6 albums here · not followed')
  })
  it('says what it is doing when there are no albums yet', () => {
    expect(artistStanding({ ...base, albumCount: 0, albumsOnDisk: 0, refreshing: true })).toEqual({
      tone: 'progress',
      text: 'Reading MusicBrainz',
    })
    expect(artistStanding({ ...base, albumCount: 0, albumsOnDisk: 0 }).text).toBe('No albums yet')
  })
})

describe('artist chips', () => {
  it('has the years, genres, what is held and the next release: four at most', () => {
    const chips = artistChips(
      {
        genres: ['indie rock', 'dream pop', 'shoegaze'],
        albums: [
          card({ year: 2016, size: 100_000_000, trackFiles: 10 }),
          card({ year: 2022, size: 200_000_000, trackFiles: 8 }),
          card({
            year: 2026,
            state: 'unreleased',
            releaseDate: '2026-12-02',
            releaseAt: 1,
            size: 0,
            trackFiles: 0,
          }),
        ],
      },
      now,
    )
    expect(chips).toEqual([
      '2016 to 2022',
      'Indie rock, dream pop',
      '300.0 MB in 18 tracks',
      'New album 2 Dec',
    ])
  })
  it('leaves out what it does not know', () => {
    expect(artistChips({ genres: [], albums: [card({ size: 0, trackFiles: 0 })] }, now)).toEqual(['2022'])
    expect(artistChips({ genres: [], albums: [] }, now)).toEqual([])
  })
})

describe('follow words', () => {
  it('never says monitored', () => {
    const a = { monitored: true, monitoredCount: 4, albumCount: 6, monitorNew: 'all' as const }
    expect(followLine(a)).toBe('4 of 6 followed. New releases are followed as they come.')
    expect(followLine({ ...a, monitorNew: 'none' })).toBe("4 of 6 followed. New releases aren't followed.")
    expect(followLine({ ...a, monitored: false })).toBe(
      "The artist isn't followed, so nothing is looked for.",
    )
    expect(followNote(card({ monitored: false, state: 'unmonitored' }), true)).toBe('Nothing is looked for.')
    expect(followNote(card({ state: 'unreleased' }), true)).toBe('Looked for on release day.')
    expect(followNote(card({ state: 'missing' }), true)).toBe('Looked for until it is here.')
    expect(followNote(card(), false)).toMatch(/^The artist isn't followed/)
    for (const s of [followLine(a), followNote(card(), true)]) expect(s).not.toMatch(/monitor/i)
  })
})

describe('album badges', () => {
  it('are sentence case, a tone and words; a followed album with no file is Wanted', () => {
    expect(albumBadge(card(), now)).toEqual({ tone: 'ok', text: 'Here' })
    expect(albumBadge(card({ state: 'missing' }), now)).toEqual({ tone: 'warn', text: 'Wanted' })
    expect(albumBadge(card({ state: 'cutoff' }), now)).toEqual({ tone: 'warn', text: 'Upgrade wanted' })
    expect(albumBadge(card({ state: 'partial' }), now)).toEqual({ tone: 'warn', text: 'Partly here' })
    expect(albumBadge(card({ state: 'unmonitored' }), now)).toEqual({ tone: 'idle', text: 'Not followed' })
    expect(albumBadge(card({ state: 'blocked' }), now)).toEqual({ tone: 'warn', text: 'Needs you' })
    expect(albumBadge(card({ state: 'unreleased', releaseDate: '2026-12-02' }), now)).toEqual({
      tone: 'idle',
      text: 'Out 2 Dec',
    })
    expect(albumBadge(card({ state: 'unreleased', releaseDate: '' }), now).text).toBe('Not out yet')
  })
  it('follows the live queue for a download, else the album’s own progress', () => {
    const a = card({ state: 'downloading', progress: 0.4 })
    expect(albumBadge(a, now)).toEqual({ tone: 'progress', text: 'At sea 40%' })
    expect(albumBadge(a, now, queued(), ctx)).toEqual({ tone: 'progress', symbol: '◐', text: 'At sea 62%' })
    expect(albumBadge(a, now, queued({ state: 'taxiing' }), ctx).text).toBe('Unloading')
  })
})

describe('album lines', () => {
  it('say the year, then what is here or when it was looked for', () => {
    expect(albumMeta(card(), now)).toBe('2022 · FLAC 16/44')
    expect(albumMeta(card({ state: 'partial', trackFiles: 5 }), now)).toBe('2022 · 5 of 8 tracks')
    expect(albumMeta(card({ state: 'missing', format: '', type: 'ep' }), now)).toBe(
      '2022 · EP · not searched yet',
    )
    expect(albumMeta(card({ state: 'missing', lastSearchAt: now - 5 * 60_000 }), now)).toBe(
      '2022 · searched 5 min ago',
    )
    expect(albumMeta(card({ state: 'unmonitored' }), now)).toBe('2022 · 8 tracks')
    expect(albumMeta(card({ state: 'downloading' }), now)).toBe('2022')
  })
  it('put the chosen album in the harbour’s words, the owner’s business left to the owner', () => {
    expect(albumStanding(card(), now)).toEqual({ tone: 'ok', text: 'Here · cutoff met' })
    expect(albumStanding(card(), now, false)).toEqual({ tone: 'ok', text: 'Here' })
    expect(albumStanding(card({ state: 'cutoff' }), now)).toEqual({
      tone: 'warn',
      text: 'Here · upgrade wanted',
    })
    expect(albumStanding(card({ state: 'cutoff' }), now, false)).toEqual({ tone: 'ok', text: 'Here' })
    expect(albumStanding(card({ state: 'missing' }), now)).toEqual({
      tone: 'warn',
      text: 'Wanted · not here yet',
    })
    expect(albumStanding(card({ state: 'partial', trackFiles: 3 }), now).text).toBe('3 of 8 tracks here')
    expect(albumStanding(card({ state: 'blocked' }), now, false).text).toBe('Delayed')
  })
  it('rewrite the server’s sentences that spoke of monitoring', () => {
    const wants = [{ k: 'format', v: 'wants FLAC 24bit' }]
    expect(wantedFormat({ facts: wants })).toBe('FLAC 24bit')
    expect(wantedFormat(detail())).toBe('')
    expect(albumSentence(detail({ state: 'unreleased', facts: wants }))).toBe(
      'It is looked for on release day and grabbed as soon as a FLAC 24bit release appears.',
    )
    expect(albumSentence(detail({ state: 'unreleased', monitored: false }))).toMatch(/isn't followed/)
    expect(albumSentence(detail({ state: 'unmonitored', monitored: false }))).toMatch(/Follow it to start/)
    expect(albumSentence(detail({ state: 'partial', trackFiles: 7 }))).toMatch(
      /^1 of 8 tracks isn't here yet/,
    )
    expect(albumSentence(detail())).toBe('All 8 tracks imported and matched to MusicBrainz. Nothing to do.')
    for (const state of ['unmonitored', 'unreleased', 'partial'] as const) {
      expect(albumSentence(detail({ state }))).not.toMatch(/monitor|missing/i)
    }
  })
  it('say what the film page says of a wanted album: the missing search is a schedule’s name', () => {
    expect(albumSentence(detail({ state: 'missing', body: 'Missing · wanted' }))).toBe(
      'Not looked for yet. The missing search looks for it on its schedule, or search now.',
    )
    expect(albumSentence(detail({ state: 'missing', lastSearchAt: now }))).toBe(
      'Nothing that fits has turned up yet. The search for wanted albums tries again on its schedule.',
    )
  })
})

describe('album facts', () => {
  it('are a list in words; the folder only for the owner, the edition only without its select', () => {
    expect(albumFacts(detail(), { owner: true, edition: false })).toEqual([
      { label: 'Released', value: '2022' },
      { label: 'Format', value: 'FLAC 16/44' },
      { label: 'Size', value: '312.0 MB' },
      { label: 'Folder', value: '/media/music/The Northern Arc/Glass Weather (2022)', mono: true },
    ])
    expect(albumFacts(detail(), { owner: false, edition: true }).map((f) => f.label)).toEqual([
      'Released',
      'Format',
      'Size',
      'Edition',
    ])
  })
  it('say what is looked for instead of a format, and leave out the blanks', () => {
    const a = detail({
      state: 'missing',
      trackFiles: 0,
      facts: [
        { k: 'released', v: '0' },
        { k: 'format', v: 'wants FLAC 24bit' },
        { k: 'size', v: '—' },
        { k: 'edition', v: '—' },
        { k: 'path', v: '/media/music/x' },
      ],
    })
    expect(albumFacts(a, { owner: true, edition: true })).toEqual([
      { label: 'Looking for', value: 'FLAC 24bit' },
      { label: 'Folder', value: '/media/music/x', mono: true },
    ])
    expect(
      albumFacts({ ...a, monitored: false }, { owner: true, edition: true }).map((f) => f.label),
    ).toEqual(['Folder'])
    expect(albumFacts(a, { owner: false, edition: true })).toEqual([])
  })
})

describe('tracks', () => {
  it('read as an episode’s row does', () => {
    expect(trackStanding({ state: 'ondisk' })).toEqual({ tone: 'ok', text: 'Here' })
    expect(trackStanding({ state: 'missing' })).toEqual({ tone: 'warn', text: 'Wanted' })
    expect(trackStanding({ state: 'cutoff' })).toEqual({ tone: 'warn', text: 'Upgrade wanted' })
    expect(trackStanding({ state: 'unreleased' })).toEqual({ tone: 'idle', text: 'Not out yet' })
    expect(trackStanding({ state: 'downloading' })).toEqual({ tone: 'progress', text: 'At sea' })
    expect(trackStanding({ state: 'unmonitored' })).toEqual({ tone: 'idle', text: 'Not followed' })
  })
  it('say how many matched on import', () => {
    expect(trackMatch({ tracks: 11, of: 11, confidence: 96 })).toBe('11 of 11 tracks matched')
    expect(trackMatch({})).toBe('')
  })
})

describe('also in music', () => {
  const rail = (over: Partial<Schemas['RailCard']> = {}): Schemas['RailCard'] => ({
    kind: 'album',
    id: 31,
    title: 'Glass Weather',
    posterPath: '',
    tag: '◐ 40%',
    tone: 'teal',
    status: 'FLAC · eta 00:12 · qBittorrent',
    href: '/music/7?album=31',
    progress: 0.4,
    ...over,
  })
  it('reads an album’s address', () => {
    expect(parseAlbumHref('/music/7?album=31')).toEqual({ artistId: 7, albumId: 31 })
    expect(parseAlbumHref('/title/film/812001')).toBeNull()
  })
  it('puts the overview’s capital tags in the harbour’s words', () => {
    expect(alsoBadge(rail(), true, undefined, ctx)).toEqual({ tone: 'ok', text: 'Here' })
    expect(alsoBadge(rail(), false, undefined, ctx)).toEqual({ tone: 'progress', text: 'At sea 40%' })
    expect(alsoBadge(rail({ tag: '… QUEUED' }), false, undefined, ctx)).toEqual({
      tone: 'idle',
      text: 'Waiting',
    })
    expect(alsoBadge(rail({ tag: '✕ NEEDS YOU' }), false, undefined, ctx)).toEqual({
      tone: 'warn',
      text: 'Delayed',
    })
    expect(alsoBadge(rail({ tag: '◐ PAUSED' }), false, undefined, ctx).text).toBe('At sea · paused')
    expect(alsoBadge(rail(), false, queued(), ctx).text).toBe('At sea 62%')
  })
})
