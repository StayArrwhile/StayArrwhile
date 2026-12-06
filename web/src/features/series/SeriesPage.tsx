import { useNavigate, useSearch } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { urlBase } from '@/api/client'
import { imageUrl, profilesQuery } from '@/api/films'
import { seriesListQuery, type SeriesRow } from '@/api/series'
import { Button, cx } from '@/components/primitives'
import { PosterCard, SegmentedControl, Skeleton, type CardBadge } from '@/components/v2'
import { VirtualCardGrid } from '@/features/shell/VirtualCardGrid'
import { TitleLink } from '@/features/discover/TitleLink'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { useHeroTop, useShell } from '@/features/shell/ShellContext'
import { useIsPhone } from '@/features/shell/useIsPhone'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { useUrlSort } from '@/features/shell/useUrlSort'
import { BrowseProvider } from '@/features/library/Browse'
import { BulkLayer, SelectableCard } from '@/features/library/BulkSelect'
import { FitToggle, ReplaceAll } from '@/features/library/FitFilter'
import { useSelection } from '@/features/library/selection'
import { CinematicBanner, useBanner } from '@/features/library/CinematicBanner'
import { ago } from '@/features/library/bannerWords'
import {
  choiceCls,
  fieldCls,
  FilterField,
  FilterSheet,
  type ActiveFilter,
} from '@/features/library/FilterSheet'
import { LibraryHeader } from '@/features/library/LibraryHeader'
import { LibraryRowsView } from '@/features/library/LibraryRows'
import { SearchAllWanted, SearchOneButton } from '@/features/library/SearchWanted'
import { useLibraryView, type LibraryView } from '@/features/library/useLibraryView'
import { formatBytes, formatWhen, safeZone } from '@/lib/format'
import { atSeaWord } from '@/features/library/badgeWords'
import { seriesState } from './seriesStatus'

type State = SeriesRow['state']

const chips: Array<{ key: State | undefined; label: string }> = [
  { key: undefined, label: 'All' },
  ...(['ondisk', 'downloading', 'wanted', 'upcoming', 'unmonitored'] as const).map((key) => ({
    key,
    label: seriesState[key].label,
  })),
]

const sorts = [
  { value: 'title', label: 'Title A–Z' },
  { value: 'next', label: 'Next airing' },
  { value: 'missing', label: 'Most missing' },
  { value: 'size', label: 'Size on disk' },
] as const
type Sort = (typeof sorts)[number]['value']

/**
 * A series' corner badge in the grid: its state as a symbol and a word, in
 * the poster badge vocabulary (item 107). The grid is the library's own, so
 * "● Here", the usual case, is quiet.
 */
function seriesBadge(s: SeriesRow): CardBadge | undefined {
  const info = seriesState[s.state]
  if (s.state === 'ondisk') return undefined
  if (s.state === 'downloading') return { tone: 'progress', text: atSeaWord(s.progress) }
  return { tone: info.tone, text: info.label, symbol: info.symbol }
}

/**
 * Series (version 2, v0.3.0): the library as rows (Just docked, At sea and
 * wanted, Next episodes as wide stills, Recently upgraded, the top
 * genres), with the grid one click away. Built like Films: the grid keeps
 * every filter and sort, and its choice is remembered.
 */
export function SeriesPage() {
  usePageTitle('Series')
  const { openPalette, admin, now, summary } = useShell()
  const phone = useIsPhone()
  const tz = safeZone(summary?.timeZone)
  const clock24 = summary?.ui.clock24 ?? true
  // ?state=wanted comes from the rows' "See all" and the owner's Home.
  const linked = useSearch({ strict: false }) as { state?: State; sort?: string; fit?: 'misfit' }
  const navigate = useNavigate()
  const [state, setStateOnly] = useState<State | undefined>(linked.state)
  // The address can change under the page ("See all", then Back): follow it.
  const [seen, setSeen] = useState(linked.state)
  if (seen !== linked.state) {
    setSeen(linked.state)
    setStateOnly(linked.state)
  }
  const [search, setSearch] = useState('')
  // The sort is kept in the address so it survives a reload (item 19).
  const [urlSort, setUrlSort] = useUrlSort({ key: 'title', dir: 'asc' })
  const sort = (sorts.some((s) => s.value === urlSort?.key) ? urlSort!.key : 'title') as Sort
  const setSort = (v: Sort) => setUrlSort({ key: v, dir: 'asc' })
  const [profileId, setProfileId] = useState<number | undefined>()
  // v0.4.5: series with an episode file that doesn't fit their profile.
  const misfit = linked.fit === 'misfit'
  const setMisfit = (on: boolean) => setAddress({ fit: on ? 'misfit' : undefined })
  const { data: profiles } = useQuery({ ...profilesQuery, enabled: admin })
  const setAddress = (patch: Record<string, unknown>) =>
    void navigate({
      to: '.',
      search: (s: Record<string, unknown>) => ({ ...s, ...patch }),
      replace: true,
      resetScroll: false,
    })
  const setState = (s: State | undefined) => {
    setStateOnly(s)
    setAddress({ state: s })
  }
  const active: ActiveFilter[] = [
    state ? { key: 'state', label: seriesState[state].label, onClear: () => setState(undefined) } : null,
    search.trim() ? { key: 'search', label: `Title: ${search.trim()}`, onClear: () => setSearch('') } : null,
    profileId
      ? {
          key: 'profile',
          label: profiles?.find((p) => p.id === profileId)?.name ?? 'Profile',
          onClear: () => setProfileId(undefined),
        }
      : null,
    misfit ? { key: 'fit', label: "Doesn't fit", onClear: () => setMisfit(false) } : null,
  ].filter((x): x is ActiveFilter => x !== null)
  const clearFilters = () => {
    setSearch('')
    setProfileId(undefined)
    setState(undefined)
    setMisfit(false)
  }
  const view = useLibraryView('series', active.length > 0 || !!linked.sort)
  const list = view.shown !== 'rows'
  const chooseView = (v: LibraryView) => {
    if (v === 'rows') {
      clearFilters()
      setAddress({ state: undefined, fit: undefined, sort: undefined, dir: undefined })
    }
    view.choose(v)
  }
  const banner = useBanner('series')
  useHeroTop(banner)

  const q = useQuery({ ...seriesListQuery, enabled: list })
  const items = useMemo(() => {
    const term = search.trim().toLowerCase()
    const out = (q.data?.items ?? []).filter(
      (s) =>
        (!state || s.state === state) &&
        (!term || s.title.toLowerCase().includes(term)) &&
        (!profileId || s.profileId === profileId) &&
        (!misfit || s.misfitEpisodes > 0),
    )
    const byNext = (s: SeriesRow) => (s.nextAir > 0 ? s.nextAir : Number.MAX_SAFE_INTEGER)
    out.sort((a, b) =>
      sort === 'next'
        ? byNext(a) - byNext(b)
        : sort === 'missing'
          ? b.missing - a.missing
          : sort === 'size'
            ? b.sizeOnDisk - a.sizeOnDisk
            : a.title.localeCompare(b.title),
    )
    return out
  }, [q.data, state, search, sort, profileId, misfit])
  // F29 (v0.4.1): select many and change them together (owners and admins).
  const sel = useSelection(
    items.length,
    (i) => items[i]?.id,
    JSON.stringify([state, search.trim(), profileId, misfit]),
    () => items.map((s) => s.id),
  )
  const selecting = admin && list && sel.on
  const counts = q.data?.counts ?? {}
  const all = q.data?.items.length ?? 0
  const base = urlBase()

  const line = (s: SeriesRow) => {
    // Wanted: when it was searched (item 17); the badge says how many are missing.
    if (s.state === 'wanted') {
      return s.lastSearchAt ? `searched ${ago(s.lastSearchAt, now)}` : 'not searched yet'
    }
    const parts = [`${s.onDisk}/${s.episodes} on disk`]
    if (s.downloading > 0) parts.push(`${s.downloading} arriving`)
    else if (s.nextAir > 0) parts.push(`next ${formatWhen(s.nextAir, now, tz, clock24)}`)
    else if (s.status === 'ended') parts.push('ended')
    if (s.sizeOnDisk > 0 && s.downloading === 0 && s.nextAir === 0) parts.push(formatBytes(s.sizeOnDisk))
    if (s.misfitEpisodes > 0)
      parts.push(`▲ ${s.misfitEpisodes} ${s.misfitEpisodes === 1 ? "episode doesn't" : "episodes don't"} fit`)
    return parts.join(' · ')
  }

  const titleField = (
    <FilterField label="Title" htmlFor="s-search">
      <input
        id="s-search"
        type="search"
        value={search}
        onChange={(e) => setSearch(e.target.value)}
        placeholder="Filter by title"
        className={cx(fieldCls, 'w-48')}
      />
    </FilterField>
  )
  const sortField = (
    <FilterField label="Sort" htmlFor="s-sort">
      <select id="s-sort" value={sort} onChange={(e) => setSort(e.target.value as Sort)} className={fieldCls}>
        {sorts.map((s) => (
          <option key={s.value} value={s.value}>
            {s.label}
          </option>
        ))}
      </select>
    </FilterField>
  )
  const empty = (
    <section className="flex flex-col items-start gap-3 rounded-card border border-line bg-panel p-6">
      <h2 className="t-section m-0">No series yet</h2>
      <p className="t-body m-0 max-w-[640px] text-text-2">
        Add a series from TMDB and StayArrwhile lists its seasons and episodes, follows new ones as they air
        and grabs them when they do. Series from Sonarr come over with Import from *arr.
      </p>
      {admin ? (
        <Button variant="primary" onClick={openPalette}>
          Add a series
        </Button>
      ) : null}
    </section>
  )

  return (
    <BrowseProvider>
      <CinematicBanner kind="series" />
      <LibraryHeader
        kind="series"
        title="Series"
        toolbar={
          <>
            <SegmentedControl<LibraryView>
              label="View"
              value={view.shown}
              onChange={chooseView}
              items={[
                { value: 'rows', label: 'Rows' },
                { value: 'grid', label: 'Grid', name: 'Poster grid' },
              ]}
            />
            <FilterSheet
              active={active}
              onClear={clearFilters}
              result={list && !q.isPending ? `Show ${items.length} series` : 'Show series'}
            >
              <div role="group" aria-label="Status" className="flex flex-wrap gap-1.5">
                {chips.map((c) => {
                  const on = state === c.key
                  const n = c.key ? counts[c.key] : all
                  return (
                    <button
                      key={c.label}
                      type="button"
                      aria-pressed={on}
                      className={choiceCls(on)}
                      onClick={() => setState(c.key)}
                    >
                      {c.label}
                      {list && q.data ? (
                        <span className={cx('text-xs font-medium', on ? 'text-brass-ink' : 'text-text-2')}>
                          {n ?? 0}
                        </span>
                      ) : null}
                    </button>
                  )
                })}
              </div>
              {admin ? (
                <FitToggle
                  on={misfit}
                  count={list && q.data ? q.data.misfits : undefined}
                  noun="series"
                  onChange={setMisfit}
                />
              ) : null}
              {phone ? titleField : null}
              {admin ? (
                <FilterField label="Profile" htmlFor="s-profile">
                  <select
                    id="s-profile"
                    value={profileId ?? ''}
                    onChange={(e) => setProfileId(e.target.value ? Number(e.target.value) : undefined)}
                    className={fieldCls}
                  >
                    <option value="">Any profile</option>
                    {profiles?.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.name}
                      </option>
                    ))}
                  </select>
                </FilterField>
              ) : null}
              {phone && list ? sortField : null}
            </FilterSheet>
            {list && !phone ? (
              <>
                <span className="flex-1" />
                {titleField}
                {sortField}
              </>
            ) : null}
            {admin && list && !sel.on && items.length > 0 ? (
              <Button variant="secondary" onClick={sel.start}>
                Select
              </Button>
            ) : null}
          </>
        }
      />

      <div className={cx('flex flex-col gap-[var(--row-gap)] pt-5', selecting ? 'pb-40' : 'pb-14')}>
        {!list ? (
          <LibraryRowsView kind="series" empty={empty} />
        ) : (
          <div className="gut flex flex-col gap-5">
            <p className="t-small m-0" role="status">
              {q.isPending
                ? 'Loading series…'
                : `Showing ${items.length} of ${all}${state ? ` · ${seriesState[state].label.toLowerCase()}` : ''}`}
            </p>
            {admin && misfit ? (
              <ReplaceAll count={items.length} target={{ kind: 'series', ids: items.map((s) => s.id) }} />
            ) : null}
            {admin && state === 'wanted' ? (
              <SearchAllWanted
                label="Search all missing episodes"
                count={items.length}
                unit="series"
                body={{ kind: 'series', ids: items.map((s) => s.id) }}
              />
            ) : null}
            {q.isError ? (
              <ErrorPanel error={q.error} onRetry={() => void q.refetch()} />
            ) : q.isPending ? (
              <div aria-hidden="true" className="flex flex-wrap gap-x-4 gap-y-7">
                {Array.from({ length: 12 }, (_, i) => (
                  <Skeleton key={i} shape="card" />
                ))}
              </div>
            ) : all === 0 ? (
              empty
            ) : items.length === 0 ? (
              <p className="t-body m-0 text-text-2">
                No series match these filters.{' '}
                <button
                  type="button"
                  className="min-h-11 border-0 bg-transparent p-0 font-semibold text-brass underline phone:min-h-10"
                  onClick={clearFilters}
                >
                  Clear filters
                </button>
              </p>
            ) : (
              <VirtualCardGrid
                label="Series"
                items={items}
                itemKey={(s) => s.id}
                cardWidth={168}
                rowHeight={252 + 8 + 74}
                gapY={22}
                render={(s, i) => (
                  <SelectableCard sel={admin ? sel : undefined} id={s.id} index={i} title={s.title}>
                    <PosterCard
                      size="fluid"
                      title={s.title}
                      image={imageUrl(base, 'w342', s.posterPath)}
                      artIndex={i}
                      badge={seriesBadge(s)}
                      progress={s.state === 'downloading' ? s.progress : undefined}
                      meta={line(s)}
                      renderLink={(props, children) => (
                        <TitleLink kind="series" tmdbId={s.tmdbId} {...props}>
                          {children}
                        </TitleLink>
                      )}
                      overlay={
                        admin && s.state === 'wanted' ? (
                          <SearchOneButton
                            kind="series"
                            id={s.id}
                            title={s.title}
                            className="rounded-control !bg-scrim-strong"
                            overlay
                          />
                        ) : undefined
                      }
                    />
                  </SelectableCard>
                )}
              />
            )}
          </div>
        )}
      </div>
      {admin && list ? <BulkLayer kind="series" sel={sel} total={items.length} /> : null}
    </BrowseProvider>
  )
}
