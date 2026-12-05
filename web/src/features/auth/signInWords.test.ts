import { describe, expect, it } from 'vitest'
import { householdLine } from './signInWords'

describe('householdLine (item 98)', () => {
  it('names only the servers that are connected', () => {
    expect(householdLine({ plex: true, jellyfin: false })).toBe(
      'Household members: use the Plex account you watch with.',
    )
    expect(householdLine({ plex: false, jellyfin: true })).not.toMatch(/Plex/)
    expect(householdLine({ plex: true, jellyfin: true })).toMatch(/Plex or Jellyfin/)
    expect(householdLine({ plex: false, jellyfin: false })).not.toMatch(/Plex|Jellyfin/)
  })
})
