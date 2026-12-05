import { describe, expect, it } from 'vitest'
import { searchDetail, until } from './searchWords'

const now = Date.UTC(2026, 10, 20, 10, 58)
const h = 3_600_000

describe('searchDetail (field-notes item 17)', () => {
  it('says when it was last searched and when the next search runs', () => {
    expect(searchDetail(now - 11 * h, now + 4 * h, now)).toBe('searched 11 h ago · next search in 4 h')
    expect(searchDetail(0, now + 30_000, now)).toBe('not searched yet · next search soon')
    expect(searchDetail(now - 3 * 24 * h, 0, now)).toBe('searched 3 days ago · scheduled search is off')
  })
  it('never says "searching" when nothing runs', () => {
    expect(searchDetail(now - h, now + h, now)).not.toMatch(/searching/)
  })
  it('counts down in minutes, hours and days', () => {
    expect(until(now + 20 * 60_000, now)).toBe('in 20 min')
    expect(until(now + 2 * 24 * h, now)).toBe('in 2 days')
  })
})
