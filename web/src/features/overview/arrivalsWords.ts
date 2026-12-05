import type { CSSProperties } from 'react'
import type { Schemas } from '@/api/client'

// F3 · a more cinematic Overview (v0.2.2), kept pure so they're tested
// without a browser. Since v0.3.3 the harbour board is FlightCards
// (components/v2/flight.ts has its words) and This week is a sentence on
// Home: what is left here is the size words and the poster tint.

/** Bytes as a number and unit: 182 GB, 4.2 GB, 1.4 TB. */
export function weekSize(bytes: number): { value: string; unit: string } {
  const gb = bytes / 1e9
  if (gb >= 1000) return { value: (gb / 1000).toFixed(1).replace(/\.0$/, ''), unit: 'TB' }
  if (gb >= 10 || gb === 0) return { value: String(Math.round(gb)), unit: 'GB' }
  // Below 1 GB, megabytes: "0 GB" for seven arrivals reads as nothing (v0.3.3).
  if (gb < 1) return { value: String(Math.max(1, Math.round(bytes / 1e6))), unit: 'MB' }
  return { value: gb.toFixed(1).replace(/\.0$/, ''), unit: 'GB' }
}

/**
 * The poster tint: the Overview's accent follows the latest arrival's
 * poster. The colour arrives already clamped to the palette's contrast; only
 * the accent variables change, never the status colours.
 */
export function tintStyle(tint: Schemas['OverviewTint'] | undefined): CSSProperties | undefined {
  if (!tint) return undefined
  return {
    '--brass': tint.accent,
    '--brass-light': tint.light,
    '--color-brass': tint.accent,
    '--color-brass-light': tint.light,
    '--focus-ring': `0 0 0 2px var(--bg), 0 0 0 4px ${tint.accent}`,
  } as CSSProperties
}
