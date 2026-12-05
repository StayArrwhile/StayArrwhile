import type { Indexer } from '@/api/indexers'
import type { Tone } from '@/components/primitives'
import { formatClock } from '@/lib/format'
import { useShell } from '@/features/shell/ShellContext'

/** Matches indexers.SlowMs: public trackers answer in 3 to 5 s (v0.2.5; it was 1.5 s). */
export const SLOW_MS = 5000

export function formatMs(ms: number): string {
  if (!ms) return '—'
  return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`
}

export interface Clock {
  tz: string
  clock24: boolean
  now: number
}

export function useClock(): Clock {
  const { summary, now } = useShell()
  return { tz: summary?.timeZone ?? 'UTC', clock24: summary?.ui.clock24 ?? true, now }
}

/** The status pill: symbol + words, never colour alone. */
export function indexerStatus(ix: Indexer, c: Clock): { tone: Tone; text: string; symbol?: string } {
  const st = ix.status
  const at = (ms: number) => formatClock(ms, c.tz, c.clock24)
  switch (st.state) {
    case 'disabled':
      return { tone: 'idle', text: 'Switched off' }
    case 'needs_you':
      if (st.reason === 'captcha') return { tone: 'error', text: 'Captcha · needs you' }
      if (st.reason === 'auth') return { tone: 'error', text: 'API key refused' }
      return { tone: 'error', text: ix.auth === 'cookie' ? 'Login expired' : 'Sign-in failed' }
    case 'backoff':
      // v0.3.3: one word for it everywhere; the reason is in the row and the lede.
      return { tone: 'warn', text: `Resting until ${at(st.disabledUntil)}` }
    case 'failing':
      return { tone: 'warn', text: 'Failing' }
    case 'limited':
      return { tone: 'warn', text: `Resting until ${at(st.limitResetAt)}` }
    case 'slow':
      return { tone: 'warn', text: 'Slow' }
  }
  return { tone: 'ok', text: 'Healthy' }
}

/**
 * Online: switched on and searched, even if slow, failing (it rests only
 * after 3 failures in a row), resting for a rate limit or at its hourly limit.
 */
export function online(ix: Indexer): boolean {
  const s = ix.status
  return (
    ix.enabled &&
    (s.state === 'healthy' ||
      s.state === 'slow' ||
      s.state === 'failing' ||
      s.state === 'limited' ||
      (s.state === 'backoff' && s.reason === 'rate_limited'))
  )
}

/** A problem for the header's warning. Slow is only a label: it changes nothing (v0.2.5). */
export function isProblem(ix: Indexer): boolean {
  return ix.enabled && ix.status.state !== 'healthy' && ix.status.state !== 'slow'
}

/** Resting (comes back by itself) or failing (waits on the owner), as the bridge note counts them (v0.3.3). */
export function trouble(ix: Indexer): 'resting' | 'failing' | undefined {
  if (!ix.enabled) return undefined
  switch (ix.status.state) {
    case 'backoff':
    case 'limited':
      return 'resting'
    case 'failing':
    case 'needs_you':
      return 'failing'
  }
  return undefined
}

function median(xs: number[]): number {
  if (xs.length === 0) return 0
  const s = [...xs].sort((a, b) => a - b)
  const m = Math.floor(s.length / 2)
  return s.length % 2 ? s[m]! : Math.round((s[m - 1]! + s[m]!) / 2)
}

function names(xs: string[]): string {
  return xs.length <= 1 ? (xs[0] ?? '') : `${xs.slice(0, -1).join(', ')} and ${xs[xs.length - 1]}`
}

/**
 * The sentence Indexers opens with (v0.3.3): what is failing and why, what
 * is resting and until when, and how the rest answer.
 * "Breakwater is resting until 14:20 (rate limited). The other 3 answer in about 340 ms."
 */
export function indexersLede(list: Indexer[], c: Clock): string {
  if (list.length === 0) return 'No indexers yet. Add one so searches have somewhere to look.'
  const at = (ms: number) => formatClock(ms, c.tz, c.clock24)
  const parts: string[] = []
  const failing = list.filter((ix) => trouble(ix) === 'failing')
  const resting = list.filter((ix) => trouble(ix) === 'resting')
  for (const ix of failing) {
    const st = ix.status
    const why =
      st.state === 'needs_you'
        ? st.reason === 'captcha'
          ? 'wants a captcha answered: paste a fresh cookie'
          : st.reason === 'auth'
            ? 'refused its API key'
            : 'refused the sign-in'
        : st.lastError
          ? `is failing: ${st.lastError.replace(/\.$/, '')}`
          : 'is failing'
    parts.push(`${ix.name} ${why}.`)
  }
  for (const ix of resting) {
    const st = ix.status
    const until = st.state === 'limited' ? st.limitResetAt : st.disabledUntil
    const why =
      st.state === 'limited'
        ? 'its hourly limit is used'
        : st.reason === 'rate_limited'
          ? 'it asked to slow down'
          : st.reason === 'challenge'
            ? 'its browser challenge failed'
            : st.failures > 1
              ? `after ${st.failures} failures in a row`
              : 'after a failure'
    parts.push(`${ix.name} is resting until ${until ? at(until) : 'later'} (${why}).`)
  }
  const off = list.filter((ix) => !ix.enabled)
  const fine = list.filter((ix) => ix.enabled && !trouble(ix))
  const ms = median(fine.filter((ix) => ix.status.avgMs > 0).map((ix) => ix.status.avgMs))
  if (fine.length) {
    const who =
      fine.length === 1
        ? fine[0]!.name
        : failing.length || resting.length
          ? `The other ${fine.length}`
          : `All ${fine.length}`
    const verb = fine.length === 1 ? 'answers' : 'answer'
    parts.push(ms ? `${who} ${verb} in about ${formatMs(ms)}.` : `${who} ${verb}.`)
  }
  if (off.length)
    parts.push(`${names(off.map((i) => i.name))} ${off.length === 1 ? 'is' : 'are'} switched off.`)
  return parts.join(' ')
}

/** A definition's sign-in in words, not the definition's code word (v0.3.3). */
export function signInWords(login: string): string {
  switch (login) {
    case 'none':
    case '':
      return 'None'
    case 'cookie':
      return 'Cookie'
    case 'post':
    case 'form':
    case 'get':
      return 'Username and password'
    case 'oneurl':
      return 'A private link'
  }
  return login
}
