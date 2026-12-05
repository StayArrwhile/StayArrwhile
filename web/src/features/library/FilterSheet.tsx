import { useState, type ReactNode } from 'react'
import { buttonClass, CloseIcon, FilterIcon } from '@/components/primitives'
import { Sheet } from '@/components/v2'
import { useIsPhone } from '@/features/shell/useIsPhone'

/** A filter that is on, as a chip beside the Filters button: what it is, and a way to take it off. */
export interface ActiveFilter {
  key: string
  label: string
  onClear: () => void
}

/**
 * Filters (version 2, v0.3.0): the library pages' filter controls fold
 * into one button that opens a sheet, on a computer as well as a phone
 * (v0.2.4 did this for phones only). The button says how many are on,
 * each active one shows as a chip beside it, and the sheet's own button
 * says what the filters find ("Show 42 films"). The filters live in the
 * page's state, so the list behind follows each change and they are kept
 * when the sheet closes; focus returns to the button.
 */
export function FilterSheet({
  active,
  onClear,
  result,
  children,
}: {
  /** The filters that are on (the sort and the view don't count). */
  active: ActiveFilter[]
  /** Turns every filter off. */
  onClear: () => void
  /** What the filters find, for the sheet's close button ("Show 42 films"). */
  result: string
  children: ReactNode
}) {
  const phone = useIsPhone()
  const [open, setOpen] = useState(false)
  const count = active.length
  return (
    <>
      <button
        type="button"
        aria-haspopup="dialog"
        aria-label={count ? `Filters, ${count} on` : 'Filters'}
        onClick={() => setOpen(true)}
        className={buttonClass(count ? 'outline-brass' : 'secondary', 'sm', 'gap-2 rounded-control')}
      >
        <FilterIcon />
        {/* The space keeps "Filters" and the count apart as words, as its name has them. */}
        Filters{' '}
        {count ? (
          <span className="rounded-full bg-brass px-1.5 text-xs font-bold leading-5 text-brass-ink">
            {count}
          </span>
        ) : null}
      </button>
      {active.map((f) => (
        <button
          key={f.key}
          type="button"
          onClick={f.onClear}
          aria-label={`Remove the filter: ${f.label}`}
          className="hidden min-h-10 items-center gap-1.5 rounded-control border border-line-strong bg-panel-active px-2.5 text-[13px] font-semibold text-text hover:border-text-2 phone:inline-flex"
        >
          {f.label}
          <CloseIcon size={14} />
        </button>
      ))}
      <Sheet
        open={open}
        onOpenChange={setOpen}
        title="Filters"
        from={phone ? 'bottom' : 'side'}
        // Fields fill the sheet's width, at phone target size.
        className="flex flex-col gap-4 pt-2 [&_input]:h-11 [&_input]:w-full [&_select]:h-11 [&_select]:w-full"
        footer={
          <>
            <button
              type="button"
              disabled={!count}
              onClick={onClear}
              className={buttonClass('secondary', 'md', 'flex-1 rounded-control')}
            >
              Clear all
            </button>
            <button
              type="button"
              onClick={() => setOpen(false)}
              className={buttonClass('primary', 'md', 'flex-[2] rounded-control')}
            >
              {result}
            </button>
          </>
        }
      >
        {children}
      </Sheet>
    </>
  )
}

/** A labelled field in the sheet or the toolbar: the label above, in the reading font. */
export function FilterField({
  label,
  htmlFor,
  children,
  className,
}: {
  label: string
  htmlFor: string
  children: ReactNode
  className?: string
}) {
  return (
    <div className={'flex flex-col gap-1 ' + (className ?? '')}>
      <label htmlFor={htmlFor} className="t-label">
        {label}
      </label>
      {children}
    </div>
  )
}

/** The look of a select or text field on a version 2 page. */
export const fieldCls =
  'h-11 phone:h-10 rounded-control border border-line-strong bg-panel px-2.5 text-sm text-text placeholder:text-muted'

/** A choice among a few, as chips (the Status filter): pressed when on. */
export const choiceCls = (on: boolean) =>
  'flex min-h-11 phone:min-h-10 items-center gap-2 rounded-control border px-3.5 font-sans text-sm font-semibold ' +
  (on
    ? 'border-brass bg-brass text-brass-ink'
    : 'border-line-strong bg-transparent text-text hover:bg-panel-active')
