import { useId, type ReactNode } from 'react'
import { cx } from '@/components/primitives'

/**
 * A bridge page's frame (version 2, v0.3.3): the page's gutters under the
 * top bar, beside The bridge's list. Its sections are spaced, not boxed.
 */
export function Page({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div className={cx('flex min-w-0 flex-col gap-10 px-4 pb-16 pt-8 wide:px-8', className)}>{children}</div>
  )
}

/**
 * The top of a bridge page: its icon and title, the sentence that says how
 * things stand (a Lede), and, for a settings page, how it saves. Actions
 * (the page's one brass button) sit on the right.
 */
export function PageHead({
  title,
  icon,
  lede,
  saves,
  actions,
  children,
}: {
  title: string
  icon?: ReactNode
  lede?: ReactNode
  /** The page's save rule, in words: "Changes save as you make them." */
  saves?: ReactNode
  actions?: ReactNode
  children?: ReactNode
}) {
  return (
    <header className="flex flex-wrap items-end justify-between gap-x-6 gap-y-4">
      <div className="flex min-w-0 max-w-[72ch] flex-[1_1_480px] flex-col gap-3">
        <h1 className="t-page m-0 flex items-center gap-3 break-words">
          {icon ? (
            <span aria-hidden="true" className="flex-none text-brass">
              {icon}
            </span>
          ) : null}
          <span className="min-w-0 [overflow-wrap:anywhere]">{title}</span>
        </h1>
        {lede ? <div className="t-lead m-0 text-text">{lede}</div> : null}
        {saves ? (
          <p data-save-rule className="t-small m-0">
            {saves}
          </p>
        ) : null}
        {children}
      </div>
      {actions ? <div className="flex flex-wrap items-center gap-2.5">{actions}</div> : null}
    </header>
  )
}

/** A section of a bridge page: a sentence-case heading, an optional note, and its contents. */
export function Section({
  title,
  note,
  more,
  id,
  children,
  className,
}: {
  title: ReactNode
  note?: ReactNode
  more?: ReactNode
  id?: string
  children: ReactNode
  className?: string
}) {
  const auto = useId()
  const hid = id ?? auto
  return (
    <section aria-labelledby={hid} className={cx('flex min-w-0 flex-col gap-3.5', className)}>
      <div className="flex min-h-7 flex-wrap items-baseline gap-x-3.5 gap-y-1">
        <h2 id={hid} className="t-section m-0 scroll-mt-[calc(var(--topbar-h)+var(--safe-top)+32px)]">
          {title}
        </h2>
        {note ? <span className="t-small">{note}</span> : null}
        {more ? (
          <span className="ml-auto flex flex-wrap items-center gap-2 text-sm font-semibold">{more}</span>
        ) : null}
      </div>
      {children}
    </section>
  )
}
