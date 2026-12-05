import { Dialog } from 'radix-ui'
import { useState, type ReactNode } from 'react'
import { buttonClass, CloseIcon, cx } from '@/components/primitives'
import { useIsPhone } from './useIsPhone'

/**
 * The filter row of Films, Series and Music.
 *
 * From 640 px it is the row it always was. On a phone (v0.2.4) the row
 * folds into one "Filters" button that says how many filters are on and
 * opens a sheet from the bottom (a Radix dialog: focus moves in and back,
 * Escape closes it). The filters live in the page's state, so they are
 * kept when the sheet closes and the list behind it follows each change.
 * Before, the filters took a whole phone screen above the first poster.
 */
export function FilterBar({
  active,
  onClear,
  result,
  bare,
  children,
}: {
  /** How many filters are on (the sort and the view don't count). */
  active: number
  /** Turns every filter off. */
  onClear: () => void
  /** What the filters find, for the sheet's close button ("Show 42 films"). */
  result: string
  /** From 640 px, no rules above and below (Music's lighter row). */
  bare?: boolean
  children: ReactNode
}) {
  const phone = useIsPhone()
  const [open, setOpen] = useState(false)
  if (!phone) {
    return (
      <div className={cx('flex flex-wrap items-end gap-x-4 gap-y-3', !bare && 'border-y border-line py-3.5')}>
        {children}
      </div>
    )
  }
  return (
    <div className="flex items-center gap-3 border-y border-line py-3">
      <Dialog.Root open={open} onOpenChange={setOpen}>
        <Dialog.Trigger
          aria-label={active ? `Filters, ${active} on` : 'Filters'}
          className={buttonClass(active ? 'outline-brass' : 'secondary', 'md', 'gap-2.5')}
        >
          <svg
            aria-hidden="true"
            width="16"
            height="16"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="2"
            strokeLinecap="round"
          >
            <path d="M4 6h16M7 12h10M10 18h4" />
          </svg>
          Filters
          {active ? (
            <span className="rounded-full bg-brass px-2 font-mono text-xs font-bold leading-5 text-brass-ink">
              {active}
            </span>
          ) : null}
        </Dialog.Trigger>
        {active ? (
          <button type="button" onClick={onClear} className={buttonClass('quiet', 'md')}>
            Clear
          </button>
        ) : null}
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
          <Dialog.Content
            aria-describedby={undefined}
            className={cx(
              'fixed inset-x-0 bottom-0 z-50 flex max-h-[88vh] flex-col rounded-t-lg border-t border-line-strong bg-panel outline-none',
              'pb-[env(safe-area-inset-bottom)]',
            )}
          >
            <div className="flex items-center justify-between gap-3 border-b border-line px-4 py-2">
              <Dialog.Title className="type-section m-0">Filters</Dialog.Title>
              <Dialog.Close
                aria-label="Close filters"
                className="flex h-11 w-11 items-center justify-center rounded-md border-0 bg-transparent text-text-2 hover:text-text"
              >
                <CloseIcon />
              </Dialog.Close>
            </div>
            {/* Inputs and lists fill the sheet's width, at phone target size. */}
            <div className="flex flex-col gap-4 overflow-y-auto px-4 py-4 [&_input]:h-11 [&_input]:w-full [&_button]:min-h-11 [&_select]:h-11 [&_select]:w-full">
              {children}
            </div>
            <div className="flex gap-3 border-t border-line px-4 py-3">
              <button
                type="button"
                disabled={!active}
                onClick={onClear}
                className={buttonClass('secondary', 'md', 'flex-1')}
              >
                Clear all
              </button>
              <Dialog.Close className={buttonClass('primary', 'md', 'flex-[2]')}>{result}</Dialog.Close>
            </div>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </div>
  )
}
