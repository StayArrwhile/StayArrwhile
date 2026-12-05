import { describe, expect, it } from 'vitest'
import type { Profile } from '@/api/films'
import { lowerQualities, profileFallbackLead, profileFallbackWords as profileWords } from './fallbackWords'
import { fallbackWords } from './fallbackWords'

const f = { state: '' as const, lower: '720p, or 5+ seeders', afterDays: 14, upgrading: false }

describe('Lower the bar on a title page (F16)', () => {
  it('says where the title stands, in a word with its symbol tone', () => {
    expect(fallbackWords(f, false)).toEqual({
      tone: 'idle',
      word: 'Not lowered',
      detail: 'after 14 days with nothing, it may take 720p, or 5+ seeders',
    })
    expect(fallbackWords({ ...f, state: 'on', by: 'autopilot' }, false)?.detail).toBe(
      'takes 720p, or 5+ seeders for now, lowered by the autopilot',
    )
    expect(fallbackWords({ ...f, state: 'off', by: 'owner' }, false)?.word).toBe("The profile's own only")
    expect(fallbackWords({ ...f, lower: '' }, false)?.detail).toBe('the profile takes nothing lower')
  })

  it('has nothing to say for a title with its file, unless that file is the fallback', () => {
    expect(fallbackWords(f, true)).toBeNull()
    expect(fallbackWords({ ...f, upgrading: true }, true)?.word).toBe('Fallback copy, upgrading')
  })
})

describe("A profile's fallback in the editor (F16)", () => {
  const names: Record<number, string> = {
    4: 'HDTV-720p',
    5: 'WEBDL-720p',
    7: 'Bluray-1080p',
    6: 'Bluray-720p',
  }
  const profile = {
    minSeeders: 20,
    items: [
      { qualityId: 4, allowed: false },
      { id: 1001, name: 'WEB 720p', qualities: [5], allowed: false },
      { qualityId: 6, allowed: false },
      { qualityId: 7, allowed: true },
    ],
    fallback: { allow: [6, 5], afterDays: 14, minSeeders: 5 },
  } as unknown as Profile

  it('offers the unticked qualities, best first, groups opened', () => {
    expect(lowerQualities(profile)).toEqual([6, 5, 4])
  })

  it('words it as the server does', () => {
    const qname = (id: number) => names[id] ?? '?'
    expect(profileWords(profile, qname)).toBe('Bluray-720p or WEBDL-720p, or 5+ seeders')
    expect(profileWords({ ...profile, minSeeders: 0 }, qname)).toBe('Bluray-720p or WEBDL-720p')
    expect(profileWords({ ...profile, fallback: { allow: [], afterDays: 14, minSeeders: 0 } }, qname)).toBe(
      '',
    )
  })

  // Item 157 D-6: what a profile that doesn't upgrade took would be kept
  // for good, so it never lowers the bar, and the editor doesn't promise it.
  it('promises no fallback, or upgrade, in a profile with upgrades off', () => {
    const words = 'Bluray-720p'
    expect(profileFallbackLead({ ...profile, upgradeAllowed: true }, words)).toMatch(
      /^A wanted title that has waited 14 days .* settles for Bluray-720p, then upgrades/,
    )
    const off = profileFallbackLead({ ...profile, upgradeAllowed: false }, words)
    expect(off).toMatch(/^Lowers nothing while Upgrade until cutoff is off/)
    expect(off).not.toMatch(/then upgrades/)
    expect(profileFallbackLead({ ...profile, upgradeAllowed: false }, '')).toMatch(/^Lowers nothing: /)
  })
})
