import type { QueueItem } from '@/api/films'
import { formatBytes } from '@/lib/format'

/** How far an import's copy has got, 0–1, or null when nothing is known yet. */
export function importFraction(q: Pick<QueueItem, 'import'>): number | null {
  const p = q.import
  if (!p || p.total <= 0) return null
  return Math.min(1, p.bytes / p.total)
}

/** "3 min", "1 h 5 min", "40 s". */
export function timeLeft(s: number): string {
  if (s < 60) return `${Math.max(1, Math.round(s))} s`
  const m = Math.round(s / 60)
  if (m < 60) return `${m} min`
  return `${Math.floor(m / 60)} h ${m % 60} min`
}

/**
 * The import's progress in words: "Importing · 45% · 3.5 GB of 7.7 GB · 4 min
 * left" (field notes item 12: a copy across the network takes minutes).
 */
export function importLine(q: Pick<QueueItem, 'import'>): string {
  const p = q.import
  const f = importFraction(q)
  if (!p || f === null) return 'Importing'
  const parts = [`Importing · ${Math.round(f * 100)}%`]
  if (p.method !== 'hardlink') parts.push(`${formatBytes(p.bytes)} of ${formatBytes(p.total)}`)
  if (p.etaS > 0) parts.push(`${timeLeft(p.etaS)} left`)
  if (p.files > 1) parts.push(`file ${p.fileNo} of ${p.files}`)
  return parts.join(' · ')
}
