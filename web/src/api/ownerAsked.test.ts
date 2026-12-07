import { QueryClient } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { refreshShown } from './events'
import { fitKeys } from './fit'
import { markArtistAdded, musicKeys } from './music'

// Item 160 W-1, over its class (stability rule 8): "every refresh of a
// section's state leaves the owner's searches and lookups alone". Live
// updates went through stateOf, but the owner's own changes (monitoring an
// album, picking its edition, editing an artist, following a season,
// adding a film) still invalidated all of ['music'], ['series'] or
// ['films'], so an open album's search went to every indexer again, and an
// open lookup to MusicBrainz or TMDB. No source file may do that: a
// section's state is refreshed with stateOf(prefix).
const sources = import.meta.glob(['../**/*.ts', '../**/*.tsx', '!../**/*.test.ts', '!../**/*.test.tsx'], {
  query: '?raw',
  import: 'default',
  eager: true,
}) as Record<string, string>

const whole =
  /invalidateQueries\(\s*\{\s*queryKey:\s*(filmKeys\.all|seriesKeys\.all|musicKeys\.all|\[\s*'(films|series|music)'\s*\])\s*,?\s*\}\s*\)/g

describe("a section's refresh", () => {
  it('never re-runs a search or lookup the owner asked for', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(50)
    const found: string[] = []
    for (const [file, text] of Object.entries(sources)) {
      for (const m of text.matchAll(whole)) {
        const line = text.slice(0, m.index).split('\n').length
        found.push(`${file}:${line} ${m[0]}`)
      }
    }
    expect(found).toEqual([])
  })
})

describe('an artist just added', () => {
  // Leaving lookups alone mustn't leave them saying "Add as this" for an
  // artist now in the library: the add marks it in the lookups shown.
  it('reads as in the library in the lookups shown, without asking MusicBrainz again', () => {
    const qc = new QueryClient()
    const row = (mbid: string) => ({
      mbid,
      name: mbid,
      type: 'Group',
      country: '',
      begin: '',
      disambiguation: '',
      genres: [],
    })
    qc.setQueryData(musicKeys.lookup('northern'), [row('a1'), row('b2')])
    qc.setQueryData(musicKeys.lookup('arc'), [row('a1')])
    markArtistAdded(qc, 'a1', 42)
    for (const term of ['northern', 'arc']) {
      const hits = qc.getQueryData<Array<{ mbid: string; artistId?: number }>>(musicKeys.lookup(term))!
      expect(hits.find((h) => h.mbid === 'a1')?.artistId).toBe(42)
      expect(qc.getQueryState(musicKeys.lookup(term))?.isInvalidated).toBe(false)
    }
    expect(
      qc.getQueryData<Array<{ mbid: string; artistId?: number }>>(musicKeys.lookup('northern'))?.[1]
        ?.artistId,
    ).toBeUndefined()
  })
})

describe("the Replace dialog's search", () => {
  // A reconnect refreshes what is shown but the owner's own searches, and
  // the dialog's search wasn't keyed as one: with the dialog open, the
  // stream opening again sent it to every indexer again.
  it('is left alone when the live stream opens again', () => {
    const qc = new QueryClient()
    const searches = [
      fitKeys.replace({ kind: 'film', id: 1 }, true),
      fitKeys.replace({ kind: 'series', id: 2, episodeId: 3 }, false),
    ]
    for (const k of searches) qc.setQueryData(k, { decisions: [] })
    qc.setQueryData(['films', 'page', 1], { items: [] })
    refreshShown(qc)
    for (const k of searches) expect(qc.getQueryState(k)?.isInvalidated).toBe(false)
    expect(qc.getQueryState(['films', 'page', 1])?.isInvalidated).toBe(true)
  })
})
