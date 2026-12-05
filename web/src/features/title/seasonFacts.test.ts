import { describe, expect, it } from 'vitest'
import type { Episode } from '@/api/series'
import type { FileCopy } from '@/api/titles'
import { seasonFacts, subtitleWords } from './seasonFacts'

const langs = Array.from({ length: 27 }, (_, i) => `Language ${String(i + 1).padStart(2, '0')}`)

const copy = (over: Partial<FileCopy> = {}): FileCopy => ({
  fileId: 1,
  quality: 'WEBDL-1080p',
  source: 'WEB-DL',
  resolution: '1080p',
  videoCodec: 'H.264',
  hdr: [],
  audio: 'DD+ 5.1',
  audioTracks: [],
  languages: ['English'],
  subtitles: langs.map((language) => ({
    language,
    forced: false,
    hi: false,
    format: 'SRT',
    where: 'embedded' as const,
  })),
  size: 1,
  runtimeS: 3540,
  releaseGroup: 'NTb',
  score: 0,
  cutoffMet: true,
  fileName: 'x.mkv',
  folder: '/tv/x',
  importedAt: 0,
  importedFrom: '',
  factsFrom: 'file',
  probedAt: 1,
  probeError: '',
  ...over,
})

const ep = (id: number, file?: { quality: string; copy?: Partial<FileCopy> | null }): Episode => ({
  id,
  seriesId: 1,
  seasonNumber: 1,
  episodeNumber: id,
  absoluteNumber: 0,
  title: `Episode ${id}`,
  overview: '',
  airDate: '2026-11-12',
  airDateUtc: 1,
  runtime: 59,
  finale: '',
  monitored: true,
  state: file ? 'ondisk' : 'wanted',
  label: `S01E0${id}`,
  ...(file
    ? {
        file: { id, path: '', size: 1, quality: file.quality, score: 0, cutoffMet: true },
        copy: file.copy === null ? null : copy({ quality: file.quality, ...file.copy }),
      }
    : {}),
})

describe('seasonFacts (item 103)', () => {
  it('says what the whole season shares once, and no row repeats it', () => {
    const eps = Array.from({ length: 8 }, (_, i) => ep(i + 1, { quality: 'WEBDL-1080p' }))
    const f = seasonFacts(eps)
    expect(f.lead).toBe('All 8 episodes')
    expect(f.facts).toEqual(['1080p web', 'H.264', 'DD+ 5.1', 'subtitles in 27 languages'])
    expect(f.languages).toHaveLength(27)
    expect(f.differs.size).toBe(0)
  })

  it('a row says only what differs from the rest', () => {
    const eps = [
      ...Array.from({ length: 7 }, (_, i) => ep(i + 1, { quality: 'WEBDL-1080p' })),
      ep(8, { quality: 'WEBDL-720p', copy: { resolution: '720p' } }),
    ]
    const f = seasonFacts(eps)
    expect(f.lead).toBe('Most episodes here')
    expect(f.facts[0]).toBe('1080p web')
    expect([...f.differs]).toEqual([[8, '720p web']])
  })

  it('counts only the episodes that are here, and an unread file adds no difference', () => {
    const eps = [ep(1, { quality: 'WEBDL-1080p' }), ep(2, { quality: 'WEBDL-1080p', copy: null }), ep(3)]
    const f = seasonFacts(eps)
    expect(f.lead).toBe('The 2 episodes here')
    expect(f.differs.size).toBe(0)
  })

  it('says nothing for a season with no files', () => {
    expect(seasonFacts([ep(1), ep(2)]).facts).toEqual([])
  })

  it('subtitles are a count', () => {
    expect(subtitleWords([])).toBe('no subtitles')
    expect(subtitleWords(['English'])).toBe('English subtitles')
    expect(subtitleWords(['English', 'Welsh'])).toBe('subtitles in 2 languages')
  })
})
