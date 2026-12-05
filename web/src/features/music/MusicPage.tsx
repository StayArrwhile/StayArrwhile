import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { urlBase } from '@/api/client'
import { artistsQuery, coverUrl, wantedAlbumsQuery } from '@/api/music'
import { Button, cx } from '@/components/primitives'
import { PosterCard, SegmentedControl, Skeleton } from '@/components/v2'
import { BrowseProvider } from '@/features/library/Browse'
import { BulkLayer, SelectableCard } from '@/features/library/BulkSelect'
import { useSelection } from '@/features/library/selection'
import { fieldCls, FilterField } from '@/features/library/FilterSheet'
import { LibraryHeader } from '@/features/library/LibraryHeader'
import { LibraryRowsView } from '@/features/library/LibraryRows'
import { useLibraryView, type LibraryView } from '@/features/library/useLibraryView'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { VirtualCardGrid } from '@/features/shell/VirtualCardGrid'
import { useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { AddArtistDialog } from './AddArtist'
import { MissingAlbums } from './MissingAlbums'
import { splitTag, toneOf } from './words'

/** "● PARTLY HERE" → "Partly here": the grid's badges are sentence case in version 2. */
function sentence(words: string): string {
  const lower = words.toLowerCase()
  return lower.charAt(0).toUpperCase() + lower.slice(1)
}

/**
 * Music (version 2, v0.3.0): the library as rows of square covers (Just
 * docked, At sea and wanted, then the top genres as rows of artists), with
 * the grid of artists and the Missing albums list one click away.
 */
export function MusicPage() {
  usePageTitle('Music')
  const { admin } = useShell()
  const base = urlBase()
  const [term, setTerm] = useState('')
  const [adding, setAdding] = useState(false)
  // ?missing=1 comes from the rows' "See all" and the owner's Home.
  const linked = useSearch({ strict: false }) as { missing?: boolean }
  const navigate = useNavigate()
  const [missing, setMissing] = useState(!!linked.missing)
  // The address can change under the page ("See all", then Back): follow it.
  const [seen, setSeen] = useState(!!linked.missing)
  if (seen !== !!linked.missing) {
    setSeen(!!linked.missing)
    setMissing(!!linked.missing)
  }
  const view = useLibraryView('music', missing || term.trim() !== '')
  const list = view.shown !== 'rows'
  const q = useQuery(artistsQuery)
  const wanted = useQuery({ ...wantedAlbumsQuery, enabled: list && (q.data?.length ?? 0) > 0 })
  const items = useMemo(() => {
    const t = term.trim().toLowerCase()
    return (q.data ?? []).filter((a) => !t || a.name.toLowerCase().includes(t))
  }, [q.data, term])
  // F29 (v0.4.1): select many artists and change them together.
  const sel = useSelection(
    items.length,
    (i) => items[i]?.id,
    term.trim(),
    () => items.map((a) => a.id),
  )
  // Missing albums: the albums themselves, filtered by artist or title (item 18).
  const missingAlbums = useMemo(() => {
    const t = term.trim().toLowerCase()
    return (wanted.data ?? []).filter(
      (a) => !t || a.artistName.toLowerCase().includes(t) || a.title.toLowerCase().includes(t),
    )
  }, [wanted.data, term])
  const showMissing = (on: boolean) => {
    setMissing(on)
    void navigate({ to: '.', search: on ? { missing: true } : {}, replace: true, resetScroll: false })
  }
  const chooseView = (v: LibraryView) => {
    if (v === 'rows') {
      setTerm('')
      showMissing(false)
    }
    view.choose(v)
  }
  const empty = (
    <section className="flex flex-col gap-3 rounded-card border border-dashed border-line-strong p-8">
      <h2 className="t-section m-0">No artists yet</h2>
      <p className="t-body m-0 max-w-[620px] text-text-2">
        Add an artist from MusicBrainz: their albums arrive with covers, and new releases are grabbed on the
        day they come out. An import from Lidarr brings yours over too.
      </p>
      {admin ? (
        <div>
          <Button variant="primary" onClick={() => setAdding(true)}>
            Add an artist
          </Button>
        </div>
      ) : null}
    </section>
  )
  return (
    <BrowseProvider>
      <LibraryHeader
        kind="music"
        title="Music"
        actions={
          admin ? (
            <Button variant="primary" className="rounded-control" onClick={() => setAdding(true)}>
              Add an artist
            </Button>
          ) : null
        }
        toolbar={
          <>
            <SegmentedControl<LibraryView>
              label="View"
              value={view.shown}
              onChange={chooseView}
              items={[
                { value: 'rows', label: 'Rows' },
                { value: 'grid', label: 'Grid', name: 'Cover grid' },
              ]}
            />
            {list ? (
              <>
                <SegmentedControl
                  label="Show"
                  value={missing ? 'missing' : 'artists'}
                  onChange={(v) => showMissing(v === 'missing')}
                  items={[
                    { value: 'artists', label: 'All artists' },
                    { value: 'missing', label: 'Missing albums' },
                  ]}
                />
                <span className="flex-1" />
                {admin && !missing && !sel.on && items.length > 0 ? (
                  <Button variant="secondary" onClick={sel.start}>
                    Select
                  </Button>
                ) : null}
                <FilterField
                  label={missing ? 'Filter by artist or album' : 'Filter artists'}
                  htmlFor="m-filter"
                  className="max-phone:w-full"
                >
                  <input
                    id="m-filter"
                    type="search"
                    value={term}
                    onChange={(e) => setTerm(e.target.value)}
                    className={cx(fieldCls, 'w-full phone:w-64')}
                  />
                </FilterField>
              </>
            ) : null}
          </>
        }
      />
      {admin ? <AddArtistDialog open={adding} onOpenChange={setAdding} /> : null}
      <div
        className={cx('flex flex-col gap-[var(--row-gap)] pt-5', admin && list && sel.on ? 'pb-40' : 'pb-14')}
      >
        {!list ? (
          <LibraryRowsView kind="music" empty={empty} />
        ) : (
          <div className="gut flex flex-col gap-5">
            {q.isError ? <ErrorPanel error={q.error} onRetry={() => void q.refetch()} /> : null}
            {q.isPending ? (
              <div aria-busy="true" className="flex flex-wrap gap-4">
                <span className="sr-only" role="status">
                  Loading artists…
                </span>
                {Array.from({ length: 8 }, (_, i) => (
                  <Skeleton key={i} shape="square" />
                ))}
              </div>
            ) : q.data && q.data.length === 0 ? (
              empty
            ) : missing ? (
              wanted.isError ? (
                <ErrorPanel error={wanted.error} onRetry={() => void wanted.refetch()} />
              ) : wanted.isPending ? (
                <p role="status" className="t-small m-0">
                  Loading missing albums…
                </p>
              ) : (
                <MissingAlbums albums={missingAlbums} admin={admin} />
              )
            ) : (
              <>
                <p className="t-small m-0" role="status">
                  Showing {items.length} of {q.data?.length ?? 0} artists
                </p>
                <VirtualCardGrid
                  label="Artists"
                  items={items}
                  itemKey={(a) => a.id}
                  minCardWidth={150}
                  gapY={22}
                  // A square cover, then the title and a line of facts.
                  rowHeight={(w) => w + 8 + 74}
                  render={(a, i) => {
                    const tag = splitTag(a.tag)
                    return (
                      <SelectableCard sel={admin ? sel : undefined} id={a.id} index={i} title={a.name}>
                        <PosterCard
                          size="fluid"
                          shape="square"
                          title={a.name}
                          image={a.coverAlbumId > 0 ? coverUrl(base, a.coverAlbumId) : undefined}
                          artIndex={i}
                          badge={{
                            tone: toneOf(a.tone),
                            text: sentence(tag.text),
                            symbol: tag.symbol || undefined,
                          }}
                          meta={a.status}
                          renderLink={(props, children) => (
                            <Link to="/music/$id" params={{ id: String(a.id) }} {...props}>
                              {children}
                            </Link>
                          )}
                        />
                      </SelectableCard>
                    )
                  }}
                />
              </>
            )}
          </div>
        )}
      </div>
      {admin && list && !missing ? <BulkLayer kind="artist" sel={sel} total={items.length} /> : null}
    </BrowseProvider>
  )
}
