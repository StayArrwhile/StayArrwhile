import type { Schemas } from '@/api/client'
import type { Tone } from '@/components/primitives'

export const toneOf: Record<Schemas['MigrateTone'], Tone> = {
  ok: 'ok',
  warn: 'warn',
  brass: 'brass',
  teal: 'progress',
  muted: 'idle',
  err: 'error',
}

export const appStatus: Record<Schemas['MigrateAppStatus'], { tone: Tone; word: string; symbol: string }> = {
  connected: { tone: 'ok', word: 'Connected', symbol: '●' },
  'needs-key': { tone: 'warn', word: 'Needs API key', symbol: '▲' },
  'not-found': { tone: 'idle', word: 'Not found', symbol: '○' },
  'wrong-app': { tone: 'warn', word: 'Wrong app', symbol: '▲' },
  error: { tone: 'error', word: 'Problem', symbol: '✕' },
  skipped: { tone: 'idle', word: 'Left out', symbol: '○' },
}

/** "192.0.2.20:7878" from a URL. */
export function hostPort(url: string) {
  try {
    return new URL(url).host
  } catch {
    return url
  }
}

/** "v5.14" from "5.14.0.9383"; Bazarr reports "v1.4.5". */
export function shortVersion(v: string) {
  const parts = v.replace(/^v/, '').split('.')
  return parts.length ? `v${parts.slice(0, 2).join('.')}` : ''
}
