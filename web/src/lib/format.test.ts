import { diskReadout, formatBytes, formatInterval, formatStamp, formatWhen, safeZone } from './format'

const NOW = Date.UTC(2026, 10, 20, 10, 58) // Fri 20 Nov 2026 10:58 London (GMT)
const TZ = 'Europe/London'

describe('format', () => {
  it('formats intervals like the scheduler stepper', () => {
    expect(formatInterval(900)).toBe('15 min')
    expect(formatInterval(6 * 3600)).toBe('6 h')
    expect(formatInterval(86400)).toBe('daily')
    expect(formatInterval(604800)).toBe('weekly')
  })

  it('formats the command bar stamp', () => {
    expect(formatStamp(NOW, TZ)).toBe('FRI 20 NOV 10:58')
  })

  it('formats next-run times relative to now', () => {
    expect(formatWhen(NOW + 4 * 60_000, NOW, TZ)).toBe('11:02')
    expect(formatWhen(Date.UTC(2026, 10, 21, 4, 0), NOW, TZ)).toBe('Sat 04:00')
    expect(formatWhen(Date.UTC(2026, 10, 27, 3, 0), NOW, TZ)).toBe('Fri 27 Nov 03:00')
    expect(formatWhen(0, NOW, TZ)).toBe('—')
  })

  it('formats sizes and the disk meter', () => {
    expect(formatBytes(186e6)).toBe('186.0 MB')
    expect(diskReadout(8e12, 1.8e12)).toBe('6.2 / 8.0 TB · 1.8 free')
  })
})

describe('safeZone', () => {
  it('falls back to UTC for names Intl rejects', () => {
    expect(safeZone('Local')).toBe('UTC')
    expect(safeZone(undefined)).toBe('UTC')
    expect(safeZone('Europe/London')).toBe('Europe/London')
    expect(formatStamp(NOW, 'Local')).toBe('FRI 20 NOV 10:58')
  })
})
