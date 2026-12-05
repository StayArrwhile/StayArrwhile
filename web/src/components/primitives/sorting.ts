/** Sorting for tables (field-notes item 19). */
export type SortDir = 'asc' | 'desc'

/** Which column a table is sorted by, and which way. */
export interface SortState {
  key: string
  dir: SortDir
}

/** Sorts rows by a column's value: numbers by size, words naturally,
 * empty values last whichever way. Stable. */
export function sortRows<T>(
  rows: T[],
  value: (row: T) => string | number | null | undefined,
  dir: SortDir,
): T[] {
  const sign = dir === 'asc' ? 1 : -1
  const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })
  return rows
    .map((row, i) => ({ row, i, v: value(row) }))
    .sort((a, b) => {
      const ae = a.v === null || a.v === undefined || a.v === ''
      const be = b.v === null || b.v === undefined || b.v === ''
      if (ae || be) return ae === be ? a.i - b.i : ae ? 1 : -1
      const c =
        typeof a.v === 'number' && typeof b.v === 'number'
          ? a.v - b.v
          : collator.compare(String(a.v), String(b.v))
      return c === 0 ? a.i - b.i : c * sign
    })
    .map((x) => x.row)
}

/** The next sort after clicking a heading: the other way if it is the
 * sorted column, else the column's first direction. */
export function nextSort(
  current: SortState | null | undefined,
  key: string,
  first: SortDir = 'asc',
): SortState {
  if (current?.key === key) return { key, dir: current.dir === 'asc' ? 'desc' : 'asc' }
  return { key, dir: first }
}

/** aria-sort for a heading (only the sorted column carries it). */
export function ariaSort(active: boolean, dir?: SortDir): 'ascending' | 'descending' | undefined {
  if (!active) return undefined
  return dir === 'asc' ? 'ascending' : 'descending'
}
