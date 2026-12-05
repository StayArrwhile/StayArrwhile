import { describe, expect, it } from 'vitest'
import vocabulary from '@testdata/badge-words.json'
import { stateBadge } from '@/features/discover/words'
import { stateInfo } from '@/features/films/filmStatus'
import { episodeState, seriesState } from '@/features/series/seriesStatus'
import { atSeaWord, badgeWord, outWord } from './badgeWords'

const patterns = vocabulary.badges.map((b) => new RegExp(b.pattern))
const fromVocabulary = (word: string) => patterns.some((p) => p.test(word))

// Item 107: every poster says where a title stands in the same words.
describe('the poster badge vocabulary', () => {
  it('holds every word it names', () => {
    for (const w of Object.values(badgeWord)) expect(fromVocabulary(w), w).toBe(true)
    for (const w of [atSeaWord(0), atSeaWord(0.62), outWord(Date.UTC(2027, 1, 3)), outWord(0)]) {
      expect(fromVocabulary(w), w).toBe(true)
    }
  })

  it("is the films' and series' state words, filters and tables included", () => {
    const labels = [
      ...Object.values(stateInfo).map((s) => s.label),
      ...Object.values(seriesState).map((s) => s.label),
    ]
    for (const l of labels) expect(fromVocabulary(l), l).toBe(true)
    expect(episodeState.ondisk.label).toBe('Here')
    expect(episodeState.unmonitored.label).toBe('Not followed')
  })

  it("is Discover's badges", () => {
    const today = '2026-12-02'
    const states = ['available', 'downloading', 'requested', 'coming', 'missing'] as const
    for (const state of states) {
      for (const date of ['', '2027-02-03']) {
        const b = stateBadge({ state, progress: 0.4, date, request: null }, today)
        expect(fromVocabulary(b.text), b.text).toBe(true)
      }
    }
  })

  it('never says an event (Docked, Upgraded) or the old words', () => {
    for (const w of ['Docked', 'Upgraded', 'In library', 'On disk', 'Unmonitored', 'New', 'Ready']) {
      expect(fromVocabulary(w), w).toBe(false)
    }
  })
})
