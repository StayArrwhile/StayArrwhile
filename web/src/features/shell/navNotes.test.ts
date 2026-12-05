import { describe, expect, it } from 'vitest'
import { navNote, needsYou, statusParts } from './navNotes'

const counts = {
  activity: 4,
  requests: 1,
  indexersUp: 3,
  indexersTotal: 5,
  systemIssues: 2,
  needsYou: 1,
}

describe('navNote', () => {
  it('is a symbol and words, never a bare number', () => {
    expect(navNote('/activity', counts)).toEqual({
      tone: 'progress',
      text: '4 at sea',
      said: '4 downloads at sea',
    })
    expect(navNote('/requests', counts)).toMatchObject({ tone: 'warn', text: '1 waiting' })
    // A server from before v0.3.3 only counts who answers: the rest are failing.
    expect(navNote('/indexers', counts)).toMatchObject({
      tone: 'error',
      text: '2 failing',
      said: '2 indexers failing',
    })
    expect(navNote('/system', counts)).toMatchObject({ tone: 'warn', text: '2 checks' })
    for (const path of ['/activity', '/requests', '/indexers', '/system']) {
      expect(navNote(path, counts)!.text).toMatch(/[a-z]/)
    }
  })

  it('says nothing when there is nothing to say', () => {
    const calm = { activity: 0, requests: 0, indexersUp: 5, indexersTotal: 5, systemIssues: 0 }
    for (const path of ['/activity', '/requests', '/indexers', '/system', '/profiles']) {
      expect(navNote(path, calm)).toBeUndefined()
    }
    expect(navNote('/activity', undefined)).toBeUndefined()
  })

  it('says when no indexer is set up', () => {
    expect(navNote('/indexers', { indexersTotal: 0 })).toMatchObject({ tone: 'idle', text: 'none yet' })
  })
})

describe('the status chip', () => {
  it('is the server’s one Needs you total, so the chip, the tray and Home agree (v0.3.3)', () => {
    expect(needsYou({ ...counts, needsYou: 6 })).toBe(6)
    expect(needsYou(undefined)).toBe(0)
  })

  it('says what is at sea and what needs you', () => {
    expect(statusParts(counts)).toEqual([
      { tone: 'progress', count: 4, words: 'at sea' },
      { tone: 'warn', count: 1, words: 'needs you' },
    ])
    expect(statusParts({ activity: 0, needsYou: 3 })).toEqual([{ tone: 'warn', count: 3, words: 'need you' }])
    expect(statusParts({ activity: 0, needsYou: 1, requests: 1, indexersUp: 1, indexersTotal: 1 })).toEqual([
      { tone: 'warn', count: 1, words: 'needs you' },
    ])
    expect(statusParts({ activity: 0 })).toEqual([])
  })
})

describe('a member’s Requests (v0.3.3)', () => {
  it('speaks only when something is ready for them', () => {
    expect(navNote('/requests', { requests: 2 }, false)).toEqual({
      tone: 'ok',
      text: '2 ready',
      said: '2 requests ready to watch',
    })
    expect(navNote('/requests', { requests: 0 }, false)).toBeUndefined()
  })
})

describe('resting and failing indexers (v0.3.3)', () => {
  it('says which, failing first', () => {
    expect(
      navNote('/indexers', { indexersTotal: 4, indexersUp: 3, indexersResting: 1, indexersFailing: 0 }),
    ).toEqual({
      tone: 'warn',
      text: '1 resting',
      said: '1 indexer resting',
    })
    expect(
      navNote('/indexers', { indexersTotal: 4, indexersUp: 1, indexersResting: 1, indexersFailing: 2 }),
    ).toEqual({
      tone: 'error',
      text: '2 failing',
      said: '2 indexers failing, 1 resting',
    })
    expect(
      navNote('/indexers', { indexersTotal: 4, indexersUp: 4, indexersResting: 0, indexersFailing: 0 }),
    ).toBeUndefined()
  })

  it('a resting indexer heals itself, so it doesn’t need you', () => {
    // The server leaves it out of the total; the chip says the total.
    expect(needsYou({ needsYou: 0, indexersResting: 1, indexersFailing: 0 })).toBe(0)
    expect(needsYou({ needsYou: 1, indexersResting: 1, indexersFailing: 1 })).toBe(1)
  })
})
