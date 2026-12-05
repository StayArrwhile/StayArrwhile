import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import type { Indexer } from '@/api/indexers'
import { formatMs, indexerStatus, isProblem, online, signInWords } from './indexerStatus'

const clock = { tz: 'Europe/London', clock24: true, now: Date.UTC(2026, 10, 20, 10, 58) }
const at1420 = Date.UTC(2026, 10, 20, 14, 20)

const ix = (status: Partial<Indexer['status']>, over: Partial<Indexer> = {}): Indexer =>
  ({
    id: 1,
    name: 'Breakwater',
    kind: 'torznab',
    enabled: true,
    auth: 'apikey',
    status: {
      state: 'healthy',
      reason: '',
      disabledUntil: 0,
      failures: 0,
      lastError: '',
      lastErrorAt: 0,
      lastOkAt: 0,
      disabledAt: 0,
      avgMs: 210,
      limitResetAt: 0,
      ...status,
    },
    ...over,
  }) as Indexer

describe('indexer status', () => {
  it('says "Resting until 14:20" for a 429 back-off, as every page does (v0.3.3)', () => {
    expect(
      indexerStatus(ix({ state: 'backoff', reason: 'rate_limited', disabledUntil: at1420 }), clock),
    ).toEqual({
      tone: 'warn',
      text: 'Resting until 14:20',
    })
  })

  it('names every other state in words', () => {
    const cases: Array<[Partial<Indexer['status']>, Partial<Indexer>, string]> = [
      [{}, {}, 'Healthy'],
      [{ state: 'slow' }, {}, 'Slow'],
      [{ state: 'backoff', reason: 'error', disabledUntil: at1420 }, {}, 'Resting until 14:20'],
      [{ state: 'backoff', reason: 'challenge', disabledUntil: at1420 }, {}, 'Resting until 14:20'],
      [{ state: 'needs_you', reason: 'login' }, { auth: 'cookie' }, 'Login expired'],
      [{ state: 'needs_you', reason: 'login' }, { auth: 'login' }, 'Sign-in failed'],
      [{ state: 'needs_you', reason: 'captcha' }, {}, 'Captcha · needs you'],
      [{ state: 'limited', limitResetAt: at1420 }, {}, 'Resting until 14:20'],
      [{ state: 'disabled' }, { enabled: false }, 'Switched off'],
    ]
    for (const [st, over, text] of cases) {
      const s = indexerStatus(ix(st, over), clock)
      expect(s.text).toBe(text)
      expect(['ok', 'warn', 'error', 'idle']).toContain(s.tone)
    }
  })

  it('formats response times', () => {
    expect(formatMs(208)).toBe('208 ms')
    expect(formatMs(2100)).toBe('2.1 s')
    expect(formatMs(0)).toBe('—')
  })
})

describe('the header warning (v0.2.5)', () => {
  it("doesn't warn for slow, and counts a failing indexer as online", () => {
    expect(isProblem(ix({ state: 'slow', avgMs: 6200 }))).toBe(false)
    expect(online(ix({ state: 'slow', avgMs: 6200 }))).toBe(true)
    expect(isProblem(ix({ state: 'failing', failures: 1 }))).toBe(true)
    expect(online(ix({ state: 'failing', failures: 1 }))).toBe(true)
    expect(online(ix({ state: 'backoff', reason: 'error', disabledUntil: at1420 }))).toBe(false)
    expect(isProblem(ix({ state: 'disabled' }, { enabled: false }))).toBe(false)
  })
})

describe('a definition’s sign-in in words (v0.3.3)', () => {
  it('says what you give it, not the definition’s code word', () => {
    expect(['none', 'cookie', 'post', 'form', 'get', 'oneurl'].map(signInWords)).toEqual([
      'None',
      'Cookie',
      'Username and password',
      'Username and password',
      'Username and password',
      'A private link',
    ])
  })
})

// Item 165 (item 118's class): online() says what the server's
// indexers.Answering says, for every state and reason the server can
// produce. Both read testdata/indexers/answering.json; a state the API adds
// fails here (a type error first) until it's placed there.
describe('online(), state by state', () => {
  type State = Indexer['status']['state']
  type Reason = Indexer['status']['reason']
  const states: Record<State, true> = {
    healthy: true,
    slow: true,
    failing: true,
    backoff: true,
    needs_you: true,
    limited: true,
    disabled: true,
  }
  const reasons: Record<Reason, true> = {
    '': true,
    rate_limited: true,
    error: true,
    login: true,
    captcha: true,
    challenge: true,
    auth: true,
  }
  const table = JSON.parse(
    readFileSync(join(process.cwd(), '..', 'testdata', 'indexers', 'answering.json'), 'utf8'),
  ) as { rows: Array<{ state: State; reason: Reason; answering: boolean }> }

  it('places every state and reason, and agrees with the server', () => {
    for (const s of Object.keys(states) as State[])
      for (const r of Object.keys(reasons) as Reason[]) {
        const row = table.rows.find((x) => x.state === s && x.reason === r)
        expect(row, `${s} / ${r} isn't in answering.json`).toBeDefined()
        expect(online(ix({ state: s, reason: r }, { enabled: s !== 'disabled' })), `${s} / ${r}`).toBe(
          row?.answering,
        )
      }
    expect(table.rows).toHaveLength(Object.keys(states).length * Object.keys(reasons).length)
  })
})
