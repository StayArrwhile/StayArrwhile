import { describe, expect, it } from 'vitest'
import { eventWord, historyTone } from './filmStatus'

describe('eventWord', () => {
  it('says a release grabbed after a removed download of it was "grabbed again" (item 69)', () => {
    expect(eventWord({ event: 'grabbed', data: { again: true } })).toBe('Grabbed again')
    expect(eventWord({ event: 'grabbed', data: {} })).toBe('Grabbed')
    expect(eventWord({ event: 'imported' })).toBe('Docked')
    expect(eventWord({ event: 'something-new' })).toBe('something-new')
  })
})

describe('a rescued download (F8)', () => {
  it('is "Rescued", with ▲ rather than the ✕ of a failure', () => {
    const h = { event: 'failed', data: { rescue: true, reason: 'No seeders for 1 h' } }
    expect(eventWord(h)).toBe('Rescued')
    expect(historyTone(h.event, h.data)).toBe('warn')
    expect(historyTone('failed', {})).toBe('error')
  })
})

describe('a download refused at its real size', () => {
  it('is "Refused", with ▲ rather than the ✕ of a failure', () => {
    const h = { event: 'failed', data: { refused: 'size', reason: 'Refused at its real size, 44.4 GB' } }
    expect(eventWord(h)).toBe('Refused')
    expect(historyTone(h.event, h.data)).toBe('warn')
  })
})
