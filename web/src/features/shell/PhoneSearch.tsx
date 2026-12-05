import { SearchIcon } from '@/components/primitives'
import { useShell } from './ShellContext'

/**
 * Search you can see on a phone (v0.4.0, item 71): on a phone the bar's
 * search is a bare magnifier, so Discover, Home and the library start
 * with a field that opens the same search (the palette; Ctrl K on a
 * computer). From 640 px the bar's own Search box shows instead.
 */
export function PhoneSearch() {
  const { openPalette } = useShell()
  return (
    <button
      type="button"
      onClick={openPalette}
      aria-haspopup="dialog"
      className="flex min-h-11 w-full items-center gap-2.5 rounded-control border border-line-strong bg-panel px-3.5 text-left font-sans text-[15px] text-text-2 hover:text-text phone:hidden"
    >
      <SearchIcon size={18} />
      <span>Search films, series and people</span>
    </button>
  )
}
