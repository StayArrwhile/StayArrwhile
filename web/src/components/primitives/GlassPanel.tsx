import type { AllHTMLAttributes, HTMLAttributes } from 'react'
import { cx } from './cx'

export interface GlassPanelProps extends AllHTMLAttributes<HTMLElement> {
  as?: 'div' | 'section' | 'aside' | 'form' | 'dl' | 'ul'
  padded?: boolean
}

/** Dark glass panel for instruments laid over artwork: --glass with a hairline, no heavy blur. */
export function GlassPanel({ as: Tag = 'div', padded = true, className, ...rest }: GlassPanelProps) {
  return (
    <Tag
      className={cx('rounded-md border border-line-on-hero bg-glass', padded && 'p-4', className)}
      {...(rest as HTMLAttributes<HTMLElement>)}
    />
  )
}

/** Solid panel for admin pages (hairline grid look). */
export function Panel({ as: Tag = 'section', padded = true, className, ...rest }: GlassPanelProps) {
  return (
    <Tag
      className={cx('rounded-md border border-line bg-panel', padded && 'p-[22px]', className)}
      {...(rest as HTMLAttributes<HTMLElement>)}
    />
  )
}

/** A 1 px hairline grid: children sit on --panel with --line seams instead of shadows. */
export function HairlineGrid({ className, ...rest }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      className={cx('grid gap-px overflow-hidden rounded-md border border-line bg-line', className)}
      {...rest}
    />
  )
}
