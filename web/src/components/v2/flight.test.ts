import table from '@testdata/flight/cases.json'
import type { Schemas } from '@/api/client'
import { type Flight, flightOfQueue, flightWords, harbour, leftWords } from './flight'

type Case = {
  name: string
  item: Schemas['QueueItem']
  title: { title: string; poster: string; href: string; tmdbId: number }
  flight: Record<string, unknown>
}

const ctx = { timeZone: 'UTC', clock24: true }

// The live queue's flights are the harbour board's: one table, read by this
// test and by internal/api/flight_test.go (v0.3.3).
describe('flightOfQueue agrees with the server', () => {
  for (const c of (table as { cases: Case[] }).cases) {
    it(c.name, () => {
      const q: Schemas['QueueItem'] = {
        ...c.item,
        itemTitle: c.title.title,
        href: c.title.href,
        ...(c.title.poster ? { posterPath: c.title.poster } : {}),
        ...(c.title.tmdbId ? { tmdbId: c.title.tmdbId } : {}),
      }
      const got = flightOfQueue(q) as unknown as Record<string, unknown>
      for (const [k, want] of Object.entries(c.flight)) {
        if (typeof want === 'number') expect(got[k], k).toBeCloseTo(want, 6)
        else expect(got[k], k).toEqual(want)
      }
      for (const k of Object.keys(got)) expect(c.flight, `${k} is not in the table`).toHaveProperty(k)
    })
  }
})

const f = (over: Partial<Flight>): Flight => ({
  state: 'inflight',
  kind: 'film',
  id: 1,
  title: 'Northlight',
  href: '/title/film/812001',
  ...over,
})

describe('flightWords', () => {
  it('says each state with a symbol and a harbour word', () => {
    expect(Object.values(harbour).map((h) => `${h.symbol} ${h.word}`)).toEqual([
      '○ Waiting',
      '◐ At sea',
      '◐ Unloading',
      '▲ Delayed',
      '● Docked',
      '✕ Lost',
    ])
  })

  it('at sea: the share, what is done and the time left', () => {
    const w = flightWords(f({ progress: 0.62, size: 10e9, etaS: 720 }), ctx)
    expect(w.pill).toBe('At sea 62%')
    expect(w.line).toBe('6.2 GB of 10.0 GB · 12 min left')
    expect(w.progress).toBeCloseTo(0.62)
  })

  it('paused, unloading, waiting, delayed, docked, lost', () => {
    expect(flightWords(f({ paused: true, progress: 0.3, size: 1e9 }), ctx).pill).toBe('At sea · paused')
    expect(flightWords(f({ state: 'taxiing', progress: 0.25, size: 8e9, etaS: 60 }), ctx)).toMatchObject({
      pill: 'Unloading 25%',
      line: 'Placing the files · 2.0 GB of 8.0 GB · 1 min left',
    })
    expect(
      flightWords(
        f({ state: 'waiting', reason: 'Held by a delay profile', until: Date.UTC(2026, 10, 20, 14, 20) }),
        ctx,
      ).line,
    ).toBe('Held by a delay profile until 14:20')
    expect(flightWords(f({ state: 'delayed', reason: 'No audio files' }), ctx)).toMatchObject({
      symbol: '▲',
      word: 'Delayed',
      line: 'No audio files',
    })
    const now = { ...ctx, now: Date.UTC(2026, 10, 20, 19, 30) }
    expect(
      flightWords(f({ state: 'landed', quality: '2160p', at: Date.UTC(2026, 10, 20, 9, 5) }), now).line,
    ).toBe('Docked today 09:05 · 2160p')
    // Item 92: the board keeps a day, so a card from before midnight says so…
    expect(
      flightWords(f({ state: 'landed', quality: '1080p', at: Date.UTC(2026, 10, 19, 22, 20) }), now).line,
    ).toBe('Docked yesterday 22:20 · 1080p')
    // …and an upgrade says what it was, apart from a new arrival.
    expect(
      flightWords(f({ state: 'landed', upgrade: 'REPACK', at: Date.UTC(2026, 10, 20, 9, 39) }), now),
    ).toMatchObject({
      symbol: '◐',
      word: 'Upgraded',
      pill: 'Upgraded · REPACK',
      line: 'Upgraded today 09:39 · REPACK',
      event: true,
    })
    expect(flightWords(f({ state: 'lost' }), ctx)).toMatchObject({
      symbol: '✕',
      line: 'No longer on its way',
    })
  })

  it('never uses the client’s words as a status', () => {
    const states: Flight['state'][] = ['waiting', 'inflight', 'taxiing', 'delayed', 'landed', 'lost']
    for (const state of states) {
      for (const paused of [false, true]) {
        const w = flightWords(f({ state, paused, progress: 0.5, size: 1e9, etaS: 100 }), ctx)
        expect(`${w.word} ${w.pill} ${w.line}`).not.toMatch(/\b(downloading|importing|stalled)\b/i)
      }
    }
  })

  it('time left in words', () => {
    expect([30, 600, 3900, 7200, 200_000].map(leftWords)).toEqual([
      '30 s',
      '10 min',
      '1 h 5 min',
      '2 h',
      'about 2 days',
    ])
  })
})
