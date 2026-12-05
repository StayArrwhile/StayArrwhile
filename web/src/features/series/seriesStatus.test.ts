import { describe, expect, it } from 'vitest'
import { episodeState, seriesState, shortLabel } from './seriesStatus'

describe('series status', () => {
  it('never shows a state by colour alone', () => {
    for (const s of [...Object.values(seriesState), ...Object.values(episodeState)]) {
      expect(s.symbol).toMatch(/[●◐○▲◷✕]/)
      expect(s.label.length).toBeGreaterThan(2)
    }
  })

  it('shortens episode labels', () => {
    expect(shortLabel('S02E05')).toBe('S2E5')
    expect(shortLabel('S2026E231')).toBe('S2026E231')
  })
})
