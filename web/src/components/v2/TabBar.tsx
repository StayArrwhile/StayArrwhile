import type { ReactNode } from 'react'
import { cx } from '@/components/primitives'
import { Note, plainLink, type NavEntry, type RenderNavLink } from './nav'
import { Sheet } from './Sheet'

/** A tab: a nav entry, plus an optional count over its icon. */
export interface TabEntry extends NavEntry {
  /** A count over the icon, with the words a screen reader hears ("4 at sea"). */
  badge?: { count: number; said: string }
  /** For a tab that opens something (More): whether it is open. */
  expanded?: boolean
}

export interface TabBarProps {
  /** Five at most. */
  items: TabEntry[]
  renderLink?: RenderNavLink
}

const tabCls = (cur: boolean) =>
  cx(
    'relative flex min-h-12 min-w-11 flex-col items-center justify-center gap-1 border-0 bg-transparent p-0 font-sans text-[11.5px] no-underline',
    cur ? 'font-bold text-brass hover:text-brass' : 'font-semibold text-text-2 hover:text-text',
  )

/**
 * Tab bar (version 2): the phone's main navigation, below 640 px. The
 * owner gets Home, Discover, Library, Activity and More; the household
 * gets the pages they are allowed, five at most. The current tab is brass
 * and bold with a bar above it (never colour alone) and aria-current. It
 * grows by the safe-area inset so it clears the home bar.
 */
export function TabBar({ items, renderLink = plainLink }: TabBarProps) {
  if (items.length === 0) return null
  return (
    <nav
      aria-label="Main"
      data-tabbar=""
      className="fixed inset-x-0 bottom-0 z-30 grid auto-cols-fr grid-flow-col border-t border-line bg-glass pb-[calc(8px+env(safe-area-inset-bottom))] pl-[calc(6px+env(safe-area-inset-left))] pr-[calc(6px+env(safe-area-inset-right))] pt-1.5 backdrop-blur-md phone:hidden"
    >
      {items.map((it) => {
        const cur = !!it.current
        const inner: ReactNode = (
          <>
            <span
              aria-hidden="true"
              className={cx(
                'absolute -top-1.5 left-[24%] right-[24%] h-[3px] rounded-b-sm',
                cur ? 'bg-brass' : 'bg-transparent',
              )}
            />
            <span className="relative">
              {it.icon}
              {it.badge && it.badge.count > 0 ? (
                <span
                  aria-hidden="true"
                  className="absolute -right-3 -top-1.5 min-w-[17px] rounded-full bg-brass px-1 text-center text-[10.5px] font-bold leading-[17px] text-brass-ink"
                >
                  {it.badge.count}
                </span>
              ) : null}
            </span>
            {it.label}
            {/* After the label, so the tab's name starts with it: "Activity (4 at sea)". */}
            {it.badge && it.badge.count > 0 ? <span className="sr-only"> ({it.badge.said})</span> : null}
          </>
        )
        if (!it.to) {
          return (
            <button
              key={it.label}
              type="button"
              aria-haspopup="dialog"
              aria-expanded={it.expanded ?? false}
              onClick={it.onSelect}
              className={tabCls(cur)}
            >
              {inner}
            </button>
          )
        }
        return (
          <span key={it.to} className="contents">
            {renderLink(it, { 'aria-current': cur ? 'page' : undefined, className: tabCls(cur) }, inner)}
          </span>
        )
      })}
    </nav>
  )
}

export interface MoreGroup {
  /** A quiet heading over the group ("The bridge"); none for the first. */
  label?: string
  items: NavEntry[]
}

export interface MoreSheetProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  groups: MoreGroup[]
  renderLink?: RenderNavLink
}

/**
 * More (version 2): everything that isn't a tab, as a sheet from the
 * bottom of a phone: Requests and Coming up, The bridge's pages, and the
 * account. It replaces the drawer from the far corner.
 */
export function MoreSheet({ open, onOpenChange, groups, renderLink = plainLink }: MoreSheetProps) {
  const row =
    'flex min-h-[52px] w-full items-center gap-3.5 border-0 border-t border-line-strong/60 bg-transparent px-1 text-left font-sans text-base font-semibold text-text no-underline first:border-t-0 hover:text-text'
  return (
    <Sheet open={open} onOpenChange={onOpenChange} title="More" from="bottom">
      {groups.map((g, gi) => (
        <div key={g.label ?? gi} role="group" aria-label={g.label ?? 'Pages'} className="flex flex-col">
          {g.label ? (
            <p aria-hidden="true" className="t-label m-0 px-1 pb-1 pt-4">
              {g.label}
            </p>
          ) : null}
          {g.items.map((it) => {
            const inner = (
              <>
                <span aria-hidden="true" className="flex w-6 flex-none justify-center text-text-2">
                  {it.icon}
                </span>
                <span className="min-w-0 flex-1">{it.label}</span>
                {it.note ? <Note note={it.note} /> : null}
              </>
            )
            return it.to ? (
              <span key={it.to} className="contents">
                {renderLink(
                  it,
                  {
                    'aria-current': it.current ? 'page' : undefined,
                    onClick: () => onOpenChange(false),
                    className: row,
                  },
                  inner,
                )}
              </span>
            ) : (
              <button
                key={it.label}
                type="button"
                onClick={() => {
                  onOpenChange(false)
                  it.onSelect?.()
                }}
                className={row}
              >
                {inner}
              </button>
            )
          })}
        </div>
      ))}
    </Sheet>
  )
}
