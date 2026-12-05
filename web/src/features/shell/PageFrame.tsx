import type { ReactNode } from 'react'
import { useRouterState } from '@tanstack/react-router'
import { PageIcon } from './pageIcons'
import { sectionPath } from './sectionPath'

/** A D2 page's frame: content with 32 px gutters, under the shell's top bar. */
export function PageFrame({ children }: { children: ReactNode }) {
  return <div className="flex flex-col gap-8 px-4 pb-14 pt-9 wide:px-8">{children}</div>
}

/** Page title block: optional eyebrow status, big uppercase H1, actions on the right. */
export function PageHeader({
  eyebrow,
  title,
  actions,
}: {
  eyebrow?: ReactNode
  title: string
  actions?: ReactNode
}) {
  // v0.2.6 (field notes 57): the section's icon, brass as the current page,
  // the same one the sidebar and ⌘K show.
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  return (
    <header className="flex flex-wrap items-end justify-between gap-5">
      <div className="flex flex-col gap-2">
        {eyebrow || sectionPath(pathname) ? (
          <div className="flex min-h-[18px] items-center gap-2">
            <PageIcon path={pathname} size={18} className="flex-none text-brass" />
            {eyebrow}
          </div>
        ) : null}
        <h1 className="type-display m-0 text-[clamp(32px,4.6vw,64px)] break-words">{title}</h1>
      </div>
      {actions ? <div className="flex w-full flex-wrap gap-2.5 phone:w-auto">{actions}</div> : null}
    </header>
  )
}
