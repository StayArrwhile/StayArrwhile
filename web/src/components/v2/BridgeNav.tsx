import { cx, HelmIcon } from '@/components/primitives'
import { Note, plainLink, type NavEntry, type RenderNavLink } from './nav'

export interface BridgeGroup {
  /** "Now", "Set up", "Health". */
  label: string
  items: NavEntry[]
}

export interface BridgeNavProps {
  groups: BridgeGroup[]
  renderLink?: RenderNavLink
  /**
   * `side`: the list down the left of every bridge page, from 900 px.
   * `sheet`: the same list inside a sheet (640 to 899 px, where the page
   * takes the full width), with taller rows.
   */
  variant?: 'side' | 'sheet'
  /** Called after a link is followed (the sheet closes). */
  onNavigate?: () => void
  className?: string
}

/**
 * The bridge's list (version 2): the admin side's pages in three groups,
 * each with its icon and, where something needs saying, a status as a
 * symbol and words ("▲ 1 waiting"). Owners and admins only. The current
 * page has a brass bar at its left, a lighter surface and aria-current.
 */
export function BridgeNav({
  groups,
  renderLink = plainLink,
  variant = 'side',
  onNavigate,
  className,
}: BridgeNavProps) {
  const sheet = variant === 'sheet'
  return (
    <nav aria-label="The bridge" className={cx('flex flex-col gap-0.5', className)}>
      {sheet ? null : (
        <p className="m-0 flex items-center gap-2.5 px-3 pb-1 text-[17px] font-bold text-text">
          <HelmIcon size={20} className="flex-none text-brass" />
          The bridge
        </p>
      )}
      {groups.map((g) => (
        <div key={g.label} role="group" aria-label={g.label} className="flex flex-col gap-0.5">
          <span aria-hidden="true" className="t-label px-3 pb-1 pt-3.5">
            {g.label}
          </span>
          {g.items.map((it) => (
            <span key={it.to} className="contents">
              {renderLink(
                it,
                {
                  'aria-current': it.current ? 'page' : undefined,
                  onClick: onNavigate,
                  className: cx(
                    'flex items-center gap-2.5 rounded-control px-3 text-[15px] no-underline',
                    sheet ? 'min-h-12' : 'min-h-10',
                    it.current
                      ? 'bg-panel-active font-semibold text-text shadow-[inset_2px_0_0_var(--brass)] hover:text-text'
                      : 'font-medium text-text-2 hover:bg-panel hover:text-text',
                  ),
                },
                <>
                  <span
                    aria-hidden="true"
                    className={cx('flex w-5 flex-none justify-center', it.current && 'text-brass')}
                  >
                    {it.icon}
                  </span>
                  <span className="min-w-0 flex-1">{it.label}</span>
                  {it.note ? <Note note={it.note} /> : null}
                </>,
              )}
            </span>
          ))}
        </div>
      ))}
    </nav>
  )
}
