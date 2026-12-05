import fixtures from '@fixtures/fixtures.json'
import { patternProblem, renderPattern, sampleFilm, sampleSeries } from './naming'

describe('renderPattern', () => {
  it('matches the fixture previews (same as the Go renderer)', () => {
    expect(renderPattern(fixtures.mediaManagement.seriesPattern, sampleSeries)).toBe(
      'Undertow (2025)/Season 02/Undertow - S02E04 - Harbour Lights [WEBDL-1080p]',
    )
    expect(renderPattern(fixtures.mediaManagement.filmPattern, sampleFilm)).toBe(
      'Glass Harbour (2025)/Glass Harbour (2025) [Bluray-1080p]',
    )
  })

  it('pads, keeps unknown tokens and survives broken braces', () => {
    expect(renderPattern('{series title} S{SEASON:000}', sampleSeries)).toBe('Undertow S002')
    expect(renderPattern('{Unknown Token} x', sampleSeries)).toBe('{Unknown Token} x')
    expect(renderPattern('broken {Series Title', sampleSeries)).toBe('broken {Series Title')
  })

  it('explains bad patterns in plain words', () => {
    expect(patternProblem('{a')).toMatch(/never closed/)
    expect(patternProblem('a}')).toMatch(/without a matching/)
    expect(patternProblem('')).toMatch(/empty/)
    expect(patternProblem(fixtures.mediaManagement.seriesPattern)).toBe('')
  })
})
