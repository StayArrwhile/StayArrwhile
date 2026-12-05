import type { QueueItem } from '@/api/films'

/**
 * Whether a held-up import is waiting for the autopilot's next try (v0.4.0,
 * F13): it isn't in Needs you while it is.
 */
export function healing(q: Pick<QueueItem, 'heal'>): boolean {
  return (q.heal?.nextAt ?? 0) > 0
}
