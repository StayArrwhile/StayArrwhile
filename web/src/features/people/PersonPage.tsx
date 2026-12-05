import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { useState } from 'react'
import { urlBase } from '@/api/client'
import { imageUrl } from '@/api/films'
import { personQuery, type PersonTitle } from '@/api/titles'
import { cx } from '@/components/primitives'
import { Rail, Row, Skeleton } from '@/components/v2'
import { DiscoverPoster } from '@/features/discover/DiscoverRow'
import { BrowseProvider } from '@/features/library/Browse'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { longDate } from '@/features/title/titleWords'

const roleLine = (t: PersonTitle) => [t.role, t.year > 0 ? String(t.year) : ''].filter(Boolean).join(' · ')

/**
 * A person's page (v0.3.2, field notes F24): their photograph, what they
 * are known for and a few lines, then their titles, the library's first.
 * Each title is the usual poster with its badge, and opens over this page.
 * The server sends only what the viewer may see.
 */
export function PersonPage() {
  const p = useParams({ strict: false }) as { id?: string }
  const id = /^\d{1,9}$/.test(p.id ?? '') ? Number(p.id) : 0
  const q = useQuery({ ...personQuery(id), enabled: id > 0 })
  const base = urlBase()
  const [more, setMore] = useState(false)
  usePageTitle(q.data?.name ?? 'Person')
  if (id <= 0 || q.error) {
    return (
      <div className="gut flex flex-col gap-4 py-10">
        <h1 className="t-page m-0">Couldn't open this person</h1>
        {q.error ? (
          <ErrorPanel error={q.error} onRetry={() => void q.refetch()} />
        ) : (
          <p className="t-body m-0 text-text-2">That address doesn't name anyone.</p>
        )}
      </div>
    )
  }
  if (!q.data) {
    return (
      <div className="gut flex flex-col gap-6 py-10" aria-busy="true">
        <h1 className="sr-only" role="status">
          Loading…
        </h1>
        <Skeleton shape="text" lines={3} />
        <Skeleton shape="row" />
      </div>
    )
  }
  const person = q.data
  // The server lists the library's first: followed, or with a file.
  const here = person.titles.filter((t) => t.inLibrary)
  const rest = person.titles.filter((t) => !t.inLibrary)
  const facts = [
    person.knownFor ? `Known for ${person.knownFor.toLowerCase()}` : '',
    person.born ? `Born ${longDate(person.born)}` : '',
    person.died ? `Died ${longDate(person.died)}` : '',
  ].filter(Boolean)
  const long = person.biography.length > 260
  return (
    <BrowseProvider>
      <div className="flex flex-col gap-[var(--row-gap)] pb-14 pt-8">
        <header className="gut flex flex-col gap-5 phone:flex-row phone:items-start">
          <span className="relative block h-[104px] w-[104px] flex-none overflow-hidden rounded-full border border-line bg-panel-active phone:h-[128px] phone:w-[128px]">
            {person.profilePath ? (
              <img
                src={imageUrl(base, 'w185', person.profilePath)}
                alt=""
                className="absolute inset-0 h-full w-full object-cover"
              />
            ) : (
              <span
                aria-hidden="true"
                className="absolute inset-0 flex items-center justify-center font-display text-4xl font-bold text-text-2"
              >
                {[...person.name][0]?.toUpperCase()}
              </span>
            )}
          </span>
          <div className="flex min-w-0 max-w-[70ch] flex-col items-start gap-2">
            <p className="t-label m-0">Person</p>
            <h1 className="t-page m-0 break-words">{person.name}</h1>
            {facts.length > 0 ? <p className="t-small m-0">{facts.join(' · ')}</p> : null}
            {person.biography ? (
              <>
                <p id="person-bio" className={cx('t-body m-0 text-text', long && !more && 'line-clamp-3')}>
                  {person.biography}
                </p>
                {long ? (
                  <button
                    type="button"
                    aria-expanded={more}
                    aria-controls="person-bio"
                    onClick={() => setMore(!more)}
                    className="tap -ml-1 rounded-control border-0 bg-transparent px-1 text-sm font-semibold text-text-2 hover:text-text"
                  >
                    {more ? 'Less' : 'More'}
                  </button>
                ) : null}
              </>
            ) : null}
          </div>
        </header>

        {person.titles.length === 0 ? (
          <p className="gut t-body m-0 text-text-2">None of their titles can be shown here.</p>
        ) : null}
        {here.length > 0 ? (
          <Row title="In your library" note={`${here.length} of their titles`}>
            <Rail
              label="In your library"
              items={here}
              itemKey={(t) => `${t.kind}-${t.tmdbId}`}
              render={(t, i, rail) => <DiscoverPoster item={t} index={i} rail={rail} meta={roleLine(t)} />}
            />
          </Row>
        ) : null}
        {rest.length > 0 ? (
          <section aria-labelledby="person-rest" className="gut flex flex-col gap-3.5">
            <h2 id="person-rest" className="t-section m-0">
              {here.length > 0 ? 'More of their work' : 'Their work'}
            </h2>
            <ul className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(104px,1fr))] gap-x-2.5 gap-y-6 p-0 phone:grid-cols-[repeat(auto-fill,minmax(168px,1fr))] phone:gap-x-4">
              {rest.map((t, i) => (
                <li key={`${t.kind}-${t.tmdbId}`}>
                  <DiscoverPoster item={t} index={i} fluid meta={roleLine(t)} />
                </li>
              ))}
            </ul>
          </section>
        ) : null}
      </div>
    </BrowseProvider>
  )
}
