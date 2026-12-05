import { cx } from './cx'

export type ButtonVariant =
  'primary' | 'secondary' | 'quiet' | 'danger' | 'outline-brass' | 'play' | 'onart' | 'ghost'
export type ButtonSize = 'sm' | 'md' | 'lg'

const base =
  'inline-flex items-center justify-center gap-2 font-sans whitespace-nowrap no-underline transition-colors ' +
  'disabled:opacity-60 aria-disabled:opacity-60'

const variants: Record<ButtonVariant, string> = {
  primary: 'bg-brass text-brass-ink font-bold border border-brass hover:bg-brass-light hover:text-brass-ink',
  secondary:
    'bg-panel text-text font-semibold border border-line-strong hover:bg-panel-active hover:text-text',
  quiet:
    'bg-panel-active text-text font-semibold border border-line-strong hover:border-text-2 hover:text-text',
  danger:
    'bg-transparent text-error-text font-semibold border border-error-edge hover:border-error hover:text-error-text',
  'outline-brass':
    'bg-transparent text-brass-light font-bold border border-brass hover:bg-panel-active hover:text-brass-light',
  // v0.2.6 (field notes 53): Play on Plex / in Jellyfin. Cream, never the
  // accent, so "watch it" never looks like Add ("get it").
  play:
    'bg-play text-play-ink font-bold border border-play hover:bg-play-light hover:border-play-light hover:text-play-ink ' +
    'active:bg-play-press active:border-play-press',
  // Version 2 (v0.3.0). On artwork: the strong scrim, so the words read on any
  // picture. Ghost: no box until it is pointed at (a quiet second action).
  onart:
    'bg-scrim-strong text-text font-semibold border border-line-on-hero hover:border-line-on-hero-strong hover:text-text',
  ghost:
    'bg-transparent text-text-2 font-semibold border border-transparent hover:bg-panel-active hover:text-text',
}

const sizes: Record<ButtonSize, string> = {
  // v0.2.4: 44 px on a phone, 40 from 640 px (DESIGN-SYSTEM §8).
  sm: 'min-h-11 min-w-11 px-3.5 text-[13px] phone:min-h-10 phone:min-w-10',
  md: 'min-h-11 min-w-11 px-4 text-sm',
  lg: 'min-h-12 px-[22px] text-[15px]',
}

/** Class list for anything that should look like a button (links included). */
export function buttonClass(variant: ButtonVariant = 'secondary', size: ButtonSize = 'md', extra?: string) {
  // D2's 4 px corners unless the caller asks for version 2's (rounded-control).
  const round = extra && /(^|\s)rounded-/.test(extra) ? undefined : 'rounded-md'
  return cx(base, round, variants[variant], sizes[size], extra)
}
