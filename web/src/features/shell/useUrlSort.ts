import { useNavigate, useSearch } from '@tanstack/react-router'
import { useCallback } from 'react'
import type { SortDir, SortState } from '@/components/primitives'

/**
 * A list's sort, kept in the address as ?sort=<column>&dir=asc|desc so it
 * survives a reload and can be linked (field-notes item 19). Clicking a
 * heading and picking from a Sort menu both go through it, so they agree.
 * A second table on the same page gives a `prefix` and keeps its own
 * (?defSort=…&defDir=…), so sorting one doesn't sort the other (137 W1-17).
 */
export function useUrlSort(
  fallback: SortState | null = null,
  /** The direction a sort starts in when the address names no direction. */
  first: (key: string) => SortDir = () => 'asc',
  prefix = '',
): [SortState | null, (s: SortState) => void] {
  const sortKey = prefix ? `${prefix}Sort` : 'sort'
  const dirKey = prefix ? `${prefix}Dir` : 'dir'
  const search = useSearch({ strict: false }) as Record<string, string | undefined>
  const navigate = useNavigate()
  const by = search[sortKey]
  const dir = search[dirKey] === 'asc' || search[dirKey] === 'desc' ? (search[dirKey] as SortDir) : undefined
  const sort: SortState | null = by ? { key: by, dir: dir ?? first(by) } : fallback
  const setSort = useCallback(
    (s: SortState) =>
      void navigate({
        to: '.',
        search: (prev: Record<string, unknown>) => ({ ...prev, [sortKey]: s.key, [dirKey]: s.dir }),
        replace: true,
        resetScroll: false,
      }),
    [navigate, sortKey, dirKey],
  )
  return [sort, setSort]
}
