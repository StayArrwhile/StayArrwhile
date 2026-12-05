import { Tabs as RadixTabs } from 'radix-ui'
import type { ReactNode } from 'react'
import { cx } from './cx'

export interface TabItem {
  value: string
  label: ReactNode
  content: ReactNode
}

export interface TabsProps {
  items: TabItem[]
  value?: string
  defaultValue?: string
  onValueChange?: (v: string) => void
  label: string
  className?: string
}

/** Underline tabs (Radix: arrow keys move between tabs). */
export function Tabs({ items, value, defaultValue, onValueChange, label, className }: TabsProps) {
  return (
    <RadixTabs.Root
      value={value}
      defaultValue={defaultValue ?? items[0]?.value}
      onValueChange={onValueChange}
      className={cx('flex flex-col gap-4', className)}
    >
      <RadixTabs.List aria-label={label} className="flex gap-2 border-b border-line phone:gap-1">
        {items.map((t) => (
          <RadixTabs.Trigger
            key={t.value}
            value={t.value}
            className={cx(
              '-mb-px min-h-11 min-w-11 border-0 border-b-2 border-transparent bg-transparent px-3 font-sans text-sm font-medium text-text-2',
              'data-[state=active]:border-brass data-[state=active]:font-bold data-[state=active]:text-text',
            )}
          >
            {t.label}
          </RadixTabs.Trigger>
        ))}
      </RadixTabs.List>
      {items.map((t) => (
        <RadixTabs.Content key={t.value} value={t.value}>
          {t.content}
        </RadixTabs.Content>
      ))}
    </RadixTabs.Root>
  )
}

export interface SegmentedNavItem {
  label: string
  href: string
  current?: boolean
}

/** Segmented navigation bar (the settings sub-nav): links, with aria-current. */
export function SegmentedNav({
  items,
  label,
  renderLink,
}: {
  items: SegmentedNavItem[]
  label: string
  /** Lets the router supply its <Link>. */
  renderLink?: (item: SegmentedNavItem, className: string, children: ReactNode) => ReactNode
}) {
  return (
    <nav
      aria-label={label}
      className="flex flex-wrap gap-px overflow-hidden rounded-md border border-line bg-line"
    >
      {items.map((it) => {
        const cls = cx(
          'flex min-h-11 flex-auto items-center justify-center gap-2 whitespace-nowrap px-4 text-sm no-underline',
          it.current
            ? 'bg-panel-active font-bold text-text hover:text-text'
            : 'bg-panel font-medium text-text-2 hover:text-text',
        )
        const children = (
          <>
            <span
              aria-hidden="true"
              className={cx(
                'h-1.5 w-1.5 rounded-full border',
                it.current ? 'border-brass bg-brass' : 'border-line-strong',
              )}
            />
            {it.label}
          </>
        )
        return renderLink ? (
          <span key={it.href} className="contents">
            {renderLink(it, cls, children)}
          </span>
        ) : (
          <a key={it.href} href={it.href} aria-current={it.current ? 'page' : undefined} className={cls}>
            {children}
          </a>
        )
      })}
    </nav>
  )
}
