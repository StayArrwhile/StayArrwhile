import { useQueries, useQuery } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useWindowVirtualizer } from '@tanstack/react-virtual'
import { useEffect, useLayoutEffect, useMemo, useState } from 'react'
import { urlBase } from '@/api/client'
import {
  filmsPageQuery,
  genresQuery,
  PAGE,
  imageUrl,
  profilesQuery,
  qualitiesQuery,
  type FilmFilter,
  type FilmRow,
  type FilmState,
} from '@/api/films'
import {
  ariaSort,
  Button,
  cx,
  nextSort,
  SegmentedProgress,
  SortHeading,
  StatusPill,
  type SortDir,
  type SortState,
} from '@/components/primitives'
import { PosterCard, SegmentedControl, Skeleton, type CardBadge } from '@/components/v2'
import { TitleLink } from '@/features/discover/TitleLink'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { useHeroTop, useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { useUrlSort } from '@/features/shell/useUrlSort'
import { BrowseProvider } from '@/features/library/Browse'
import { BulkLayer, SelectableCard, SelectCheck } from '@/features/library/BulkSelect'
import { useSelection, type Selection } from '@/features/library/selection'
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
import { searchDetail } from '@/features/library/searchWords'
import { useLibraryView, type LibraryView } from '@/features/library/useLibraryView'
import { useIsPhone } from '@/features/shell/useIsPhone'
import { formatBytes } from '@/lib/format'
import { atSeaWord, outWord } from '@/features/library/badgeWords'
import { qualityName, stateInfo, statusLine } from './filmStatus'

const CARD_W = 168
// Under the poster: the gap, two lines of title and two of facts.
const CAPTION = 8 + 36 + 38
const CARD_H = 252 + CAPTION
const GAP_X = 16
const GAP_Y = 22

/**
 * Columns, card width and row height for a grid this wide. A phone gets at
 * least two columns, with the cards shrunk to fit (v0.2.4: one 176 px column
 * left half a phone screen empty and made the page 140,000 px long).
 */
function gridFit(width: number): { cols: number; cardW: number; rowH: number } {
  const fit = Math.floor((width + GAP_X) / (CARD_W + GAP_X))
  const cols = Math.max(1, fit, width >= 2 * 120 + GAP_X ? 2 : 1)
  const cardW = cols > fit ? Math.floor((width - GAP_X * (cols - 1)) / cols) : CARD_W
  return { cols, cardW, rowH: cols > fit ? Math.round(cardW * 1.5) + CAPTION : CARD_H }
}
const ROW_H = 52

const chips: Array<{ key: FilmState | undefined; label: string }> = [
  { key: undefined, label: 'All' },
  ...(['ondisk', 'downloading', 'wanted', 'upcoming', 'unmonitored'] as const).map((key) => ({
    key,
    label: stateInfo[key].label,
  })),
]

// Each sort with the direction it starts in. The Sort menu and the table's
// column headings set the same sort, kept in the address (field-notes item 19).
const sorts: Array<{ value: FilmFilter['sort']; label: string; first: SortDir }> = [
  { value: 'added', label: 'Recently added', first: 'desc' },
  { value: 'title', label: 'Title', first: 'asc' },
  { value: 'year', label: 'Year', first: 'desc' },
  { value: 'rating', label: 'Rating', first: 'desc' },
  { value: 'size', label: 'Size on disk', first: 'desc' },
  { value: 'status', label: 'Status', first: 'asc' },
  { value: 'quality', label: 'Quality', first: 'desc' },
  { value: 'profile', label: 'Profile', first: 'asc' },
]
const firstDir = (key: string): SortDir => sorts.find((s) => s.value === key)?.first ?? 'asc'
/** "title A–Z", "size on disk, largest first"… for the status line. */
function sortWords(key: FilmFilter['sort'], dir: SortDir): string {
  const label = sorts.find((s) => s.value === key)?.label.toLowerCase() ?? key
  if (key === 'title' || key === 'profile') return `${label} ${dir === 'asc' ? 'A–Z' : 'Z–A'}`
  if (key === 'added') return dir === 'desc' ? 'recently added' : 'added, oldest first'
  if (key === 'status') return dir === 'asc' ? 'status' : 'status, reversed'
  return `${label}, ${dir === 'desc' ? 'highest first' : 'lowest first'}`
}

/**
 * A film's corner badge in the grid: its state as a symbol and a word, in
 * the poster badge vocabulary (item 107). The grid is the library's own, so
 * "● Here", the usual case, is quiet.
 */
function filmBadge(f: FilmRow): CardBadge | undefined {
  const s = stateInfo[f.state]
  if (f.state === 'ondisk') return undefined
  if (f.state === 'downloading') return { tone: 'progress', text: atSeaWord(f.progress) }
  if (f.state === 'upcoming') return { tone: s.tone, text: outWord(f.availableAt), symbol: s.symbol }
  return { tone: s.tone, text: s.label, symbol: s.symbol }
}

/**
 * Films (version 2, v0.3.0): the library as rows, with the grid and the
 * table one click away.
 *
 * - Rows is the default: Just docked, At sea and wanted, Recently upgraded
 *   and the top genres, under a shorter banner.
 * - Grid and Table are the A to Z views, with every filter, sort and bulk
 *   action they had. Their choice is remembered; only the switch changes it.
 * - A filter, a sort or a state in the address shows the list without
 *   overwriting a remembered Rows ("See all" on a row lands on a filtered
 *   grid, and Back returns to the rows).
 * - Sort and the Title box stay in the toolbar; Status, Profile, Quality
 *   and Genre fold into the Filters sheet, with the active ones as chips.
 */
export function FilmsPage() {
  usePageTitle('Films')
  const { openPalette, admin, now } = useShell()
  const phone = useIsPhone()
  // Storm warnings link here with ?sort=size ("Review large files"), the
  // rows' "See all" with ?state=wanted or ?genre=Drama.
  const linked = useSearch({ strict: false }) as {
    state?: FilmState
    genre?: string
    sort?: string
  }
  const navigate = useNavigate()
  const [filter, setFilter] = useState<FilmFilter>({
    sort: 'added',
    state: linked.state,
    genre: linked.genre,
  })
  // The address can change under the page (a row's "See all", then Back):
  // the filter follows it.
  const address = `${linked.state ?? ''}|${linked.genre ?? ''}`
  const [seen, setSeen] = useState(address)
  if (seen !== address) {
    setSeen(address)
    setFilter((f) => ({ ...f, state: linked.state, genre: linked.genre }))
  }
  // The sort lives in the address (?sort=title&dir=desc), so it survives a
  // reload and the menu and the headings agree (field-notes item 19).
  const [urlSort, setSort] = useUrlSort({ key: 'added', dir: 'desc' }, firstDir)
  const sortKey = (sorts.some((s) => s.value === urlSort?.key) ? urlSort!.key : 'added') as FilmFilter['sort']
  const sortDir: SortDir = urlSort?.key === sortKey ? urlSort.dir : firstDir(sortKey)
  const query: FilmFilter = { ...filter, sort: sortKey, dir: sortDir }
  const genres = useQuery(genresQuery).data
  const [search, setSearch] = useState('')
  useEffect(() => {
    const t = window.setTimeout(() => setFilter((f) => ({ ...f, search: search.trim() || undefined })), 250)
    return () => window.clearTimeout(t)
  }, [search])

  const { data: qualities } = useQuery({ ...qualitiesQuery, enabled: admin })
  const { data: profiles } = useQuery({ ...profilesQuery, enabled: admin })
  const profileName = (id: number) => profiles?.find((p) => p.id === id)?.name ?? ''
  const setAddress = (patch: Record<string, unknown>) =>
    void navigate({
      to: '.',
      search: (s: Record<string, unknown>) => ({ ...s, ...patch }),
      replace: true,
      resetScroll: false,
    })
  const setState = (state: FilmState | undefined) => {
    setFilter((f) => ({ ...f, state }))
    setAddress({ state })
  }
  const setGenre = (genre: string | undefined) => {
    setFilter((f) => ({ ...f, genre }))
    setAddress({ genre })
  }
  const active: ActiveFilter[] = [
    filter.state
      ? { key: 'state', label: stateInfo[filter.state].label, onClear: () => setState(undefined) }
      : null,
    filter.search ? { key: 'search', label: `Title: ${filter.search}`, onClear: () => setSearch('') } : null,
    filter.profileId
      ? {
          key: 'profile',
          label: profileName(filter.profileId) || 'Profile',
          onClear: () => setFilter((f) => ({ ...f, profileId: undefined })),
        }
      : null,
    filter.qualityId
      ? {
          key: 'quality',
          label: qualityName(filter.qualityId, qualities) || 'Quality',
          onClear: () => setFilter((f) => ({ ...f, qualityId: undefined })),
        }
      : null,
    filter.genre ? { key: 'genre', label: filter.genre, onClear: () => setGenre(undefined) } : null,
  ].filter((x): x is ActiveFilter => x !== null)
  const clearFilters = () => {
    setSearch('')
    setFilter({ sort: 'added' })
    setAddress({ state: undefined, genre: undefined })
  }
  // The list is asked for by a filter, or by a sort in the address.
  const view = useLibraryView('films', active.length > 0 || !!linked.sort)
  const list = view.shown !== 'rows'
  const chooseView = (v: LibraryView) => {
    if (v === 'rows') {
      // Rows have no filters or sort: leave them behind.
      clearFilters()
      setAddress({ state: undefined, genre: undefined, sort: undefined, dir: undefined })
    }
    view.choose(v)
  }
  const banner = useBanner('film')
  useHeroTop(banner)

  // The visible index range (from the virtualiser) decides which pages load.
  const [range, setRange] = useState<[number, number]>([0, PAGE])
  const pageIdx = useMemo(() => {
    const out = new Set<number>([0])
    for (let p = Math.floor(range[0] / PAGE); p <= Math.floor(range[1] / PAGE); p++) out.add(p)
    return [...out]
  }, [range])
  const pages = useQueries({ queries: pageIdx.map((p) => ({ ...filmsPageQuery(query, p), enabled: list })) })
  const q = pages[0]!
  const byPage = new Map<number, FilmRow[]>()
  pageIdx.forEach((p, i) => {
    const d = pages[i]?.data
    if (d) byPage.set(p, d.items)
  })
  const rowAt = (i: number) => byPage.get(Math.floor(i / PAGE))?.[i % PAGE]
  const first = q.data
  const total = first?.total ?? 0
  const loaded = [...byPage.values()].reduce((n, r) => n + r.length, 0)
  const counts = first?.counts ?? {}
  const all = Object.values(counts).reduce((a, b) => a + b, 0)
  const nextSearch = first?.nextSearchAt ?? 0
  // F29 (v0.4.1): select many and change them together (owners and admins).
  const filterKey = JSON.stringify([
    filter.state,
    filter.search,
    filter.profileId,
    filter.qualityId,
    filter.genre,
  ])
  const sel = useSelection(total, (i) => rowAt(i)?.id, filterKey)
  const selecting = admin && list && sel.on
  // Wanted films say when they were last searched and when the next
  // scheduled search runs (field-notes item 17).
  const searchWords = {
    short: (f: FilmRow) => (f.lastSearchAt ? `searched ${ago(f.lastSearchAt, now)}` : 'not searched yet'),
    long: (f: FilmRow) => searchDetail(f.lastSearchAt, nextSearch, now),
  }

  const titleField = (
    <FilterField label="Title" htmlFor="f-search">
      <input
        id="f-search"
        type="search"
        value={search}
        onChange={(e) => setSearch(e.target.value)}
        placeholder="Filter by title"
        className={cx(fieldCls, 'w-48')}
      />
    </FilterField>
  )
  const sortField = (
    <FilterField label="Sort" htmlFor="f-sort">
      <select
        id="f-sort"
        value={sortKey}
        onChange={(e) => setSort({ key: e.target.value, dir: firstDir(e.target.value) })}
        className={fieldCls}
      >
        {sorts.map((s) => (
          <option key={s.value} value={s.value}>
            {s.label}
          </option>
        ))}
      </select>
    </FilterField>
  )

  return (
    <BrowseProvider>
      <CinematicBanner kind="film" />
      <LibraryHeader
        kind="films"
        title="Films"
        toolbar={
          <>
            <SegmentedControl<LibraryView>
              label="View"
              value={view.shown}
              onChange={chooseView}
              items={[
                { value: 'rows', label: 'Rows' },
                { value: 'grid', label: 'Grid', name: 'Poster grid' },
                { value: 'table', label: 'Table', name: 'Dense table' },
              ]}
            />
            <FilterSheet
              active={active}
              onClear={clearFilters}
              result={list && !q.isPending ? `Show ${total} ${total === 1 ? 'film' : 'films'}` : 'Show films'}
            >
              <div role="group" aria-label="Status" className="flex flex-wrap gap-1.5">
                {chips.map((c) => {
                  const on = filter.state === c.key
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
                      {n !== undefined && list ? (
                        <span className={cx('text-xs font-medium', on ? 'text-brass-ink' : 'text-text-2')}>
                          {n}
                        </span>
                      ) : null}
                    </button>
                  )
                })}
              </div>
              {phone ? titleField : null}
              {admin ? (
                <FilterField label="Profile" htmlFor="f-profile">
                  <select
                    id="f-profile"
                    value={filter.profileId ?? ''}
                    onChange={(e) =>
                      setFilter((f) => ({
                        ...f,
                        profileId: e.target.value ? Number(e.target.value) : undefined,
                      }))
                    }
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
              {qualities?.length ? (
                <FilterField label="Quality" htmlFor="f-quality">
                  <select
                    id="f-quality"
                    value={filter.qualityId ?? ''}
                    onChange={(e) =>
                      setFilter((f) => ({
                        ...f,
                        qualityId: e.target.value ? Number(e.target.value) : undefined,
                      }))
                    }
                    className={fieldCls}
                  >
                    <option value="">Any quality</option>
                    {(qualities ?? [])
                      .filter((q) => q.id > 0 && q.id < 300)
                      .map((q) => (
                        <option key={q.id} value={q.id}>
                          {q.name}
                        </option>
                      ))}
                  </select>
                </FilterField>
              ) : null}
              <FilterField label="Genre" htmlFor="f-genre">
                <select
                  id="f-genre"
                  value={filter.genre ?? ''}
                  onChange={(e) => setGenre(e.target.value || undefined)}
                  className={fieldCls}
                >
                  <option value="">Any genre</option>
                  {(genres ?? []).map((g) => (
                    <option key={g.name} value={g.name}>
                      {g.name} ({g.count})
                    </option>
                  ))}
                </select>
              </FilterField>
              {phone && list ? sortField : null}
            </FilterSheet>
            {list && !phone ? (
              <>
                <span className="flex-1" />
                {titleField}
                {sortField}
              </>
            ) : null}
            {admin && list && !sel.on && total > 0 ? (
              <Button variant="secondary" onClick={sel.start}>
                Select
              </Button>
            ) : null}
          </>
        }
      />

      <div className={cx('flex flex-col gap-[var(--row-gap)] pt-5', selecting ? 'pb-40' : 'pb-14')}>
        {!list ? (
          <LibraryRowsView
            kind="film"
            empty={<EmptyFilms filtered={false} onClear={clearFilters} onAdd={openPalette} admin={admin} />}
          />
        ) : (
          <div className="gut flex flex-col gap-5">
            {selecting ? (
              <p className="t-small m-0">
                Tick the titles to change, or Select all {total}. Shift picks a run, Ctrl A every match, and
                Escape finishes.
              </p>
            ) : null}
            <p className="t-small m-0" role="status">
              {q.isPending
                ? 'Loading films…'
                : `Showing ${loaded} of ${total}${filter.state ? ` · ${stateInfo[filter.state].label.toLowerCase()}` : ''} · sorted by ${sortWords(sortKey, sortDir)}`}
            </p>
            {admin && filter.state === 'wanted' ? (
              <SearchAllWanted
                label="Search all wanted"
                count={total}
                body={{
                  kind: 'film',
                  filter: {
                    search: filter.search,
                    profileId: filter.profileId,
                    qualityId: filter.qualityId,
                    genre: filter.genre,
                  },
                }}
              />
            ) : null}
            {q.isError ? (
              <ErrorPanel error={q.error} onRetry={() => void q.refetch()} />
            ) : q.isPending ? (
              <Skeletons />
            ) : total === 0 ? (
              <EmptyFilms
                filtered={active.length > 0}
                onClear={clearFilters}
                onAdd={openPalette}
                admin={admin}
              />
            ) : view.shown === 'grid' ? (
              <VirtualGrid
                rowAt={rowAt}
                total={total}
                onRange={setRange}
                quality={(id) => qualityName(id, qualities)}
                profile={profileName}
                search={searchWords}
                admin={admin}
                sel={admin ? sel : undefined}
              />
            ) : (
              <VirtualTable
                rowAt={rowAt}
                sort={{ key: sortKey, dir: sortDir }}
                onSort={(key) => setSort(nextSort({ key: sortKey, dir: sortDir }, key, firstDir(key)))}
                total={total}
                onRange={setRange}
                quality={(id) => qualityName(id, qualities)}
                profile={profileName}
                search={searchWords}
                admin={admin}
                sel={admin ? sel : undefined}
              />
            )}
          </div>
        )}
      </div>
      {admin && list ? (
        <BulkLayer
          kind="film"
          sel={sel}
          total={total}
          filter={{
            search: filter.search,
            state: filter.state,
            profileId: filter.profileId,
            qualityId: filter.qualityId,
            genre: filter.genre,
          }}
        />
      ) : null}
    </BrowseProvider>
  )
}

interface ListProps {
  rowAt: (i: number) => FilmRow | undefined
  total: number
  /** Called with the first and last row index near the viewport. */
  onRange: (r: [number, number]) => void
  quality: (id: number) => string
  profile: (id: number) => string
  search: { short: (f: FilmRow) => string; long: (f: FilmRow) => string }
  admin: boolean
  /** Select mode (F29): a box on each title; long-press starts it on a phone. */
  sel?: Selection
}

/** Reports the visible row range when it changes. */
function useReportRange(first: number, last: number, onRange: (r: [number, number]) => void) {
  useEffect(() => {
    onRange([first, last])
  }, [first, last, onRange])
}

/**
 * Tracks a list element's width and its offset from the top of the page
 * (the window virtualiser's scroll margin), via ResizeObserver callbacks.
 */
function useBox() {
  const [el, setEl] = useState<HTMLDivElement | null>(null)
  // Start narrow: a wide first guess lays out too many columns, and on a
  // phone that widens the layout viewport, which the measurement then keeps.
  const [box, setBox] = useState({ width: 0, top: 0 })
  useLayoutEffect(() => {
    if (!el) return
    const measure = () =>
      setBox({ width: el.clientWidth, top: el.getBoundingClientRect().top + window.scrollY })
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    ro.observe(document.body)
    return () => ro.disconnect()
  }, [el])
  return [setEl, box] as const
}

function VirtualGrid({ rowAt, total, onRange, quality, profile, search, admin, sel }: ListProps) {
  const [ref, box] = useBox()
  const { cols, cardW, rowH } = gridFit(box.width)
  const lines = Math.ceil(total / cols)
  const v = useWindowVirtualizer({
    count: lines,
    estimateSize: () => rowH + GAP_Y,
    overscan: 3,
    scrollMargin: box.top,
  })
  const items = v.getVirtualItems()
  const firstLine = items[0]?.index ?? 0
  const lastLine = items.at(-1)?.index ?? 0
  useReportRange(firstLine * cols, (lastLine + 1) * cols, onRange)
  const base = urlBase()

  return (
    <div
      ref={ref}
      style={{ height: v.getTotalSize(), position: 'relative', overflowX: 'clip' }}
      role="list"
      aria-label={`Films, ${total}`}
    >
      {items.map((line) => (
        <div
          key={line.key}
          className="absolute left-0 top-0 flex w-full"
          style={{ transform: `translateY(${line.start - v.options.scrollMargin}px)`, gap: GAP_X }}
        >
          {Array.from({ length: cols }, (_, c) => {
            const f = rowAt(line.index * cols + c)
            if (!f) {
              return line.index * cols + c < total ? <GhostCard key={c} width={cardW} /> : null
            }
            const index = line.index * cols + c
            return (
              <SelectableCard key={f.id} width={cardW} sel={sel} id={f.id} index={index} title={f.title}>
                <PosterCard
                  size="fluid"
                  title={f.title}
                  image={imageUrl(base, 'w342', f.posterPath)}
                  artIndex={f.id}
                  badge={filmBadge(f)}
                  progress={f.state === 'downloading' ? f.progress : undefined}
                  meta={[
                    f.year || '',
                    statusLine(
                      f,
                      quality(f.fileQualityId),
                      profile(f.profileId),
                      f.state === 'wanted' ? search.short(f) : undefined,
                    ),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                  renderLink={(props, children) => (
                    <TitleLink kind="film" tmdbId={f.tmdbId} {...props}>
                      {children}
                    </TitleLink>
                  )}
                  overlay={
                    admin && f.state === 'wanted' ? (
                      <SearchOneButton
                        kind="film"
                        id={f.id}
                        title={f.title}
                        className="rounded-control !bg-scrim-strong"
                        overlay
                      />
                    ) : undefined
                  }
                />
              </SelectableCard>
            )
          })}
        </div>
      ))}
    </div>
  )
}

function GhostCard({ width }: { width: number }) {
  return (
    <span aria-hidden="true" className="flex flex-none flex-col gap-2" style={{ width }}>
      <span className="skel block" style={{ width, height: Math.round(width * 1.5) }} />
      <span className="skel block h-3 w-3/4" />
    </span>
  )
}

function Skeletons() {
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-7" aria-hidden="true">
      {Array.from({ length: 8 }, (_, i) => (
        <Skeleton key={i} shape="card" />
      ))}
    </div>
  )
}

function VirtualTable({
  rowAt,
  total,
  onRange,
  quality,
  profile,
  search,
  admin,
  sort,
  onSort,
  sel,
}: ListProps & { sort: SortState; onSort: (key: string) => void }) {
  const [ref, box] = useBox()
  const v = useWindowVirtualizer({
    count: total,
    estimateSize: () => ROW_H,
    overscan: 10,
    scrollMargin: box.top,
  })
  const items = v.getVirtualItems()
  useReportRange(items[0]?.index ?? 0, items.at(-1)?.index ?? 0, onRange)
  const picking = !!sel?.on
  const cols = picking
    ? 'grid grid-cols-[52px_minmax(220px,2.4fr)_70px_150px_130px_90px_150px_minmax(200px,1.6fr)_96px] items-center'
    : 'grid grid-cols-[minmax(220px,2.4fr)_70px_150px_130px_90px_150px_minmax(200px,1.6fr)_96px] items-center'
  return (
    <div
      className="overflow-x-auto rounded-md border border-line bg-panel"
      tabIndex={0}
      role="region"
      aria-label="Films table"
    >
      <div role="table" aria-label="Films" aria-rowcount={total + 1} className="min-w-[1080px] text-sm">
        <div
          role="row"
          className={cx(
            cols,
            'border-b border-line font-mono text-[11px] uppercase tracking-[0.12em] text-muted',
          )}
        >
          {picking ? (
            <span role="columnheader" className="px-2 py-3">
              <span className="sr-only">Selected</span>
            </span>
          ) : null}
          {(
            [
              ['Title', 'title'],
              ['Year', 'year'],
              ['Status', 'status'],
              ['Quality', 'quality'],
              ['Size', 'size'],
              ['Profile', 'profile'],
              ['Detail', ''],
            ] as const
          ).map(([h, key]) => {
            const active = key !== '' && sort.key === key
            return (
              <span
                key={h}
                role="columnheader"
                aria-sort={key ? ariaSort(active, sort.dir) : undefined}
                className={cx('px-3.5 font-medium', key ? 'py-1' : 'py-3', key === 'size' && 'text-right')}
              >
                {key ? (
                  <SortHeading
                    label={h}
                    active={active}
                    dir={sort.dir}
                    align={key === 'size' ? 'right' : undefined}
                    onClick={() => onSort(key)}
                  />
                ) : (
                  h
                )}
              </span>
            )
          })}
          <span role="columnheader" className="px-3.5 py-3">
            <span className="sr-only">Actions</span>
          </span>
        </div>
        <div ref={ref} style={{ height: v.getTotalSize(), position: 'relative' }}>
          {items.map((it) => {
            const f = rowAt(it.index)
            return (
              <div
                key={it.key}
                role="row"
                aria-rowindex={it.index + 2}
                className={cx(cols, 'absolute left-0 top-0 w-full border-b border-line')}
                style={{ height: ROW_H, transform: `translateY(${it.start - v.options.scrollMargin}px)` }}
              >
                {f ? (
                  <>
                    {picking && sel ? (
                      <span role="cell" className="px-1">
                        <SelectCheck
                          checked={sel.has(f.id)}
                          label={f.title}
                          onToggle={(shift) => sel.toggle(f.id, it.index, shift)}
                        />
                      </span>
                    ) : null}
                    <span role="cell" className="px-3.5">
                      <TitleLink
                        kind="film"
                        tmdbId={f.tmdbId}
                        className="flex min-h-11 items-center font-semibold text-text no-underline hover:text-brass-light"
                      >
                        {f.title}
                      </TitleLink>
                    </span>
                    <span role="cell" className="px-3.5 font-mono text-[13px] text-text-2">
                      {f.year || '—'}
                    </span>
                    <span role="cell" className="px-3.5">
                      <StatusPill tone={stateInfo[f.state].tone} symbol={stateInfo[f.state].symbol}>
                        {f.state === 'downloading'
                          ? `${Math.round(f.progress * 100)}%`
                          : stateInfo[f.state].label}
                      </StatusPill>
                    </span>
                    <span role="cell" className="px-3.5 font-mono text-[13px]">
                      {quality(f.fileQualityId) || '—'}
                    </span>
                    <span role="cell" className="px-3.5 text-right font-mono text-[13px] text-text-2">
                      {f.fileSize ? formatBytes(f.fileSize) : '—'}
                    </span>
                    <span role="cell" className="min-w-0 px-3.5 text-[13px] text-text-2">
                      <span className="block truncate" title={profile(f.profileId)}>
                        {profile(f.profileId)}
                      </span>
                    </span>
                    <span role="cell" className="px-3.5 font-mono text-xs text-text-2">
                      {f.state === 'downloading' ? (
                        <SegmentedProgress value={f.progress} segments={16} height={6} decorative />
                      ) : (
                        statusLine(
                          f,
                          quality(f.fileQualityId),
                          profile(f.profileId),
                          f.state === 'wanted' ? search.long(f) : undefined,
                        )
                      )}
                    </span>
                    <span role="cell" className="px-2">
                      {admin && f.state === 'wanted' ? (
                        <SearchOneButton kind="film" id={f.id} title={f.title} variant="quiet" />
                      ) : null}
                    </span>
                  </>
                ) : (
                  <span
                    role="cell"
                    className={cx(
                      picking ? 'col-span-9' : 'col-span-8',
                      'px-3.5 font-mono text-xs text-muted',
                    )}
                  >
                    Loading…
                  </span>
                )}
              </div>
            )
          })}
        </div>
      </div>
    </div>
  )
}

function EmptyFilms({
  filtered,
  onClear,
  onAdd,
  admin,
}: {
  filtered: boolean
  onClear: () => void
  onAdd: () => void
  admin: boolean
}) {
  return (
    <div className="flex flex-col items-center gap-3 rounded-card border border-dashed border-line-strong px-6 py-16 text-center">
      <svg
        aria-hidden="true"
        width="56"
        height="56"
        viewBox="0 0 56 56"
        fill="none"
        stroke="var(--ok)"
        strokeWidth="1.5"
        strokeLinecap="round"
      >
        <circle cx="28" cy="28" r="24" />
        <path d="M28 8v5M8 28h5M43 28h5M28 28l10-8" />
      </svg>
      <h2 className="t-section m-0">{filtered ? 'Nothing here' : 'No films yet'}</h2>
      <span className="max-w-[420px] text-[15px] leading-normal text-text-2">
        {filtered
          ? 'No films match these filters.'
          : 'Add a first film from TMDB. StayArrwhile will search your indexers and keep it up to date.'}
      </span>
      {filtered ? (
        <Button variant="secondary" onClick={onClear}>
          Show all films
        </Button>
      ) : admin ? (
        <Button variant="primary" onClick={onAdd}>
          Add a film
        </Button>
      ) : null}
    </div>
  )
}
