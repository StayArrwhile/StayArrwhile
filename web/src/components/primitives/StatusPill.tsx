import type { ReactNode } from 'react'
import { cx, toneBorder, toneSymbol, toneText, type Tone } from './cx'

export interface StatusPillProps {
  tone: Tone
  /** The word(s). Never leave a status to colour alone. */
  children: ReactNode
  /** Override the symbol (e.g. ✓ for "test passed", ◆ for "admin"). */
  symbol?: string
  className?: string
  /** Use role="status" when the pill updates live. */
  live?: boolean
}

/** Status pill: 2 px radius, 1 px border in the status colour, symbol + word. */
export function StatusPill({ tone, children, symbol, className, live }: StatusPillProps) {
  return (
    <span
      role={live ? 'status' : undefined}
      className={cx(
        // v0.2.4: a long pill may wrap on a phone rather than push the page wider.
        'inline-flex max-w-full items-center gap-1.5 whitespace-nowrap rounded-sm border px-[7px] py-[3px] max-phone:whitespace-normal',
        'font-mono text-[11px] font-semibold uppercase tracking-[0.06em]',
        toneBorder[tone],
        toneText[tone],
        className,
      )}
    >
      <span aria-hidden="true">{symbol ?? toneSymbol[tone]}</span>
      <span>{children}</span>
    </span>
  )
}

/**
 * Inline status text (no border), e.g. "● Saved 10:41": a symbol and words in
 * the reading font, sentence case (v0.3.3, the design review; it was mono
 * capitals).
 */
export function StatusText({ tone, children, symbol, className }: StatusPillProps) {
  return (
    <span className={cx('font-sans text-sm font-semibold', toneText[tone], className)}>
      <span aria-hidden="true">{symbol ?? toneSymbol[tone]} </span>
      {children}
    </span>
  )
}
