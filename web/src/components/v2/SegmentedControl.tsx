import type { ReactNode } from 'react'
import { cx } from '@/components/primitives'

export interface Segment<V extends string = string> {
  value: V
  /** What it says. */
  label: string
  /** Its accessible name, when that should say more ("Dense table" for "Table"). */
  name?: string
  /** With `renderLink`: where it goes. */
  href?: string
}

export interface SegmentLinkProps {
  className: string
  'aria-current'?: 'page'
}

export interface SegmentedControlProps<V extends string = string> {
  /** Names the group ("View", "Films or series"). */
  label: string
  items: Segment<V>[]
  value: V
  /** Buttons: pressed when chosen. */
  onChange?: (value: V) => void
  /**
   * Links instead of buttons: a nav between addresses (Films · Series ·
   * Music, Indexers · Indexer settings). The current one carries
   * aria-current="page".
   */
  renderLink?: (item: Segment<V>, props: SegmentLinkProps, children: ReactNode) => ReactNode
  /** Fill the width it is given (a phone's Films · Series · Music). */
  fill?: boolean
  className?: string
}

const seg = (on: boolean) =>
  cx(
    'flex min-h-11 min-w-11 flex-1 items-center justify-center whitespace-nowrap rounded-chip border-0 px-3.5 font-sans text-sm font-semibold no-underline phone:min-h-10',
    'transition-colors duration-[var(--dur-quick)]',
    on
      ? 'bg-panel-active text-text shadow-[inset_0_-2px_0_var(--brass)] hover:text-text'
      : 'bg-transparent text-text-2 hover:text-text',
  )

/**
 * A segmented control (version 2): a few choices side by side, the chosen
 * one marked by a brass underline as well as its surface, never colour
 * alone. Buttons (aria-pressed) for a choice on the page; links
 * (aria-current) when each choice has its own address.
 */
export function SegmentedControl<V extends string = string>({
  label,
  items,
  value,
  onChange,
  renderLink,
  fill,
  className,
}: SegmentedControlProps<V>) {
  const box = cx(
    'gap-[2px] rounded-control border border-line bg-panel p-[3px]',
    fill ? 'flex w-full' : 'inline-flex',
    className,
  )
  if (renderLink) {
    return (
      <nav aria-label={label} className={box}>
        {items.map((it) => (
          <span key={it.value} className="contents">
            {renderLink(
              it,
              { className: seg(it.value === value), 'aria-current': it.value === value ? 'page' : undefined },
              it.label,
            )}
          </span>
        ))}
      </nav>
    )
  }
  return (
    <div role="group" aria-label={label} className={box}>
      {items.map((it) => (
        <button
          key={it.value}
          type="button"
          aria-pressed={it.value === value}
          aria-label={it.name}
          onClick={() => onChange?.(it.value)}
          className={seg(it.value === value)}
        >
          {it.label}
        </button>
      ))}
    </div>
  )
}
