import type { CSSProperties, ReactNode } from 'react'
import { cx } from '@/components/primitives'

type Cols = 1 | 2 | 3 | 4
type Breakpoint = 'base' | 'sm' | 'phone' | 'tablet' | 'wide' | 'lg' | 'bar' | 'xl'

// Written out whole so Tailwind finds every class.
const COLS: Record<Breakpoint, Record<Cols, string>> = {
  base: { 1: '[--dg-cols:1]', 2: '[--dg-cols:2]', 3: '[--dg-cols:3]', 4: '[--dg-cols:4]' },
  sm: { 1: 'sm:[--dg-cols:1]', 2: 'sm:[--dg-cols:2]', 3: 'sm:[--dg-cols:3]', 4: 'sm:[--dg-cols:4]' },
  phone: {
    1: 'phone:[--dg-cols:1]',
    2: 'phone:[--dg-cols:2]',
    3: 'phone:[--dg-cols:3]',
    4: 'phone:[--dg-cols:4]',
  },
  tablet: {
    1: 'tablet:[--dg-cols:1]',
    2: 'tablet:[--dg-cols:2]',
    3: 'tablet:[--dg-cols:3]',
    4: 'tablet:[--dg-cols:4]',
  },
  wide: {
    1: 'wide:[--dg-cols:1]',
    2: 'wide:[--dg-cols:2]',
    3: 'wide:[--dg-cols:3]',
    4: 'wide:[--dg-cols:4]',
  },
  lg: { 1: 'lg:[--dg-cols:1]', 2: 'lg:[--dg-cols:2]', 3: 'lg:[--dg-cols:3]', 4: 'lg:[--dg-cols:4]' },
  bar: { 1: 'bar:[--dg-cols:1]', 2: 'bar:[--dg-cols:2]', 3: 'bar:[--dg-cols:3]', 4: 'bar:[--dg-cols:4]' },
  xl: { 1: 'xl:[--dg-cols:1]', 2: 'xl:[--dg-cols:2]', 3: 'xl:[--dg-cols:3]', 4: 'xl:[--dg-cols:4]' },
}

/**
 * Cells set apart by hairlines (field notes item 99), in place of the old
 * `gap-px bg-line` trick, whose empty cells showed as divider-coloured boxes.
 *
 * Each direct child is a cell and draws its own top and left hairline; the
 * frame clips the outer ones. Cells grow to fill their row, so a last row
 * with fewer cells than columns (one media server of a two-column grid, the
 * odd last card) spans it: there is never an empty cell. `cols` gives the
 * number of columns from each breakpoint up (one by default).
 */
export function DividedGrid({
  as: Tag = 'div',
  cols = {},
  rounded = 'card',
  edge = 'line',
  minCell,
  className,
  style,
  children,
  ...rest
}: {
  as?: 'div' | 'ul' | 'ol' | 'dl' | 'section' | 'span'
  cols?: Partial<Record<Breakpoint, Cols>>
  rounded?: 'card' | 'md'
  /** The frame's colour: a danger zone's is the error edge. */
  edge?: 'line' | 'error'
  /** A cell is never narrower than this ("170px"): fewer columns fit, the way auto-fit did. */
  minCell?: string
  className?: string
  style?: CSSProperties
  children: ReactNode
  'aria-label'?: string
  'aria-labelledby'?: string
  'data-testid'?: string
}) {
  const colClasses = (Object.entries({ base: 1, ...cols }) as Array<[Breakpoint, Cols]>).map(
    ([bp, n]) => COLS[bp][n],
  )
  return (
    <Tag
      {...rest}
      data-divided-grid
      style={minCell ? ({ ...style, '--dg-min': minCell } as CSSProperties) : style}
      className={cx(
        'm-0 flex list-none flex-wrap overflow-hidden border bg-panel p-0',
        edge === 'error' ? 'border-error-edge' : 'border-line',
        rounded === 'card' ? 'rounded-card' : 'rounded-md',
        ...colClasses,
        '[&>*]:-ml-px [&>*]:-mt-px [&>*]:min-w-0 [&>*]:flex-[1_1_min(100%,max(var(--dg-min,0px),calc(100%/var(--dg-cols)_-_1px)))] [&>*]:border-l [&>*]:border-t [&>*]:border-line',
        className,
      )}
    >
      {children}
    </Tag>
  )
}
