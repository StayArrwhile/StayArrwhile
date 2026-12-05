import { useEffect, useSyncExternalStore } from 'react'

/**
 * The last half hour of total download speed, for Home's trace (v0.3.3).
 * Kept for the browser tab's life, so it survives moving between pages; a
 * fresh tab starts flat. One reading a minute (the fastest in it).
 */
const span = 30
const minute = 60_000
const readings: Array<{ at: number; bps: number }> = []
let snapshot: number[] = new Array<number>(span).fill(0)
const listeners = new Set<() => void>()

/** One value a minute for the half hour before `now`, oldest first. */
export function traceOf(now: number): number[] {
  const out = new Array<number>(span).fill(0)
  for (const r of readings) {
    const i = span - 1 - Math.floor((now - r.at) / minute)
    if (i >= 0 && i < span) out[i] = Math.max(out[i]!, r.bps)
  }
  return out
}

function note(bps: number, at: number) {
  readings.push({ at, bps })
  const from = at - span * minute
  while (readings.length && readings[0]!.at < from) readings.shift()
  snapshot = traceOf(at)
  for (const l of listeners) l()
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => listeners.delete(l)
}

export function useSpeedTrace(bps: number): number[] {
  useEffect(() => {
    note(bps, Date.now())
    const t = window.setInterval(() => note(bps, Date.now()), 20_000)
    return () => window.clearInterval(t)
  }, [bps])
  return useSyncExternalStore(subscribe, () => snapshot)
}
