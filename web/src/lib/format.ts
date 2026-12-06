/** Formatting helpers. Times are shown in the server's time zone. */

const zoneCache = new Map<string, string>()

/** A time zone Intl accepts; falls back to UTC rather than throwing. */
export function safeZone(tz: string | undefined): string {
  const z = tz || 'UTC'
  const hit = zoneCache.get(z)
  if (hit) return hit
  let ok: string
  try {
    new Intl.DateTimeFormat('en-GB', { timeZone: z })
    ok = z
  } catch {
    ok = 'UTC'
  }
  zoneCache.set(z, ok)
  return ok
}

export function formatBytes(n: number, digits = 1): string {
  if (!Number.isFinite(n) || n <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  // Decimal units, as disks are sold.
  const i = Math.min(units.length - 1, Math.floor(Math.log10(n) / 3))
  const v = n / 10 ** (i * 3)
  return `${v.toFixed(i === 0 ? 0 : digits)} ${units[i]}`
}

/** "6.2 / 8.0 TB · 1.8 free" style disk readout. */
export function diskReadout(total: number, free: number): string {
  const tb = (b: number) => (b / 1e12).toFixed(1)
  return `${tb(total - free)} / ${tb(total)} TB · ${tb(free)} free`
}

export function formatClock(ms: number, timeZone: string, clock24 = true): string {
  timeZone = safeZone(timeZone)
  return new Intl.DateTimeFormat('en-GB', {
    hour: '2-digit',
    minute: '2-digit',
    hour12: !clock24,
    timeZone,
  }).format(ms)
}

/** "FRI 20 NOV 10:58" */
export function formatStamp(ms: number, timeZone: string, clock24 = true, capitals = true): string {
  timeZone = safeZone(timeZone)
  const day = new Intl.DateTimeFormat('en-GB', { weekday: 'short', day: 'numeric', month: 'short', timeZone })
    .format(ms)
    .replace(',', '')
  // capitals for the mono readouts; "Fri 20 Nov 11:03" in the reading font (v0.3.3).
  const d = capitals ? day.toUpperCase() : day
  return `${d} ${formatClock(ms, timeZone, clock24)}`
}

/** "11:02" today, "Sat 04:00" this week, "Fri 27 Nov 03:00" later. */
export function formatWhen(ms: number, nowMs: number, timeZone: string, clock24 = true): string {
  if (!ms) return '—'
  timeZone = safeZone(timeZone)
  const day = (t: number) => new Intl.DateTimeFormat('en-CA', { timeZone }).format(t)
  const time = formatClock(ms, timeZone, clock24)
  if (day(ms) === day(nowMs)) return time
  const diffDays = Math.abs(ms - nowMs) / 86_400_000
  if (diffDays < 6.5) {
    return `${new Intl.DateTimeFormat('en-GB', { weekday: 'short', timeZone }).format(ms)} ${time}`
  }
  return `${new Intl.DateTimeFormat('en-GB', { weekday: 'short', day: 'numeric', month: 'short', timeZone })
    .format(ms)
    .replace(',', '')} ${time}`
}

/** 900 → "15 min", 21600 → "6 h", 86400 → "daily", 604800 → "weekly". */
export function formatInterval(s: number): string {
  if (s < 3600) return `${Math.round(s / 60)} min`
  const h = s / 3600
  if (h === 24) return 'daily'
  if (h === 168) return 'weekly'
  return `${h} h`
}
