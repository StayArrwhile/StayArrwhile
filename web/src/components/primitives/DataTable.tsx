import { useMemo, useState, type ReactNode } from 'react'
import { cx } from './cx'

import { ariaSort, nextSort, sortRows, type SortDir, type SortState } from './sorting'

export type { SortDir, SortState }

export interface Column<T> {
  key: string
  header: ReactNode
  /** Visually hidden header text (for action columns). */
  srHeader?: boolean
  align?: 'left' | 'right' | 'center'
  /** Numbers in mono, right-aligned. */
  numeric?: boolean
  className?: string
  render: (row: T) => ReactNode
  /**
   * Makes the heading a sort button (field-notes item 19). The value rows
   * sort by; when the table is sorted on the server, any function will do.
   */
  sort?: (row: T) => string | number | null | undefined
  /** The direction a first click sorts in (default: asc). */
  sortFirst?: SortDir
}

export interface DataTableProps<T> {
  caption: string
  /** Show the caption visually (default: screen readers only). */
  showCaption?: boolean
  columns: Column<T>[]
  rows: T[]
  rowKey: (row: T) => string | number
  minWidth?: number
  empty?: ReactNode
  loading?: boolean
  /** Tighter cell padding for wide instrument tables (Indexers). */
  dense?: boolean
  className?: string
  /** The sort, when the page keeps it (in the address, say). */
  sort?: SortState | null
  onSortChange?: (s: SortState) => void
  /** The rows already come sorted (from the server): don't sort them here. */
  sortedRows?: boolean
}

/**
 * A sortable column heading: a real button inside the <th>, with a visible
 * ▲/▼ and the direction in words for screen readers. Used by DataTable and
 * by the virtualised Films table, which has its own grid markup.
 */
export function SortHeading({
  label,
  active,
  dir,
  onClick,
  align,
}: {
  label: ReactNode
  active: boolean
  dir?: SortDir
  onClick: () => void
  align?: 'left' | 'right' | 'center'
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={cx(
        '-mx-1.5 inline-flex min-h-11 cursor-pointer items-center gap-1.5 rounded-sm border-0 bg-transparent px-1.5 font-sans text-xs font-semibold tracking-[inherit] hover:text-text phone:min-h-10',
        active ? 'text-text' : 'text-muted',
        align === 'right' && 'flex-row-reverse',
      )}
    >
      <span>{label}</span>
      <span
        aria-hidden="true"
        className={cx('text-[10px]', active ? 'text-brass-light' : 'text-line-strong')}
      >
        {active ? (dir === 'asc' ? '▲' : '▼') : '↕'}
      </span>
      {active ? <span className="sr-only">, sorted {dir === 'asc' ? 'ascending' : 'descending'}</span> : null}
    </button>
  )
}

/**
 * Data table: --panel background, sentence-case headers (calmed in v0.3.3), --line row rules,
 * numbers right-aligned in mono, horizontal scroll on narrow screens. Columns
 * with `sort` get heading buttons; the sort is the table's own unless the
 * page passes `sort` and `onSortChange` (to keep it in the address).
 */
export function DataTable<T>({
  caption,
  showCaption,
  columns,
  rows,
  rowKey,
  minWidth = 760,
  empty,
  loading,
  dense,
  className,
  sort,
  onSortChange,
  sortedRows,
}: DataTableProps<T>) {
  const pad = dense ? 'px-2.5' : 'px-4'
  const [own, setOwn] = useState<SortState | null>(null)
  const current = sort !== undefined ? sort : own
  const setSort = (s: SortState) => (onSortChange ? onSortChange(s) : setOwn(s))
  const shown = useMemo(() => {
    const col = current ? columns.find((c) => c.key === current.key && c.sort) : undefined
    if (!col?.sort || !current || sortedRows) return rows
    return sortRows(rows, col.sort, current.dir)
  }, [rows, columns, current, sortedRows])
  return (
    // The wrapper scrolls sideways on narrow screens, so keyboard users can
    // focus it to scroll (axe scrollable-region-focusable).
    <div
      role="region"
      aria-label={caption}
      tabIndex={0}
      className={cx('relative overflow-x-auto rounded-md border border-line bg-panel', className)}
    >
      <table className="w-full border-collapse text-sm" style={{ minWidth }} aria-busy={loading || undefined}>
        <caption className={showCaption ? 't-label px-4 pt-3 text-left' : 'sr-only'}>{caption}</caption>
        <thead>
          <tr className="text-left font-sans text-xs font-semibold tracking-[0.02em] text-text-2">
            {columns.map((c) => {
              const active = !!c.sort && current?.key === c.key
              const align = c.numeric ? 'right' : c.align
              return (
                <th
                  key={c.key}
                  scope="col"
                  aria-sort={c.sort ? ariaSort(active, current?.dir) : undefined}
                  className={cx(
                    'border-b border-line font-medium',
                    c.sort ? 'py-1' : 'py-3',
                    pad,
                    align === 'right' && 'text-right',
                    c.align === 'center' && 'text-center',
                  )}
                >
                  {c.srHeader ? (
                    <span className="sr-only">{c.header}</span>
                  ) : c.sort ? (
                    <SortHeading
                      label={c.header}
                      active={active}
                      dir={current?.dir}
                      align={align}
                      onClick={() => setSort(nextSort(current, c.key, c.sortFirst))}
                    />
                  ) : (
                    c.header
                  )}
                </th>
              )
            })}
          </tr>
        </thead>
        <tbody>
          {loading ? (
            <tr>
              <td colSpan={columns.length} className="px-4 py-6 text-sm text-text-2">
                <span aria-hidden="true">◐ </span>Loading…
              </td>
            </tr>
          ) : shown.length === 0 ? (
            <tr>
              <td colSpan={columns.length} className="px-4 py-6 text-sm text-text-2">
                {empty ?? 'Nothing here yet.'}
              </td>
            </tr>
          ) : (
            shown.map((row) => (
              <tr key={rowKey(row)}>
                {columns.map((c) => (
                  <td
                    key={c.key}
                    className={cx(
                      'border-b border-row-rule py-2.5 align-middle',
                      pad,
                      c.numeric && 'tabular text-right font-mono text-[13px]',
                      c.align === 'right' && 'text-right',
                      c.align === 'center' && 'text-center',
                      c.className,
                    )}
                  >
                    {c.render(row)}
                  </td>
                ))}
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  )
}
