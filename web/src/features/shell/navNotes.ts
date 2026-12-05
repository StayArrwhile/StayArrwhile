import type { NavNote, StatusPart } from '@/components/v2'

/**
 * What stands beside a bridge entry (v0.3.0; it took over from v0.2.6's
 * sidebar tally): a status as a symbol and words, never a bare number,
 * and only when there is something to say.
 */
type Counts = Record<string, number> | undefined

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

export function navNote(path: string, c: Counts, admin = true): NavNote | undefined {
  if (!c) return undefined
  const n = (k: string) => c[k] ?? 0
  switch (path) {
    case '/activity':
      return n('activity') > 0
        ? {
            tone: 'progress',
            text: `${n('activity')} at sea`,
            said: `${plural(n('activity'), 'download', 'downloads')} at sea`,
          }
        : undefined
    case '/requests':
      // A member's count is what is ready for them (v0.3.3), not what waits.
      if (!admin)
        return n('requests') > 0
          ? {
              tone: 'ok',
              text: `${n('requests')} ready`,
              said: `${plural(n('requests'), 'request', 'requests')} ready to watch`,
            }
          : undefined
      return n('requests') > 0
        ? {
            tone: 'warn',
            text: `${n('requests')} waiting`,
            said: `${plural(n('requests'), 'request', 'requests')} waiting`,
          }
        : undefined
    case '/indexers': {
      const total = n('indexersTotal')
      // Item 165: the total is the switched-on ones; switched-off ones apart.
      if (total === 0 && n('indexersOff') > 0)
        return { tone: 'warn', text: 'all off', said: 'every indexer switched off' }
      if (total === 0) return { tone: 'idle', text: 'none yet', said: 'no indexers set up' }
      // v0.3.3: resting (it comes back by itself) told apart from failing
      // (it waits on the owner). Failing is said first.
      const { resting, failing } = indexerTrouble(c)
      if (failing > 0)
        return {
          tone: 'error',
          text: `${failing} failing`,
          said: `${plural(failing, 'indexer', 'indexers')} failing${resting ? `, ${resting} resting` : ''}`,
        }
      if (resting > 0)
        return {
          tone: 'warn',
          text: `${resting} resting`,
          said: `${plural(resting, 'indexer', 'indexers')} resting`,
        }
      return undefined
    }
    case '/system':
      return n('systemIssues') > 0
        ? {
            tone: 'warn',
            text: plural(n('systemIssues'), 'check', 'checks'),
            said: `${plural(n('systemIssues'), 'health check needs', 'health checks need')} a look`,
          }
        : undefined
  }
  return undefined
}

/** What the status chip says: what is at sea, and what needs the owner. */
export function statusParts(c: Counts): StatusPart[] {
  if (!c) return []
  const parts: StatusPart[] = []
  if ((c.activity ?? 0) > 0) parts.push({ tone: 'progress', count: c.activity!, words: 'at sea' })
  const needs = needsYou(c)
  if (needs > 0) parts.push({ tone: 'warn', count: needs, words: needs === 1 ? 'needs you' : 'need you' })
  return parts
}

/**
 * Indexers in trouble (v0.3.3): resting ones come back by themselves (a
 * back-off, a query limit); failing ones wait on the owner. A server from
 * before v0.3.3 only says how many answer: then every one that doesn't is
 * counted as failing.
 */
export function indexerTrouble(c: Counts): { resting: number; failing: number } {
  if (!c) return { resting: 0, failing: 0 }
  if (c.indexersResting !== undefined || c.indexersFailing !== undefined)
    return { resting: c.indexersResting ?? 0, failing: c.indexersFailing ?? 0 }
  return { resting: 0, failing: Math.max(0, (c.indexersTotal ?? 0) - (c.indexersUp ?? 0)) }
}

/**
 * How many things wait on the owner: the server's one Needs you list
 * (held-up imports, requests to approve, storm warnings, failing indexers
 * and checks), the same total Home and the tray show. A resting indexer
 * heals itself, so it isn't in it (design review, v0.3.3).
 */
export function needsYou(c: Counts): number {
  return c?.needsYou ?? 0
}
