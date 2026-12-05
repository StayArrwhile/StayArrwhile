import { ago, slideLine } from './bannerWords'

const now = Date.UTC(2026, 10, 22, 18, 0, 0)

describe('the banner line', () => {
  it('says how long ago, briefly', () => {
    expect(ago(now - 30_000, now)).toBe('just now')
    expect(ago(now - 12 * 60_000, now)).toBe('12 min ago')
    expect(ago(now - 2 * 3_600_000, now)).toBe('2 h ago')
    expect(ago(now - 86_400_000, now)).toBe('1 day ago')
    expect(ago(now - 3 * 86_400_000, now)).toBe('3 days ago')
    expect(ago(Date.UTC(2026, 0, 2), now)).toBe('2 Jan 2026')
  })
  it('reads like the request (F1)', () => {
    expect(slideLine({ addedAt: now - 2 * 3_600_000, quality: 'WEBDL-1080p', reason: 'imported' }, now)).toBe(
      'Added 2 h ago · WEBDL-1080p',
    )
    expect(slideLine({ addedAt: now - 3 * 86_400_000, quality: '', reason: 'added' }, now)).toBe(
      'In the library since 3 days ago',
    )
  })
})
