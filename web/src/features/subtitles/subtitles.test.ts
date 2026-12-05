import { describe, expect, it } from 'vitest'
import { trackLabel, trackStatus, type SubtitleTrack } from '@/api/subtitles'
import { aboutTime, profileWords, subtitleSummary } from './words'

const track = (over: Partial<SubtitleTrack>): SubtitleTrack => ({
  id: 0,
  lang: 'en',
  langName: 'English',
  forced: false,
  hi: false,
  state: 'wanted',
  source: '',
  wanted: true,
  provider: '',
  score: 0,
  hashMatch: false,
  sync: 'none',
  offsetMs: 0,
  problem: '',
  release: '',
  path: '',
  detail: '',
  ...over,
})

describe('subtitle states', () => {
  it('never leaves a state to colour alone: symbol and word', () => {
    expect(trackStatus(track({ state: 'have' }))).toMatchObject({ symbol: '●', word: 'have', tone: 'ok' })
    expect(trackStatus(track({ state: 'wanted' }))).toMatchObject({ symbol: '○', word: 'wanted' })
    expect(trackStatus(track({ state: 'failed' }))).toMatchObject({
      symbol: '▲',
      word: 'failed',
      tone: 'warn',
    })
    expect(trackStatus(track({ state: 'searching' }))).toMatchObject({ symbol: '◐', word: 'searching' })
    expect(trackStatus(track({ state: 'none_needed', forced: true }))).toMatchObject({
      symbol: '●',
      word: 'none needed',
      tone: 'ok',
    })
  })

  it('labels forced and hearing-impaired variants', () => {
    expect(trackLabel(track({}))).toBe('en')
    expect(trackLabel(track({ lang: 'cy', forced: true }))).toBe('cy forced')
    expect(trackLabel(track({ hi: true }))).toBe('en HI')
  })

  it('counts a forced subtitle with nothing to find as none needed, not wanted (item 115)', () => {
    const files = [
      { tracks: [track({ forced: true, state: 'none_needed' })] },
      { tracks: [track({ forced: true })] },
    ]
    expect(subtitleSummary(files, 'English')).toBe('English · ● 0 have · ● 1 none needed · ○ 1 wanted')
  })

  it('summarises a series', () => {
    const files = [
      { tracks: [track({ state: 'have' }), track({ lang: 'cy', state: 'failed' })] },
      { tracks: [track({ state: 'wanted' }), track({ lang: 'fr', state: 'have', wanted: false })] },
    ]
    expect(subtitleSummary(files, 'English + Welsh')).toBe(
      'English + Welsh · ● 1 have · ○ 1 wanted · ▲ 1 failed',
    )
    expect(subtitleSummary([], 'English')).toBe('English · no files yet')
    expect(profileWords({ source: 'default', profile: { name: 'English' } })).toBe('English (the default)')
    expect(profileWords({ source: 'none' })).toBe('None wanted')
  })
})

describe('aboutTime (item 58: how long a subtitle sync is likely to take)', () => {
  it('says it in words', () => {
    expect(aboutTime(20)).toBe('under a minute')
    expect(aboutTime(500)).toBe('about 8 min')
    expect(aboutTime(3600)).toBe('about 1 h')
    expect(aboutTime(4800)).toBe('about 1 h 20 min')
  })
})
