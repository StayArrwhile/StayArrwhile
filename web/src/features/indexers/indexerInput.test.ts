import { describe, expect, it } from 'vitest'
import type { Indexer } from '@/api/indexers'
import { inputFrom } from './indexerInput'

const ix = {
  id: 4,
  name: 'Lantern',
  kind: 'torznab',
  url: 'https://lantern.example/',
  apiPath: '/api',
  auth: 'apikey',
  settings: {},
  categories: [2000],
  tvCategories: [5000],
  musicCategories: [3000],
  priority: 5,
  enabled: true,
  enableRss: true,
  enableSearch: true,
  minSeeders: 3,
  tags: [2],
  flaresolverr: true,
  searchTimeoutS: 90,
  queryLimit: 100,
  grabLimit: 10,
  resultLimit: 0,
  rssIntervalMin: 30,
} as unknown as Indexer

describe('inputFrom: what Edit starts from (137 W1-3)', () => {
  it("keeps the indexer's own search timeout, so Save doesn't reset it to 0", () => {
    expect(inputFrom(ix).searchTimeoutS).toBe(90)
  })
  it('keeps the music categories', () => {
    expect(inputFrom(ix).musicCategories).toEqual([3000])
  })
  it('sends 0 (the global timeout) for an indexer without one', () => {
    expect(inputFrom({ ...ix, searchTimeoutS: undefined }).searchTimeoutS).toBe(0)
  })
})
