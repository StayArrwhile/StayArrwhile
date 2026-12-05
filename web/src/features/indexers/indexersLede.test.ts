import { describe, expect, it } from 'vitest'
import type { Indexer } from '@/api/indexers'
import { indexersLede, trouble } from './indexerStatus'

const c = { tz: 'UTC', clock24: true, now: Date.UTC(2026, 10, 20, 12, 0) }
const ix = (name: string, status: Partial<Indexer['status']>, enabled = true) =>
  ({
    name,
    enabled,
    status: {
      state: 'healthy',
      reason: '',
      disabledUntil: 0,
      failures: 0,
      lastError: '',
      lastErrorAt: 0,
      lastOkAt: 0,
      disabledAt: 0,
      avgMs: 300,
      limitResetAt: 0,
      ...status,
    },
  }) as Indexer

describe('the Indexers lede', () => {
  it('names what rests and until when, and how the rest answer', () => {
    const list = [
      ix('Breakwater', {
        state: 'backoff',
        reason: 'rate_limited',
        disabledUntil: Date.UTC(2026, 10, 20, 14, 20),
      }),
      ix('Jetty', { avgMs: 340 }),
      ix('Gull', { avgMs: 340 }),
      ix('Pier', { avgMs: 900 }),
    ]
    expect(indexersLede(list, c)).toBe(
      'Breakwater is resting until 14:20 (it asked to slow down). The other 3 answer in about 340 ms.',
    )
  })

  it('says failing before resting, and why', () => {
    const list = [
      ix('Jetty', {
        state: 'backoff',
        reason: 'error',
        failures: 3,
        disabledUntil: Date.UTC(2026, 10, 20, 12, 15),
      }),
      ix('Pier', { state: 'needs_you', reason: 'login' }),
      ix('Gull', { avgMs: 1200 }),
    ]
    expect(indexersLede(list, c)).toBe(
      'Pier refused the sign-in. Jetty is resting until 12:15 (after 3 failures in a row). Gull answers in about 1.2 s.',
    )
    expect(list.map(trouble)).toEqual(['resting', 'failing', undefined])
  })

  it('all well, none, and switched off', () => {
    expect(indexersLede([ix('Jetty', { avgMs: 340 }), ix('Gull', { avgMs: 340 })], c)).toBe(
      'All 2 answer in about 340 ms.',
    )
    expect(indexersLede([], c)).toMatch(/^No indexers yet/)
    expect(indexersLede([ix('Jetty', {}), ix('Old', { state: 'disabled' }, false)], c)).toBe(
      'Jetty answers in about 300 ms. Old is switched off.',
    )
  })
})
