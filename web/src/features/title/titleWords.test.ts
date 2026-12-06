import { describe, expect, it } from 'vitest'
import type { FilmDetail } from '@/api/films'
import type { Episode, SeriesDetail } from '@/api/series'
import type { FileCopy, TitleDetail } from '@/api/titles'
import { addSummary, addVerb, seasonRows } from '@/features/add/addWords'
import { baseTab, parseTitlePath, tabOf, tabsFor, titlePath } from './titlePaths'
import {
  airsIn,
  copyChips,
  copyFacts,
  copySource,
  copyVerdict,
  episodeDay,
  episodeStanding,
  heroStanding,
  isFullCopy,
  longDate,
  metaFacts,
  openingSeason,
  seasonCard,
  seasonOrder,
  seasonSummary,
  shortEpisode,
  stamp,
} from './titleWords'

// Friday 20 November 2026, 10:58 in London (the fixtures' now).
const clock = { now: Date.UTC(2026, 10, 20, 10, 58), timeZone: 'Europe/London', clock24: true }

const title = (over: Partial<TitleDetail>): TitleDetail =>
  ({
    kind: 'film',
    tmdbId: 812001,
    title: 'Northlight',
    year: 2024,
    state: 'missing',
    progress: 0,
    action: 'ask',
    request: null,
    date: '2024-03-01',
    rating: 7.4,
    runtime: 112,
    certification: '12A',
    genres: ['Drama', 'Mystery', 'History'],
    status: 'Released',
    network: 'Harbour Pictures',
    lastAired: '',
    seasons: [],
    ...over,
  }) as TitleDetail

const copy = (over: Partial<FileCopy>): FileCopy => ({
  fileId: 1,
  quality: 'Remux-2160p',
  source: 'Blu-ray remux',
  resolution: '2160p',
  videoCodec: 'HEVC',
  hdr: ['Dolby Vision', 'HDR10'],
  audio: 'TrueHD 7.1 Atmos',
  audioTracks: [],
  languages: ['English'],
  subtitles: [
    { language: 'English', forced: false, hi: false, format: 'SRT', where: 'sidecar' },
    { language: 'English', forced: true, hi: false, format: 'PGS', where: 'embedded' },
    { language: 'French', forced: true, hi: false, format: 'PGS', where: 'embedded' },
  ],
  size: 58.2 * 1024 ** 3,
  runtimeS: 6720,
  releaseGroup: 'LANTERN',
  score: 100,
  cutoffMet: true,
  fileName: 'Northlight (2024) [Remux-2160p].mkv',
  folder: '/media/films/Northlight (2024)',
  importedAt: Date.UTC(2026, 10, 20, 10, 58),
  importedFrom: 'Harbour',
  factsFrom: 'file',
  probedAt: 1,
  probeError: '',
  ...over,
})

describe('a title’s hero', () => {
  it('lists the facts that exist, and a series’ years', () => {
    expect(metaFacts(title({}))).toEqual(['2024', '12A', '1 h 52 min', 'Drama, Mystery', '★ 7.4'])
    expect(metaFacts(title({ certification: '', rating: 0, runtime: 0, genres: [] }))).toEqual(['2024'])
    const running = title({ kind: 'series', year: 2025, status: 'Returning Series', network: 'Harbour One' })
    expect(metaFacts(running)[0]).toBe('2025 to now')
    expect(metaFacts(running).at(-1)).toBe('Harbour One')
    expect(
      metaFacts(title({ kind: 'series', year: 2019, status: 'Ended', lastAired: '2023-05-01' }))[0],
    ).toBe('2019 to 2023')
    expect(
      metaFacts(title({ kind: 'series', year: 2019, status: 'Ended', lastAired: '2019-12-01' }))[0],
    ).toBe('2019')
  })

  it('says where it stands in the harbour’s words', () => {
    const today = '2026-11-20'
    expect(heroStanding(title({}), today)).toEqual({ tone: 'idle', text: 'Not here' })
    expect(heroStanding(title({ date: '2026-11-26' }), today)).toEqual({ tone: 'idle', text: 'Out 26 Nov' })
    expect(heroStanding(title({ state: 'available' }), today)).toEqual({
      tone: 'ok',
      text: 'In your library',
    })
    expect(heroStanding(title({ state: 'downloading', progress: 0.62 }), today).text).toBe('At sea · 62%')
    expect(heroStanding(title({ state: 'coming' }), today).text).toBe('Wanted · not here yet')
    expect(
      heroStanding(title({ state: 'requested', request: { status: 'pending' } as never }), today),
    ).toEqual({
      tone: 'idle',
      text: 'Asked · waiting for a yes',
    })
    // The library's own detail says more.
    const film = (over: Partial<FilmDetail>) => ({
      film: { state: 'ondisk', cutoffMet: true, ...over } as FilmDetail,
    })
    expect(heroStanding(title({ state: 'available' }), today, film({})).text).toBe(
      'In your library · cutoff met',
    )
    expect(heroStanding(title({ state: 'coming' }), today, film({ state: 'wanted' }))).toEqual({
      tone: 'warn',
      text: 'Wanted · not here yet',
    })
    const series = (over: Partial<SeriesDetail>) => ({
      series: {
        status: 'continuing',
        monitored: true,
        onDisk: 9,
        missing: 0,
        queue: [],
        ...over,
      } as SeriesDetail,
    })
    const show = title({ kind: 'series', state: 'available' })
    expect(heroStanding(show, today, series({}))).toEqual({ tone: 'progress', text: 'Airing' })
    expect(heroStanding(show, today, series({ missing: 2 })).text).toBe('Airing · 2 wanted')
    // The household hears where it is, not what the owner is doing about it.
    expect(heroStanding(show, today, series({ missing: 2 }), false)).toEqual({
      tone: 'ok',
      text: 'Airing · in your library',
    })
    expect(
      heroStanding(
        title({ state: 'available' }),
        today,
        film({ cutoffMet: false, file: {} as never }),
        false,
      ),
    ).toEqual({ tone: 'ok', text: 'In your library' })
    // With no file of it the household gets Discover's words.
    expect(heroStanding(title({ state: 'coming' }), today, film({ state: 'wanted' }), false).text).toBe(
      'Wanted · not here yet',
    )
    expect(heroStanding(show, today, series({ status: 'ended' }))).toEqual({
      tone: 'ok',
      text: 'Ended · in your library',
    })
    expect(heroStanding(show, today, series({ monitored: false, onDisk: 0 })).text).toBe(
      'Airing · not followed',
    )
  })
})

describe('your copy', () => {
  it('lists what the file is, once each, with subtitles as statuses', () => {
    expect(
      copyChips(copy({}), ['Welsh', 'English']).map((c) => (c.tone ? `${c.tone}:` : '') + c.text),
    ).toEqual([
      '2160p',
      'Blu-ray remux',
      'HEVC',
      'Dolby Vision',
      'HDR10',
      'TrueHD 7.1 Atmos',
      'English',
      'ok:English subtitles',
      'ok:French subtitles (forced only)',
      'warn:Welsh subtitles wanted',
    ])
    // What isn't known is left out, never guessed.
    expect(
      copyChips(copy({ resolution: '', videoCodec: '', hdr: [], audio: '', languages: [], subtitles: [] })),
    ).toEqual([{ text: 'Blu-ray remux', tone: undefined }])
  })

  it('says when the release name says the picture was upscaled or its frames made up', () => {
    expect(
      copyChips(copy({ upscaled: true, interpolated: true, source: 'WEB-DL' }))
        .slice(0, 4)
        .map((c) => (c.tone ? `${c.tone}:` : '') + c.text),
    ).toEqual([
      '2160p',
      'warn:Upscaled from a lower resolution',
      'warn:Interpolated to a higher frame rate',
      'WEB-DL',
    ])
    expect(copyChips(copy({})).some((c) => c.tone === 'warn' && c.text.startsWith('Upscaled'))).toBe(false)
  })

  it('the household gets the watching facts; owners also the file, the folder and where it came from', () => {
    const full = copyFacts(copy({}), clock)
    expect(full.map((f) => f.label)).toEqual([
      'Size',
      'Length',
      'Release group',
      'Imported',
      'File',
      'Folder',
    ])
    expect(full.find((f) => f.label === 'Imported')?.value).toBe('Fri 20 Nov, 10:58 · from Harbour')
    expect(full.find((f) => f.label === 'Folder')).toMatchObject({ mono: true, wide: true, copy: true })
    const redacted = copy({
      fileName: '',
      folder: '',
      releaseGroup: '',
      importedFrom: '',
      importedAt: 0,
      score: 0,
    })
    expect(isFullCopy(redacted)).toBe(false)
    expect(copyFacts(redacted, clock).map((f) => f.label)).toEqual(['Size', 'Length'])
  })

  it('says where the facts are from when the file itself hasn’t been read', () => {
    expect(copySource(copy({}))).toBeUndefined()
    expect(copySource(copy({ factsFrom: 'name' }))?.text).toMatch(/^From the release name\./)
    expect(copySource(copy({ factsFrom: 'name', probeError: 'it is not a video' }))).toEqual({
      tone: 'warn',
      text: "The file couldn't be read (it is not a video), so these are from the release name.",
    })
    expect(copySource(copy({ factsFrom: 'import', importedFrom: 'Radarr' }))?.text).toMatch(
      /^As Radarr read it\./,
    )
    // The household isn't told which app (the server leaves it out): no line at all.
    expect(copySource(copy({ factsFrom: 'import', importedFrom: '' }))).toBeUndefined()
  })

  it('gives the verdict in words', () => {
    expect(copyVerdict(copy({}), 'Remux-2160p').verdict).toEqual({ tone: 'ok', text: 'Cutoff met' })
    expect(copyVerdict(copy({ cutoffMet: false, quality: 'Bluray-1080p' }), 'Remux-2160p')).toEqual({
      verdict: { tone: 'warn', text: 'Below the cutoff' },
      note: 'Still looking for Remux-2160p.',
    })
    // The right quality, the wrong score: it never names what the copy already has.
    expect(copyVerdict(copy({ cutoffMet: false, quality: 'Bluray-1080p' }), 'Bluray-1080p').note).toBe(
      'Still looking for a better-scoring Bluray-1080p.',
    )
    expect(copyVerdict(copy({ cutoffMet: false }), undefined).note).toBe('Still looking for a better copy.')
  })

  it('a date in another year says which', () => {
    expect(stamp(Date.UTC(2026, 10, 18, 9, 5), clock)).toBe('Wed 18 Nov, 09:05')
    expect(stamp(Date.UTC(2025, 0, 1, 20, 0), clock)).toBe('Wed 1 Jan 2025, 20:00')
    expect(stamp(0, clock)).toBe('')
  })
})

const season = (number: number, o: Partial<SeriesDetail['seasons'][number]> = {}) => ({
  number,
  monitored: true,
  episodes: 8,
  onDisk: 8,
  missing: 0,
  unaired: 0,
  sizeOnDisk: 1,
  cutoffMet: true,
  ...o,
})

describe('seasons and episodes', () => {
  it('puts Specials last and opens on the newest season with something in it', () => {
    const seasons = [
      season(0, { onDisk: 0, episodes: 3 }),
      season(1),
      season(2, { onDisk: 3, unaired: 4, missing: 1 }),
    ]
    expect(seasonOrder(seasons).map((s) => s.number)).toEqual([1, 2, 0])
    expect(openingSeason(seasons)).toBe(2)
    // A season that hasn't started isn't where to open.
    expect(openingSeason([...seasons, season(3, { onDisk: 0, unaired: 8 })])).toBe(2)
    expect(openingSeason([season(0, { episodes: 2 })])).toBe(0)
  })

  it('a season card counts in words and says where it stands', () => {
    expect(seasonCard(season(1))).toMatchObject({
      name: 'Season 1',
      count: '8 of 8',
      state: 'complete',
      tone: 'ok',
    })
    expect(seasonCard(season(2, { onDisk: 3, unaired: 5 }))).toMatchObject({
      count: '3 of 8',
      state: 'airing',
      tone: 'progress',
      progress: 0.375,
    })
    expect(seasonCard(season(2, { onDisk: 3, missing: 2, unaired: 3 })).state).toBe('2 wanted')
    expect(seasonCard(season(2, { onDisk: 3, missing: 1 }), 1).state).toBe('1 at sea')
    expect(seasonCard(season(0, { onDisk: 0, episodes: 2, monitored: false }))).toMatchObject({
      name: 'Specials',
      state: 'not followed',
      tone: 'idle',
    })
  })

  const ep = (o: Partial<Episode>) => ({ state: 'ondisk', airDateUtc: 0, runtime: 52, ...o }) as Episode
  it('an episode’s status is a harbour word', () => {
    expect(episodeStanding(ep({}), clock)).toEqual({ tone: 'ok', text: 'Here' })
    expect(episodeStanding(ep({ state: 'wanted' }), clock)).toEqual({ tone: 'warn', text: 'Wanted' })
    expect(episodeStanding(ep({ state: 'unmonitored' }), clock).text).toBe('Not followed')
    expect(
      episodeStanding(
        ep({ state: 'downloading', download: { status: 'downloading', progress: 0.62 } as never }),
        clock,
      ).text,
    ).toBe('At sea 62%')
    expect(
      episodeStanding(
        ep({ state: 'downloading', download: { status: 'importing', progress: 1 } as never }),
        clock,
      ).text,
    ).toBe('Unloading')
    const tonight = Date.UTC(2026, 10, 20, 21, 0)
    expect(episodeStanding(ep({ state: 'armed', airDateUtc: tonight }), clock).text).toBe('Airs tonight')
    expect(airsIn(Date.UTC(2026, 10, 21, 21, 0), clock)).toBe('Airs tomorrow')
    expect(airsIn(Date.UTC(2026, 10, 27, 21, 0), clock)).toBe('In 7 days')
    expect(airsIn(0, clock)).toBe('No date yet')
  })

  it('says when it airs', () => {
    expect(episodeDay({ airDateUtc: Date.UTC(2026, 10, 20, 21, 0) }, clock)).toBe('Tonight at 21:00')
    expect(episodeDay({ airDateUtc: Date.UTC(2026, 10, 20, 13, 0) }, clock)).toBe('Today at 13:00')
    expect(episodeDay({ airDateUtc: Date.UTC(2026, 9, 23, 20, 0) }, clock)).toBe('23 October')
    expect(episodeDay({ airDateUtc: Date.UTC(2026, 10, 27, 21, 0) }, clock)).toBe('Friday 27 November')
    expect(episodeDay({ airDateUtc: Date.UTC(2025, 10, 7, 21, 0) }, clock)).toBe('7 November 2025')
    expect(episodeDay({ airDateUtc: 0 }, clock)).toBe('No date yet')
  })

  it('sums a season up', () => {
    const eps = [
      ep({}),
      ep({}),
      ep({ state: 'downloading' }),
      ep({ state: 'unaired' }),
      ep({ state: 'armed' }),
    ]
    expect(seasonSummary(eps)).toBe('2 here · 1 at sea · 2 to come')
    expect(shortEpisode('S02E05')).toBe('S2E5')
    expect(longDate('2024-01-12')).toBe('12 January 2024')
    expect(longDate('')).toBe('')
  })
})

describe('a title’s address and tabs', () => {
  it('has one address, with a tab after it', () => {
    expect(titlePath('film', 812001)).toBe('/title/film/812001')
    expect(titlePath('film', 812001, 'overview')).toBe('/title/film/812001')
    expect(titlePath('series', 91001, 'cast')).toBe('/title/series/91001/cast')
    expect(parseTitlePath('/title/series/91001/releases')).toEqual({ kind: 'series', tmdbId: 91001 })
    expect(parseTitlePath('/discover/title/film/812001')).toEqual({ kind: 'film', tmdbId: 812001 })
    expect(parseTitlePath('/films/12')).toBeNull()
  })

  it('the household gets no tools, and a film no tab bar at all', () => {
    expect(tabsFor('film', false, true)).toEqual([])
    expect(tabsFor('film', true, false)).toEqual([])
    expect(tabsFor('film', true, true).map((t) => t.label)).toEqual([
      'Overview',
      'Releases',
      'Subtitles',
      'History',
    ])
    expect(tabsFor('series', false, true).map((t) => t.label)).toEqual(['Episodes', 'Cast and details'])
    const owner = tabsFor('series', true, true)
    expect(owner.map((t) => t.value)).toEqual(['episodes', 'cast', 'releases', 'subtitles', 'history'])
    // One hairline, before the first tool.
    expect(owner.filter((t) => t.divide).map((t) => t.value)).toEqual(['releases'])
    expect(baseTab('series')).toBe('episodes')
    expect(tabOf('film', 'episodes')).toBe('overview')
    expect(tabOf('series', 'history')).toBe('history')
    expect(tabOf('film', undefined)).toBe('overview')
  })
})

describe('Add with…', () => {
  const t = {
    seasons: [
      {
        number: 1,
        name: 'Season 1',
        episodes: 10,
        airDate: '2025-09-21',
        onDisk: 10,
        followed: true,
        requested: false,
      },
      {
        number: 2,
        name: 'Season 2',
        episodes: 9,
        airDate: '2026-09-27',
        onDisk: 0,
        followed: false,
        requested: false,
      },
      { number: 3, name: '', episodes: 1, airDate: '', onDisk: 0, followed: false, requested: true },
    ],
  }
  it('locks the seasons that are here, followed or asked for', () => {
    const rows = seasonRows(t)
    expect(rows.map((r) => [r.name, r.state, r.locked])).toEqual([
      ['Season 1', 'Here', true],
      ['Season 2', 'Not here', false],
      ['Season 3', 'Asked', true],
    ])
    expect(rows[1]!.line).toBe('9 episodes · from 27 Sept 2026')
    expect(rows[2]!.line).toBe('1 episode')
  })

  it('names the button after what it will do', () => {
    const rows = seasonRows(t)
    const o = { series: true, rows, picked: [2], whole: false }
    expect(addVerb('Add', o)).toBe('Add season 2')
    expect(addVerb('Ask', o)).toBe('Ask for season 2')
    expect(addVerb('Add', { ...o, picked: [2, 3] })).toBe('Add 2 seasons')
    expect(addVerb('Add', { ...o, whole: true })).toBe('Add')
    expect(addVerb('Add', { ...o, who: 'Mia' })).toBe('Add season 2 for Mia')
    // A title the library already lists is followed, not added.
    expect(addVerb('Follow', o)).toBe('Follow season 2')
    expect(addVerb('Follow', { ...o, whole: true })).toBe('Follow')
    expect(addVerb('Add', { series: false, rows: [], picked: [], whole: true, who: 'Mia' })).toBe(
      'Add for Mia',
    )
  })

  it('says what will happen', () => {
    const rows = seasonRows(t)
    const o = { series: true, rows, picked: [2], future: true, followed: true, looking: true }
    expect(addSummary(o)).toBe('9 episodes will be added, and new seasons followed.')
    expect(addSummary({ ...o, follow: true })).toBe('9 episodes will be followed, and new seasons followed.')
    // Asking adds nothing until someone says yes.
    expect(addSummary({ ...o, future: false, asking: true })).toBe(
      'You’re asking for 9 episodes. The owner or an admin says yes or no.',
    )
    expect(
      addSummary({
        series: false,
        rows: [],
        picked: [],
        future: false,
        followed: true,
        looking: true,
        asking: true,
      }),
    ).toBe('The owner or an admin says yes or no.')
    expect(addSummary({ ...o, future: false, looking: false })).toBe(
      '9 episodes will be added. No search starts now.',
    )
    expect(addSummary({ ...o, picked: [], futureOnly: true })).toBe(
      'Only episodes that haven’t aired yet will be followed.',
    )
    expect(
      addSummary({ series: false, rows: [], picked: [], future: false, followed: false, looking: false }),
    ).toBe('It will be listed but not looked for.')
    expect(
      addSummary({ series: false, rows: [], picked: [], future: false, followed: true, looking: true }),
    ).toBe('')
  })
})
