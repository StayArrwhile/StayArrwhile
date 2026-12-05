import { useCallback, useState } from 'react'

/** How a library page is laid out: rows (the default), the poster grid or the dense table. */
export type LibraryView = 'rows' | 'grid' | 'table'
type ListView = 'grid' | 'table'

function read<T extends string>(key: string, allowed: readonly T[], fallback: T): T {
  try {
    const v = window.localStorage.getItem(key)
    return (allowed as readonly string[]).includes(v ?? '') ? (v as T) : fallback
  } catch {
    return fallback
  }
}

function write(key: string, value: string) {
  try {
    window.localStorage.setItem(key, value)
  } catch {
    // A private window: the view just isn't remembered.
  }
}

/**
 * The view of a library page (v0.3.0), remembered in this browser.
 *
 * - Rows is the default. (The key is new, so a browser that remembered
 *   v0.2's grid starts in Rows like everyone else.)
 * - Only the switch changes what is remembered. A filter, a sort or a
 *   state in the address (`filtering`) shows the list (the grid, or the
 *   table if that was the list last used) without overwriting a remembered
 *   Rows: clear the filters, or go Back, and Rows is there again.
 */
export function useLibraryView(kind: 'films' | 'series' | 'music', filtering: boolean) {
  const key = `stayarr.library.${kind}.view`
  const [remembered, setRemembered] = useState<LibraryView>(() =>
    read(key, ['rows', 'grid', 'table'] as const, 'rows'),
  )
  const [list, setList] = useState<ListView>(() => read(`${key}.list`, ['grid', 'table'] as const, 'grid'))
  const shown: LibraryView = remembered !== 'rows' ? remembered : filtering ? list : 'rows'
  const choose = useCallback(
    (v: LibraryView) => {
      setRemembered(v)
      write(key, v)
      if (v !== 'rows') {
        setList(v)
        write(`${key}.list`, v)
      }
    },
    [key],
  )
  return { shown, remembered, choose }
}
