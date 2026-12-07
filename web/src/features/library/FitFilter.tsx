import { cx } from '@/components/primitives'
import { choiceCls } from './FilterSheet'

/**
 * The Films and Series filter for files that don't fit their profile
 * (v0.4.5): one toggle in the Filters sheet, with how many. Owners and
 * admins only; the count is left out until it is known.
 */
export function FitToggle({
  on,
  count,
  noun,
  onChange,
}: {
  on: boolean
  count?: number
  /** "films", "series". */
  noun: string
  onChange: (on: boolean) => void
}) {
  return (
    <div role="group" aria-label="Fits its profile" className="flex flex-wrap gap-1.5">
      <button type="button" aria-pressed={on} className={choiceCls(on)} onClick={() => onChange(!on)}>
        <span aria-hidden="true">▲ </span>Doesn&apos;t fit
        {count !== undefined ? (
          <span className={cx('text-xs font-medium', on ? 'text-brass-ink' : 'text-text-2')}>
            <span className="sr-only">, </span>
            {count}
            <span className="sr-only"> {noun}</span>
          </span>
        ) : null}
      </button>
    </div>
  )
}
