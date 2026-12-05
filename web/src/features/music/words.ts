import type { Tone } from '@/components/primitives'

/** Server tones → primitive tones. */
export const musicTone: Record<string, Tone> = {
  ok: 'ok',
  warn: 'warn',
  teal: 'progress',
  muted: 'idle',
  error: 'error',
  brass: 'brass',
}

/** A server tone as a primitive tone (muted when unknown). */
export function toneOf(t: string): Tone {
  return musicTone[t] ?? 'idle'
}

/** Splits "● FLAC 24/96" into its symbol and words (pills add the symbol). */
export function splitTag(tag: string): { symbol: string; text: string } {
  const [first, ...rest] = tag.split(' ')
  if (first && /^[●◐○▲✕◷◆✓]$/u.test(first)) return { symbol: first, text: rest.join(' ') }
  return { symbol: '', text: tag }
}

/** Release types in words. */
export const typeWord: Record<string, string> = {
  album: 'album',
  ep: 'EP',
  single: 'single',
  broadcast: 'broadcast',
  other: 'other',
}
