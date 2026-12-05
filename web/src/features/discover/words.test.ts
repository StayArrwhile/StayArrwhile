import {
  asksLeft,
  asksLine,
  askVerb,
  factsLine,
  isoDay,
  noneLeftWords,
  parseTitleKey,
  quotaLine,
  runtimeWords,
  shortDate,
  stateBadge,
  stateTag,
  stateWords,
  titleKey,
  unreleased,
  type Quota,
} from './words'

const today = '2026-11-20'

describe('Discover states (F2)', () => {
  it('always pairs a symbol with a word', () => {
    expect(stateTag({ state: 'available', progress: 0 }, today)).toEqual({ text: '● IN LIBRARY', tone: 'ok' })
    expect(stateTag({ state: 'downloading', progress: 0.624 }, today)).toEqual({
      text: '◐ 62%',
      tone: 'progress',
    })
    expect(stateTag({ state: 'requested', progress: 0 }, today)).toEqual({
      text: '◐ ASKED',
      tone: 'progress',
    })
    expect(stateTag({ state: 'coming', progress: 0 }, today)).toEqual({
      text: '◐ ON ITS WAY',
      tone: 'progress',
    })
    expect(stateTag({ state: 'missing', progress: 0, date: '2025-03-01' }, today)).toEqual({
      text: '○ NOT HERE',
      tone: 'idle',
    })
    expect(stateTag({ state: 'missing', progress: 0, date: '2026-12-12' }, today)).toEqual({
      text: '○ OUT 12 DEC',
      tone: 'idle',
    })
    for (const state of ['available', 'downloading', 'requested', 'coming', 'missing'] as const) {
      expect(stateTag({ state, progress: 0.5 }, today).text).toMatch(/^[●◐○] \S/)
    }
  })
  it('says the state in words for the detail', () => {
    expect(stateWords({ state: 'requested', progress: 0, request: { status: 'pending' } }, today)).toBe(
      'Asked for · waiting for approval',
    )
    expect(stateWords({ state: 'requested', progress: 0, request: { status: 'searching' } }, today)).toBe(
      'Asked for · approved',
    )
    expect(stateWords({ state: 'downloading', progress: 0.5 }, today)).toBe('At sea, 50% done')
    expect(stateWords({ state: 'missing', progress: 0, date: '2026-12-12' }, today)).toBe(
      'Not out yet · out 12 dec',
    )
    expect(stateWords({ state: 'missing', progress: 0 }, today)).toBe('Not in the library')
  })
  it('reads dates, runtimes and ratings briefly', () => {
    expect(shortDate('2026-03-01')).toBe('1 MAR')
    expect(shortDate('')).toBe('')
    expect(shortDate('soon')).toBe('')
    expect(unreleased('2026-11-21', today)).toBe(true)
    expect(unreleased('2026-11-20', today)).toBe(false)
    expect(unreleased('', today)).toBe(false)
    expect(isoDay(Date.UTC(2026, 10, 20, 23, 30))).toBe('2026-11-20')
    expect(factsLine(2026, 7.35)).toBe('2026 · ★ 7.3')
    expect(factsLine(0, 0)).toBe('')
    expect(runtimeWords(160)).toBe('2 h 40 min')
    expect(runtimeWords(52)).toBe('52 min')
    expect(runtimeWords(120)).toBe('2 h')
    expect(runtimeWords(0)).toBe('')
  })
  it('asks or adds as the owner chose', () => {
    expect(askVerb(true)).toBe('Add')
    expect(askVerb(false)).toBe('Ask')
  })
  it('keeps the detail in the address', () => {
    expect(titleKey('film', 812010)).toBe('film-812010')
    expect(parseTitleKey('series-91001')).toEqual({ kind: 'series', tmdbId: 91001 })
    expect(parseTitleKey('person-1')).toBeNull()
    expect(parseTitleKey('film-')).toBeNull()
    expect(parseTitleKey(undefined)).toBeNull()
  })
})

describe('the poster badge (v0.3.0)', () => {
  it('is a tone and a word; the card adds the symbol', () => {
    expect(stateBadge({ state: 'available', progress: 0 }, today)).toEqual({ tone: 'ok', text: 'Here' })
    expect(stateBadge({ state: 'downloading', progress: 0.624 }, today)).toEqual({
      tone: 'progress',
      text: 'At sea 62%',
    })
    expect(stateBadge({ state: 'coming', progress: 0 }, today)).toEqual({
      tone: 'warn',
      text: 'Wanted',
    })
    expect(stateBadge({ state: 'missing', progress: 0 }, today)).toEqual({ tone: 'idle', text: 'Not here' })
    expect(stateBadge({ state: 'missing', progress: 0, date: '2026-11-26' }, today)).toEqual({
      tone: 'idle',
      text: 'Out 26 Nov',
    })
  })

  it('says Asked with ○ while it waits for a yes and ◐ once it is approved', () => {
    expect(stateBadge({ state: 'requested', progress: 0, request: { status: 'pending' } }, today)).toEqual({
      tone: 'idle',
      text: 'Asked',
    })
    expect(stateBadge({ state: 'requested', progress: 0, request: { status: 'approved' } }, today)).toEqual({
      tone: 'progress',
      text: 'Asked',
    })
  })
})

describe('the quota line (F2)', () => {
  const quotas = [
    { kind: 'film', limit: 3, used: 1, periodDays: 7, resetsAt: Date.UTC(2026, 10, 23, 9) },
    { kind: 'series', limit: 2, used: 2, periodDays: 7, resetsAt: Date.UTC(2026, 10, 23, 9) },
    { kind: 'music', limit: -1, used: 0, periodDays: 7, resetsAt: 0 },
  ]
  it('says what is left of each kind', () => {
    expect(quotaLine(quotas, false)).toBe('2 films and 0 series left to ask for this week')
    expect(quotaLine([{ ...quotas[0]!, used: 2 }], false)).toBe('1 film left to ask for this week')
    expect(quotaLine(quotas, true)).toBe('no limit')
    expect(quotaLine([], false)).toBe('no limit')
    expect(asksLeft(quotas, 'film')).toBe(2)
    expect(asksLeft(quotas, 'music')).toBe(-1)
  })
  it('says until when a used-up kind is closed', () => {
    expect(noneLeftWords(quotas, 'film', false)).toBeUndefined()
    expect(noneLeftWords(quotas, 'series', false)).toBe('None left until Mon 23 Nov')
    expect(noneLeftWords(quotas, 'series', true)).toBeUndefined()
  })
})

describe("a member's asks on their Requests page (138 W2-6)", () => {
  const q = (o: Partial<Quota>): Quota => ({
    kind: 'film',
    limit: 3,
    used: 1,
    periodDays: 7,
    resetsAt: Date.UTC(2026, 11, 7, 0, 0),
    ...o,
  })
  it('says the allowance in its own period', () => {
    expect(asksLine(q({}))).toBe(', and 2 of 3 asks left this week.')
    expect(asksLine(q({ periodDays: 30 }))).toBe(', and 2 of 3 asks left this month.')
  })
  it('says when a used-up allowance comes back, not always Monday', () => {
    expect(asksLine(q({ used: 3, periodDays: 30, resetsAt: Date.UTC(2026, 11, 1, 12, 0) }))).toBe(
      ', and no asks left this month: they come back on Tue 1 Dec.',
    )
  })
  it('says nothing more without a limit', () => {
    expect(asksLine(q({ limit: -1 }))).toBe('.')
    expect(asksLine(undefined)).toBe('.')
  })
})
