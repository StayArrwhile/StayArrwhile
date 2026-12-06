import { describe, expect, it } from 'vitest'
import {
  addAllWords,
  artistFacts,
  foundFacts,
  foundLede,
  foundMonitorChoices,
  matchName,
  matchTone,
} from './foundWords'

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

describe('Found on disk words for Add all', () => {
  it('says how many it adds and how many it leaves, for films and series', () => {
    expect(addAllWords('film', 12, 3)).toEqual({
      button: 'Add all sure matches (12)',
      title: 'Add 12 sure films?',
      body: "Each is added as its own Add would, and the files stay where they are. 3 others stay listed: their match isn't sure, so they wait for you.",
      go: 'Add 12 films',
    })
    expect(addAllWords('film', 1, 0).body).toBe(
      'It is added as its own Add would, and the files stay where they are.',
    )
    expect(addAllWords('tv', 2, 1)).toMatchObject({ title: 'Add 2 sure series?', go: 'Add 2 series' })
    expect(addAllWords('tv', 2, 1).body).toContain(
      "1 other stays listed: its match isn't sure, so it waits for you.",
    )
  })
  it('says music is looked up first, at MusicBrainz’s pace, and what it leaves', () => {
    const w = addAllWords('music', 98, 23)
    expect(w.button).toBe('Add all sure matches (98)')
    expect(w.go).toBe('Look up and add 98')
    expect(w.body).toContain(
      'looks these 98 artist folders up on MusicBrainz, one a second (about 5 minutes)',
    )
    expect(w.body).toContain("Any MusicBrainz can't settle stay listed with why.")
    expect(w.body).toContain('23 others stay listed as they are: album folders, Various Artists')
  })
})
