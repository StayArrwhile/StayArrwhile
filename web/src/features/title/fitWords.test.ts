import { describe, expect, it } from 'vitest'
import type { FilmRow } from '@/api/films'
import { statusLine } from '@/features/films/filmStatus'
import { binWords, fitHeading, fitStanding, replacedLine, resWords, sizeChange } from './fitWords'

const clock = { now: Date.UTC(2026, 11, 6, 12, 0), timeZone: 'UTC', clock24: true }
const reasons = [
  {
    code: 'cf_score_below_min' as const,
    text: '42.4 GB, which your “Size: over 10 GB” format scores -10000',
  },
]

describe('a file that doesn’t fit its profile', () => {
  it('says which profile, and what has been done about it', () => {
    expect(fitHeading('HD-1080p')).toBe("Doesn't fit HD-1080p")
    expect(fitHeading()).toBe("Doesn't fit its profile")
    const fit = { reasons, checkedAt: 1, kept: false, searchedAt: 0, searchNote: '' }
    expect(fitStanding(fit, clock)).toBe('')
    expect(fitStanding({ ...fit, kept: true }, clock)).toContain("You're keeping this file as it is")
    expect(
      fitStanding({ ...fit, searchedAt: Date.UTC(2026, 11, 4, 10, 0), searchNote: 'nothing found' }, clock),
    ).toBe('Nothing that fits was found on Fri 4 Dec, 10:00: nothing found.')
  })

  it('says when a file came in by a replace, and from what', () => {
    expect(
      replacedLine(
        {
          at: Date.UTC(2026, 11, 5, 9, 30),
          fromRelease: 'Northlight.2024.AI.Upscaled',
          fromReasons: reasons,
        },
        clock,
      ),
    ).toBe("Replaced on Sat 5 Dec, 09:30, from Northlight.2024.AI.Upscaled, which didn't fit.")
  })

  it('compares a copy’s size with the file’s in the units the pages show', () => {
    expect(sizeChange(9.8e9, 42.4e9)).toBe('32.6 GB smaller')
    expect(sizeChange(43e9, 42e9)).toBe('1.0 GB larger')
    expect(sizeChange(42.41e9, 42.4e9)).toBe('about the same size')
    expect(sizeChange(0, 42.4e9)).toBe('')
    expect(resWords(2160)).toBe('2160p')
    expect(resWords(0)).toBe('an unknown resolution')
  })

  it('says where the replaced file goes, and for how long', () => {
    expect(binWords({ recycleBin: '/media/_recycle', recycleDays: 7 })).toBe(
      "Once it's in, your current file goes to the recycle bin (/media/_recycle) for 7 days.",
    )
    expect(binWords({ recycleBin: '/media/_recycle', recycleDays: 0 })).toBe(
      "Once it's in, your current file goes to the recycle bin (/media/_recycle) until you empty it.",
    )
    expect(binWords({ recycleBin: '', recycleDays: 7 })).toMatch(
      /No recycle bin is set.*waits for you in Needs you/,
    )
    expect(binWords({ recycleBin: '/media/_recycle', recycleDays: 1 })).toMatch(/for 1 day.$/)
    expect(binWords(undefined)).toBe('')
  })

  it('shows in the line under the poster, never as a new badge', () => {
    const f = { state: 'ondisk', fileSize: 42_390_678_232, misfit: true } as FilmRow
    expect(statusLine(f, 'WEBDL-2160p', 'HD-1080p')).toBe("WEBDL-2160p · 42.4 GB · ▲ doesn't fit")
    expect(statusLine({ ...f, misfit: false }, 'WEBDL-2160p', 'HD-1080p')).toBe('WEBDL-2160p · 42.4 GB')
  })
})
