import { describe, expect, it } from 'vitest'
import { joinPages } from './pages'

describe('joinPages (field notes item 121)', () => {
  it('keeps the first of a title that two pages both hold', () => {
    const pages = [
      {
        items: [
          { kind: 'film', tmdbId: 1, title: 'Bugonia' },
          { kind: 'film', tmdbId: 2, title: 'The Abyss' },
        ],
      },
      {
        items: [
          { kind: 'film', tmdbId: 3, title: 'Lilo & Stitch' },
          { kind: 'film', tmdbId: 1, title: 'Bugonia' },
        ],
      },
      {
        items: [
          { kind: 'series', tmdbId: 1, title: 'A series with the same id' },
          { kind: 'film', tmdbId: 2, title: 'The Abyss' },
        ],
      },
    ]
    expect(joinPages(pages).map((x) => `${x.kind}:${x.tmdbId}`)).toEqual([
      'film:1',
      'film:2',
      'film:3',
      'series:1',
    ])
  })
  it('is empty before the first page', () => {
    expect(joinPages(undefined)).toEqual([])
  })
})
