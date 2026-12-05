import { useQuery } from '@tanstack/react-query'
import { PhoneSearch } from '@/features/shell/PhoneSearch'
import { Link } from '@tanstack/react-router'
import { useEffect, type ReactNode } from 'react'
import { libraryRowsQuery, type LibraryRowsKind } from '@/api/library'
import { libraryPlaces, rememberLibraryKind, type LibraryKind } from '@/app/nav'
import { Lede, SegmentedControl, Skeleton } from '@/components/v2'
import { useShell } from '@/features/shell/ShellContext'
import { librarySentence } from './libraryWords'

const rowsKind: Record<LibraryKind, LibraryRowsKind> = { films: 'film', series: 'series', music: 'music' }

/**
 * The top of a library page (version 2, v0.3.0).
 *
 * - On a phone, Films · Series · Music across the top: the Library tab is
 *   one tab with three kinds, and it remembers the last one opened.
 * - The page's title and one sentence that says what is here and what is
 *   moving, in place of the stat tiles.
 * - The toolbar: the view switch, Filters, and whatever else the page has.
 */
export function LibraryHeader({
  kind,
  title,
  toolbar,
  actions,
}: {
  kind: LibraryKind
  title: string
  /** The view switch, Filters and the list's own controls: one wrapping row. */
  toolbar: ReactNode
  /** Beside the title (Music's "Add an artist"). */
  actions?: ReactNode
}) {
  const { canSee } = useShell()
  const places = libraryPlaces({ admin: true, pages: [], landing: '' }).filter(
    (p) => !p.page || canSee(p.page),
  )
  const counts = useQuery(libraryRowsQuery(rowsKind[kind]))
  useEffect(() => rememberLibraryKind(kind), [kind])
  return (
    <div className="gut flex flex-col gap-4 pt-4 phone:pt-6">
      <PhoneSearch />
      {places.length > 1 ? (
        <SegmentedControl
          label="Library"
          value={`/${kind}`}
          items={places.map((p) => ({ value: p.path, label: p.label, href: p.path }))}
          renderLink={(it, props, children) => (
            <Link to={it.href ?? '/films'} {...props}>
              {children}
            </Link>
          )}
          fill
          className="phone:hidden"
        />
      ) : null}
      <div className="flex flex-wrap items-end justify-between gap-x-6 gap-y-3">
        <div className="flex min-w-0 flex-col gap-2">
          <h1 className={'t-page m-0' + (places.length > 1 ? ' max-phone:sr-only' : '')}>{title}</h1>
          {counts.data ? (
            <Lede quiet>{librarySentence(rowsKind[kind], counts.data.counts)}</Lede>
          ) : counts.error ? null : (
            <Skeleton shape="text" lines={1} className="w-64" />
          )}
        </div>
        {actions ? <div className="flex flex-wrap items-center gap-2.5">{actions}</div> : null}
      </div>
      <div className="flex flex-wrap items-end gap-x-2.5 gap-y-3">{toolbar}</div>
    </div>
  )
}
