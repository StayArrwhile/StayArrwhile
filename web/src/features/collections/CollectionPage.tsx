import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { collectionQuery } from '@/api/titles'
import { ChevronLeft } from '@/components/primitives'
import { Pill, Skeleton } from '@/components/v2'
import { DiscoverPoster } from '@/features/discover/DiscoverRow'
import { BrowseProvider } from '@/features/library/Browse'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'

/**
 * A collection as a simple list (v0.3.2): its films in release order, each
 * the usual poster with its badge, so what is here and what isn't reads at
 * a glance. Completing a collection in one go is a later feature (F12).
 */
export function CollectionPage() {
  const p = useParams({ strict: false }) as { id?: string }
  const id = /^\d{1,9}$/.test(p.id ?? '') ? Number(p.id) : 0
  const q = useQuery({ ...collectionQuery(id), enabled: id > 0 })
  const { canSee } = useShell()
  usePageTitle(q.data?.name ?? 'Collection')
  const back = canSee('films') ? (
    <Link
      to="/films"
      className="tap -ml-1 inline-flex items-center gap-1 text-[13.5px] font-semibold text-text-2 no-underline hover:text-text"
    >
      <ChevronLeft />
      Films
    </Link>
  ) : (
    <Link
      to="/discover"
      className="tap -ml-1 inline-flex items-center gap-1 text-[13.5px] font-semibold text-text-2 no-underline hover:text-text"
    >
      <ChevronLeft />
      Discover
    </Link>
  )
  if (id <= 0 || q.error) {
    return (
      <div className="gut flex flex-col gap-4 py-10">
        {back}
        <h1 className="t-page m-0">Couldn't open this collection</h1>
        {q.error ? (
          <ErrorPanel error={q.error} onRetry={() => void q.refetch()} />
        ) : (
          <p className="t-body m-0 text-text-2">That address doesn't name a collection.</p>
        )}
      </div>
    )
  }
  const c = q.data
  return (
    <BrowseProvider>
      <div className="gut flex flex-col gap-6 pb-14 pt-7">
        <header className="flex flex-col items-start gap-2">
          {back}
          <p className="t-label m-0">Collection</p>
          <h1 className="t-page m-0 break-words">{c?.name ?? 'Loading…'}</h1>
          {c ? (
            <Pill tone={c.here >= c.total ? 'ok' : 'idle'}>
              {c.here >= c.total ? `All ${c.total} in the library` : `${c.here} of ${c.total} in the library`}
            </Pill>
          ) : null}
          {c?.overview ? <p className="t-body m-0 max-w-[70ch] text-text-2">{c.overview}</p> : null}
        </header>
        <ul
          aria-label={c ? `${c.name}: films in release order` : 'Films'}
          aria-busy={!c || undefined}
          className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(104px,1fr))] gap-x-2.5 gap-y-6 p-0 phone:grid-cols-[repeat(auto-fill,minmax(168px,1fr))] phone:gap-x-4"
        >
          {c
            ? c.titles.map((it, i) => (
                <li key={`${it.kind}-${it.tmdbId}`}>
                  <DiscoverPoster item={it} index={i} fluid />
                </li>
              ))
            : Array.from({ length: 4 }, (_, i) => (
                <li key={i} aria-hidden="true">
                  <Skeleton shape="card" className="!w-full" />
                </li>
              ))}
        </ul>
      </div>
    </BrowseProvider>
  )
}
