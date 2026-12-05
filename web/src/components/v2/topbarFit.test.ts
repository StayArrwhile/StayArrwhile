import { describe, expect, it } from 'vitest'
import { linksThatFit } from './topbarFit'

describe('linksThatFit (item 73)', () => {
  const links = [60, 80, 60, 60, 60, 90] // Home, Discover, Films, Series, Music, Coming up
  const all = links.reduce((a, b) => a + b, 0) + 4 * (links.length - 1)

  it('keeps every link when they all fit', () => {
    expect(linksThatFit(links, 70, all)).toBe(6)
  })

  it('moves the last ones into More, leaving room for it', () => {
    // One short: Coming up goes into More, and More fits where it was.
    expect(linksThatFit(links, 70, all - 1)).toBe(5)
    // Room for two links and More, not three.
    expect(linksThatFit(links, 70, 60 + 4 + 80 + 4 + 70)).toBe(2)
  })

  it('can leave only More', () => {
    expect(linksThatFit(links, 70, 50)).toBe(0)
  })
})
