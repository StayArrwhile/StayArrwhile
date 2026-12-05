/** Join class names, skipping falsy values. */
export function cx(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(' ')
}

/** Status tones shared by pills, dials and progress. Colour is never alone: see StatusPill. */
export type Tone = 'ok' | 'progress' | 'idle' | 'warn' | 'error' | 'brass'

export const toneVar: Record<Tone, string> = {
  ok: 'var(--ok)',
  progress: 'var(--teal)',
  idle: 'var(--muted)',
  warn: 'var(--warn)',
  error: 'var(--error)',
  brass: 'var(--brass)',
}

export const toneText: Record<Tone, string> = {
  ok: 'text-ok',
  progress: 'text-teal',
  idle: 'text-text-2',
  warn: 'text-warn',
  error: 'text-error-text',
  brass: 'text-brass',
}

export const toneBorder: Record<Tone, string> = {
  ok: 'border-ok',
  progress: 'border-teal',
  idle: 'border-text-2',
  warn: 'border-warn',
  error: 'border-error',
  brass: 'border-brass',
}

/** The symbol that accompanies each status (DESIGN-SYSTEM §1). */
export const toneSymbol: Record<Tone, string> = {
  ok: '●',
  progress: '◐',
  idle: '○',
  warn: '▲',
  error: '✕',
  brass: '◆',
}
