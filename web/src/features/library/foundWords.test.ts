import { describe, expect, it } from 'vitest'
import { artistFacts, foundFacts, foundLede, foundMonitorChoices, matchName, matchTone } from './foundWords'

describe('Found on disk words (item 97)', () => {
  it('says how sure a match is with a symbol word, never colour alone', () => {
    expect(matchTone({ matchTmdbId: 812001, confidence: 95 })).toEqual({ tone: 'ok', words: 'Sure match' })
    expect(matchTone({ matchTmdbId: 812001, confidence: 75 })).toEqual({
      tone: 'warn',
      words: 'Likely match',
    })
    expect(matchTone({ matchTmdbId: 812001, confidence: 30 }).words).toBe('Unsure match')
    expect(matchTone({ matchTmdbId: 0, confidence: 0 }).words).toBe('No match yet')
  })
  it('opens the page with how things stand', () => {
    expect(foundLede({ mode: 'ask', newCount: 2 })).toBe(
      '2 titles are in your root folders but not in the library.',
    )
    expect(foundLede({ mode: 'ask', newCount: 1 })).toBe(
      '1 title is in your root folders but not in the library.',
    )
    expect(foundLede({ mode: 'ask', newCount: 0 })).toContain('Nothing new')
    expect(foundLede({ mode: 'off', newCount: 3 })).toContain('Looking for them is off')
  })
  it('lists what a folder or file holds', () => {
    const b = (n: number) => `${n} B`
    expect(foundFacts({ quality: 'WEBDL-2160p', size: 10, files: 1, loose: true, kind: 'film' }, b)).toBe(
      '4K web · 10 B · loose in the root folder',
    )
    expect(foundFacts({ quality: '', size: 10, files: 12, loose: false, kind: 'music' }, b)).toBe(
      '10 B · 12 tracks',
    )
    expect(matchName({ matchTitle: 'Northlight', matchYear: 2024 })).toBe('Northlight (2024)')
  })
})

describe('Found on disk words for music (item 105)', () => {
  it('says an artist folder is matched by its name, not by a TMDB suggestion', () => {
    expect(matchTone({ kind: 'music', matchTmdbId: 0, confidence: 0 })).toEqual({
      tone: 'idle',
      words: 'Matched by name when added',
    })
  })
  it('follows the albums on disk unless told otherwise', () => {
    expect(foundMonitorChoices[0]).toEqual({ value: 'existing', label: 'The albums on disk' })
    expect(foundMonitorChoices.map((c) => c.value)).toEqual(['existing', 'all', 'none'])
  })
  it('tells same-named artists apart', () => {
    expect(
      artistFacts({ type: 'Group', country: 'GB', begin: '1998-04', disambiguation: 'Bristol band' }),
    ).toBe('Group · GB · since 1998 · Bristol band')
    expect(artistFacts({ type: '', country: '', begin: '', disambiguation: '' })).toBe('')
  })
})
