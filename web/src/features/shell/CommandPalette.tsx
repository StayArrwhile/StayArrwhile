import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Command } from 'cmdk'
import { Dialog } from 'radix-ui'
import { useEffect, useRef, useState } from 'react'
import { urlBase } from '@/api/client'
import { commandSearchQuery, imageUrl, type FilmRow, type LookupResult } from '@/api/films'
import type { DiscoverItem } from '@/api/discover'
import { askQuery, type AskResult } from '@/api/household'
import { useLogout, useRunSchedule } from '@/api/queries'
import type { SeriesLookup, SeriesRow } from '@/api/series'
import { seriesState } from '@/features/series/seriesStatus'
import { pageOfPath, pagePath } from '@/app/pages'
import { extraPages, sections, settingsSections } from '@/app/sections'
import { findSettings } from '@/app/settingsIndex'
import { bridgeHome } from '@/app/nav'
import { Button, CloseIcon, cx, HelmIcon, SearchIcon } from '@/components/primitives'
import { AddArtistDialog } from '@/features/music/AddArtist'
import { stateInfo } from '@/features/films/filmStatus'
import { formatBytes } from '@/lib/format'
import { AddButton } from '@/features/add/AddButton'
import { TitleActions, TitleFacts } from '@/features/discover/DiscoverRow'
import { PageIcon, PlaceIcon } from './pageIcons'
import { useShell } from './ShellContext'
import { emptyWords, resultsWord, searchPending } from './paletteWords'
import { useMediaQuery } from './useIsPhone'

const itemCls =
  'flex min-h-11 cursor-pointer items-center justify-between gap-3 rounded-sm px-3 text-sm text-text ' +
  'data-[selected=true]:bg-panel-active'
const groupCls =
  '[&_[cmdk-group-heading]]:type-label [&_[cmdk-group-heading]]:px-3 [&_[cmdk-group-heading]]:pb-1 [&_[cmdk-group-heading]]:pt-3'

type Pick =
  | { kind: 'lib'; film: FilmRow }
  | { kind: 'new'; film: LookupResult }
  | { kind: 'slib'; series: SeriesRow }
  | { kind: 'snew'; series: SeriesLookup }
  | { kind: 'ask'; item: DiscoverItem }
  | null

/**
 * ⌘K palette: your library, new films from TMDB and actions, with a
 * preview panel that adds a film (and searches) in one step.
 */
/**
 * Keys pressed on the preview's own controls (Enter on "Add", arrows in a
 * select) belong to them: cmdk's list handler would otherwise take Enter
 * and pick the highlighted result again. Escape still reaches the dialog.
 */
function keepKeys(el: HTMLDivElement | null) {
  if (!el) return
  const stop = (e: KeyboardEvent) => {
    if (e.key !== 'Escape' && e.target !== el) e.stopPropagation()
  }
  el.addEventListener('keydown', stop)
  return () => el.removeEventListener('keydown', stop)
}

export function CommandPalette({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
}) {
  const navigate = useNavigate()
  const { admin, canSee, landing } = useShell()
  const runSchedule = useRunSchedule()
  const logout = useLogout()
  const [q, setQ] = useState('')
  const [debounced, setDebounced] = useState('')
  const [value, setValue] = useState('')
  // Item 96: below 768 px there is no room beside the list, so a row that
  // opens a preview (a title to add) opens it as a second step that fills
  // the palette, with Back to the results as they were.
  const narrow = useMediaQuery('(max-width: 767.98px)')
  const [stepIn, setStepIn] = useState(false)
  const listRef = useRef<HTMLDivElement>(null)
  const listTop = useRef(0)
  const inputRef = useRef<HTMLInputElement>(null)
  const previewHeading = useRef<HTMLHeadingElement>(null)
  const preview = (v: string) => {
    setValue(v)
    if (narrow) {
      listTop.current = listRef.current?.scrollTop ?? 0
      setStepIn(true)
    }
  }
  const back = () => {
    setStepIn(false)
    window.requestAnimationFrame(() => {
      if (listRef.current) listRef.current.scrollTop = listTop.current
      inputRef.current?.focus()
    })
  }
  const secondStep = narrow && stepIn
  useEffect(() => {
    if (secondStep) previewHeading.current?.focus()
  }, [secondStep])
  useEffect(() => {
    const t = window.setTimeout(() => setDebounced(q.trim()), 200)
    return () => window.clearTimeout(t)
  }, [q])
  const search = useQuery({ ...commandSearchQuery(debounced), enabled: open && debounced.length >= 2 })
  const commandsOnly = q.startsWith('>')
  const library = commandsOnly ? [] : (search.data?.library ?? [])
  const tmdb = commandsOnly ? [] : (search.data?.tmdb ?? []).filter((t) => !t.filmId)
  const libSeries = commandsOnly ? [] : (search.data?.series ?? [])
  const tmdbSeries = commandsOnly ? [] : (search.data?.tmdbSeries ?? []).filter((t) => !t.seriesId)
  const libArtists = commandsOnly ? [] : (search.data?.artists ?? [])
  // Members ask for new titles (item 122: a row opens the title's details first).
  const asking =
    !admin && !commandsOnly && debounced.length >= 2 && (canSee('discover') || canSee('requests'))
  const ask = useQuery({ ...askQuery(debounced), enabled: open && asking })
  const askRows = asking ? (ask.data ?? []).filter((r) => r.action !== 'open' && r.action !== 'none') : []
  // A search on its way keeps the last results or says "Searching…" (paletteWords.ts).
  const pending = searchPending(q, debounced, commandsOnly, search.isFetching || (asking && ask.isFetching))
  // Phase 8: MusicBrainz is asked only on request (one request a second).
  const [artistTerm, setArtistTerm] = useState<string | null>(null)

  const pick: Pick = (() => {
    if (value.startsWith('lib:')) {
      const f = library.find((x) => `lib:${x.id}` === value)
      return f ? { kind: 'lib', film: f } : null
    }
    if (value.startsWith('new:')) {
      const f = tmdb.find((x) => `new:${x.tmdbId}` === value)
      return f ? { kind: 'new', film: f } : null
    }
    if (value.startsWith('slib:')) {
      const s = libSeries.find((x) => `slib:${x.id}` === value)
      return s ? { kind: 'slib', series: s } : null
    }
    if (value.startsWith('ask:')) {
      const r = askRows.find((x) => `ask:${askKey(x)}` === value)
      return r ? { kind: 'ask', item: asDiscoverItem(r) } : null
    }
    if (value.startsWith('snew:')) {
      const s = tmdbSeries.find((x) => `snew:${x.tmdbId}` === value)
      return s ? { kind: 'snew', series: s } : null
    }
    return null
  })()

  const go = (to: string, hash?: string) => {
    onOpenChange(false)
    void navigate({ to, hash })
  }
  const showPreview = !!pick && !commandsOnly
  const matchesQ = (label: string) => !q || commandsOnly || label.toLowerCase().includes(q.toLowerCase())
  // F7: members only go to the pages the owner allowed them.
  // Found on disk and the music inbox are Library pages outside the rail.
  const goSections = [...sections, extraPages['/library/found']!, extraPages['/music/inbox']!]
    .filter((s) => {
      if (s.admin) return admin
      const page = pageOfPath(s.path)
      return page ? canSee(page) : true
    })
    .filter((s) => s.path !== '/settings')
    .filter((s) => matchesQ(s.label))
  const goSettings = admin ? settingsSections.filter((s) => matchesQ(s.label)) : []
  // v0.3.3: a setting found by its group or its field's label opens its group.
  const onBridge = admin && !commandsOnly ? findSettings(q) : []
  // The bridge (the admin side) is found by its name and by the words
  // someone who doesn't know the name would type.
  const bridgeWords = ['the bridge', 'settings', 'manage', 'admin', 'upkeep']
  const goBridge =
    admin &&
    (!q ||
      commandsOnly ||
      bridgeWords.some((w) => w.includes(q.toLowerCase()) || q.toLowerCase().includes(w)))

  return (
    <>
      {admin ? (
        <AddArtistDialog
          key={artistTerm ?? ''}
          open={artistTerm !== null}
          onOpenChange={(o) => {
            if (!o) setArtistTerm(null)
          }}
          initialTerm={artistTerm ?? ''}
        />
      ) : null}
      <Dialog.Root
        open={open}
        onOpenChange={(o) => {
          onOpenChange(o)
          if (!o) {
            setQ('')
            setValue('')
            setStepIn(false)
          }
        }}
      >
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
          <Dialog.Content
            aria-describedby={undefined}
            className={cx(
              // v0.3.0: the whole screen on a phone (it opens from the bar's
              // magnifier); a panel near the top from 640 px, as before.
              // Full screen on a phone: below the status bar, above the home bar (item 70).
              'fixed inset-0 z-50 flex flex-col bg-panel pt-[var(--safe-top)] pb-[var(--safe-bottom)] outline-none phone:pt-0 phone:pb-0',
              'phone:inset-auto phone:left-1/2 phone:top-[max(8vh,calc(var(--safe-top)+12px))] phone:block phone:-translate-x-1/2 phone:rounded-md phone:border phone:border-line-strong',
              showPreview ? 'phone:w-[min(980px,96vw)]' : 'phone:w-[min(640px,94vw)]',
            )}
          >
            <Dialog.Title className="sr-only">Search, add or run a command</Dialog.Title>
            <Command
              label="Search, add or run a command"
              loop
              shouldFilter={false}
              value={value}
              onValueChange={setValue}
            >
              <div className="flex items-center gap-2.5 border-b border-line px-4">
                <SearchIcon className="text-text-2" />
                <Command.Input
                  ref={inputRef}
                  value={q}
                  onValueChange={(v) => {
                    setQ(v)
                    setStepIn(false)
                  }}
                  placeholder="Search films, series and artists, add new ones, or type > for commands"
                  className="h-14 flex-1 border-0 bg-transparent font-sans text-base text-text outline-none placeholder:text-muted"
                />
                <span className="font-mono text-xs text-text-2" role="status">
                  {search.isFetching || (asking && ask.isFetching)
                    ? 'searching…'
                    : debounced.length >= 2 && !commandsOnly
                      ? resultsWord(
                          library.length +
                            tmdb.length +
                            libSeries.length +
                            tmdbSeries.length +
                            libArtists.length +
                            askRows.length,
                        )
                      : ''}
                </span>
                <Dialog.Close
                  aria-label="Close search"
                  className="-mr-2 flex h-11 w-11 flex-none items-center justify-center border-0 bg-transparent text-text-2 phone:hidden"
                >
                  <CloseIcon />
                </Dialog.Close>
              </div>
              <div className={cx('grid', showPreview && 'md:grid-cols-[minmax(0,1fr)_360px]')}>
                <Command.List
                  ref={listRef}
                  className={cx(
                    'max-h-[calc(100dvh-58px)] overflow-y-auto p-2 phone:max-h-[62vh]',
                    secondStep && 'hidden',
                  )}
                >
                  <Command.Empty className="px-3 py-6 text-sm text-text-2">
                    {emptyWords(pending, debounced, q)}
                  </Command.Empty>
                  {library.length + libSeries.length + libArtists.length > 0 ? (
                    <Command.Group heading="In library" className={groupCls}>
                      {libArtists.map((a) => (
                        <Command.Item
                          key={`a${a.id}`}
                          value={`alib:${a.id}`}
                          onSelect={() => go(`/music/${a.id}`)}
                          className={itemCls}
                        >
                          <span
                            aria-hidden="true"
                            className="h-10 w-10 flex-none rounded-full border-2 border-teal"
                          />
                          <span className="flex min-w-0 flex-1 flex-col">
                            <span className="truncate font-semibold">{a.name}</span>
                            <span className="font-mono text-xs text-text-2">artist · {a.status}</span>
                          </span>
                          <span className="whitespace-nowrap font-mono text-[11px] font-semibold uppercase tracking-[0.06em] text-text-2">
                            {a.tag}
                          </span>
                        </Command.Item>
                      ))}
                      {libSeries.map((s) => (
                        <Command.Item
                          key={`s${s.id}`}
                          value={`slib:${s.id}`}
                          onSelect={() => go(`/title/series/${s.tmdbId}`)}
                          className={itemCls}
                        >
                          <Thumb path={s.posterPath} />
                          <span className="flex min-w-0 flex-1 flex-col">
                            <span className="truncate font-semibold">{s.title}</span>
                            <span className="font-mono text-xs text-text-2">
                              series · {s.year || '—'} · {s.onDisk}/{s.episodes} episodes
                            </span>
                          </span>
                          <span className="whitespace-nowrap font-mono text-[11px] font-semibold uppercase tracking-[0.06em] text-text-2">
                            {seriesState[s.state].symbol} {seriesState[s.state].label}
                          </span>
                        </Command.Item>
                      ))}
                      {library.map((f) => (
                        <Command.Item
                          key={f.id}
                          value={`lib:${f.id}`}
                          onSelect={() => go(`/title/film/${f.tmdbId}`)}
                          className={itemCls}
                        >
                          <Thumb path={f.posterPath} />
                          <span className="flex min-w-0 flex-1 flex-col">
                            <span className="truncate font-semibold">{f.title}</span>
                            <span className="font-mono text-xs text-text-2">film · {f.year || '—'}</span>
                          </span>
                          <span className="whitespace-nowrap font-mono text-[11px] font-semibold uppercase tracking-[0.06em] text-text-2">
                            {stateInfo[f.state].symbol} {stateInfo[f.state].label}
                          </span>
                        </Command.Item>
                      ))}
                    </Command.Group>
                  ) : null}
                  {asking && !ask.isLoading ? (
                    <AskGroup rows={askRows} onPick={(r) => preview(`ask:${askKey(r)}`)} />
                  ) : null}
                  {admin && tmdbSeries.length > 0 ? (
                    <Command.Group heading="Add new series · TMDB" className={groupCls}>
                      {tmdbSeries.map((s) => (
                        <Command.Item
                          key={`sn${s.tmdbId}`}
                          value={`snew:${s.tmdbId}`}
                          onSelect={() => preview(`snew:${s.tmdbId}`)}
                          className={itemCls}
                        >
                          <Thumb path={s.posterPath} />
                          <span className="flex min-w-0 flex-1 flex-col">
                            <span className="truncate font-semibold">{s.title}</span>
                            <span className="font-mono text-xs text-text-2">
                              series · {s.year || '—'} · TMDB
                            </span>
                          </span>
                          <span className="whitespace-nowrap font-mono text-[11px] font-semibold uppercase tracking-[0.06em] text-teal">
                            + Not in library
                          </span>
                        </Command.Item>
                      ))}
                    </Command.Group>
                  ) : null}
                  {admin && (tmdb.length > 0 || search.data?.tmdbError) ? (
                    <Command.Group heading="Add new · TMDB" className={groupCls}>
                      {search.data?.tmdbError ? (
                        <Command.Item value="tmdb-error" disabled className={itemCls + ' cursor-default'}>
                          <span className="text-warn">
                            <span aria-hidden="true">▲ </span>
                            {search.data.tmdbError}
                          </span>
                        </Command.Item>
                      ) : null}
                      {tmdb.map((f) => (
                        <Command.Item
                          key={f.tmdbId}
                          value={`new:${f.tmdbId}`}
                          onSelect={() => preview(`new:${f.tmdbId}`)}
                          className={itemCls}
                        >
                          <Thumb path={f.posterPath} />
                          <span className="flex min-w-0 flex-1 flex-col">
                            <span className="truncate font-semibold">{f.title}</span>
                            <span className="font-mono text-xs text-text-2">
                              film · {f.year || '—'} · TMDB
                            </span>
                          </span>
                          <span className="whitespace-nowrap font-mono text-[11px] font-semibold uppercase tracking-[0.06em] text-teal">
                            + Not in library
                          </span>
                        </Command.Item>
                      ))}
                    </Command.Group>
                  ) : null}
                  {goSections.length + goSettings.length > 0 || goBridge ? (
                    <Command.Group heading="Go to" className={groupCls}>
                      {goBridge ? (
                        <Command.Item
                          value="go the bridge settings manage admin"
                          keywords={bridgeWords}
                          onSelect={() => go(bridgeHome)}
                          className={itemCls}
                        >
                          <span className="flex items-center gap-2.5">
                            <HelmIcon size={18} className="flex-none text-text-2" />
                            The bridge
                          </span>
                          <span className="text-xs text-text-2">Settings and upkeep</span>
                        </Command.Item>
                      ) : null}
                      {goSections.map((s) => (
                        <Command.Item
                          key={s.path}
                          value={`go ${s.label}`}
                          onSelect={() =>
                            go(s.path === '/' && !admin ? pagePath('overview', landing) : s.path)
                          }
                          className={itemCls}
                        >
                          <span className="flex items-center gap-2.5">
                            <PlaceIcon path={s.path} size={18} className="flex-none text-text-2" />
                            {s.label}
                          </span>
                        </Command.Item>
                      ))}
                      {goSettings.map((s) => (
                        <Command.Item
                          key={s.slug}
                          value={`settings ${s.label}`}
                          onSelect={() => go(`/settings/${s.slug}`)}
                          className={itemCls}
                        >
                          <span className="flex items-center gap-2.5">
                            <PageIcon path="/settings" size={18} className="flex-none text-text-2" />
                            Settings · {s.label}
                          </span>
                        </Command.Item>
                      ))}
                    </Command.Group>
                  ) : null}
                  {onBridge.length > 0 ? (
                    <Command.Group heading="On the bridge" className={groupCls}>
                      {onBridge.map(({ entry, field }) => (
                        <Command.Item
                          key={`${entry.path}#${entry.hash}:${field ?? ''}`}
                          value={`setting ${entry.path}#${entry.hash} ${field ?? entry.group}`}
                          onSelect={() => go(entry.path, entry.hash)}
                          className={itemCls}
                        >
                          <span className="flex items-center gap-2.5">
                            <PageIcon path={entry.path} size={18} className="flex-none text-text-2" />
                            {field ?? entry.group}
                          </span>
                          <span className="text-xs text-text-2">
                            {entry.page}
                            {field ? ` · ${entry.group}` : ''}
                          </span>
                        </Command.Item>
                      ))}
                    </Command.Group>
                  ) : null}
                  {pending ? null : (
                    <Command.Group heading="Actions" className={groupCls}>
                      {admin && !commandsOnly && debounced.length >= 2 ? (
                        <Command.Item
                          value="find artist on musicbrainz"
                          onSelect={() => {
                            setArtistTerm(debounced)
                            onOpenChange(false)
                          }}
                          className={itemCls}
                        >
                          Find the artist “{debounced}” on MusicBrainz
                        </Command.Item>
                      ) : null}
                      {admin ? (
                        <>
                          <Command.Item
                            value="run rss sync now"
                            onSelect={() => {
                              runSchedule.mutate('rss_sync')
                              onOpenChange(false)
                            }}
                            className={itemCls}
                          >
                            Run RSS sync now
                          </Command.Item>
                          <Command.Item
                            value="search for missing films"
                            onSelect={() => {
                              runSchedule.mutate('missing_search')
                              onOpenChange(false)
                            }}
                            className={itemCls}
                          >
                            Search for every wanted film
                          </Command.Item>
                          <Command.Item
                            value="run self-test live updates"
                            onSelect={() => {
                              runSchedule.mutate('selftest')
                              go('/settings/general')
                            }}
                            className={itemCls}
                          >
                            Run the self-test (checks live updates)
                          </Command.Item>
                        </>
                      ) : null}
                      <Command.Item
                        value="sign out log out"
                        onSelect={() => {
                          onOpenChange(false)
                          logout.mutate(undefined, {
                            onSettled: () => void navigate({ to: '/login', search: { reason: 'out' } }),
                          })
                        }}
                        className={itemCls}
                      >
                        Sign out
                      </Command.Item>
                    </Command.Group>
                  )}
                </Command.List>
                {showPreview && pick ? (
                  <div
                    ref={keepKeys}
                    aria-live={secondStep ? undefined : 'polite'}
                    data-palette-preview={secondStep ? 'step' : 'side'}
                    className={cx(
                      'border-line p-4',
                      secondStep
                        ? 'block max-h-[calc(100dvh-58px)] overflow-y-auto phone:max-h-[62vh]'
                        : 'hidden border-l md:block',
                    )}
                  >
                    {secondStep ? (
                      <button
                        type="button"
                        onClick={back}
                        className="mb-3 -ml-2 inline-flex min-h-11 items-center gap-1.5 rounded-control border-0 bg-transparent px-2 font-sans text-sm font-semibold text-text"
                      >
                        <span aria-hidden="true">‹</span> Back to the results
                      </button>
                    ) : null}
                    {pick.kind === 'ask' ? (
                      <AskPreview
                        key={askKey(pick.item)}
                        item={pick.item}
                        headingRef={previewHeading}
                        onDetails={() => onOpenChange(false)}
                      />
                    ) : pick.kind === 'new' ? (
                      <NewTitlePreview
                        key={`film-${pick.film.tmdbId}`}
                        kind="film"
                        tmdbId={pick.film.tmdbId}
                        title={pick.film.title}
                        year={pick.film.year}
                        posterPath={pick.film.posterPath}
                        overview={pick.film.overview}
                        headingRef={previewHeading}
                        onDone={() => go(`/title/film/${pick.film.tmdbId}`)}
                      />
                    ) : pick.kind === 'snew' ? (
                      <NewTitlePreview
                        key={`series-${pick.series.tmdbId}`}
                        kind="series"
                        tmdbId={pick.series.tmdbId}
                        title={pick.series.title}
                        year={pick.series.year}
                        posterPath={pick.series.posterPath}
                        overview={pick.series.overview}
                        where={pick.series.country}
                        headingRef={previewHeading}
                        onDone={() => go(`/title/series/${pick.series.tmdbId}`)}
                      />
                    ) : pick.kind === 'slib' ? (
                      <SeriesLibraryPreview
                        series={pick.series}
                        onOpen={() => go(`/title/series/${pick.series.tmdbId}`)}
                      />
                    ) : (
                      <LibraryPreview film={pick.film} onOpen={() => go(`/title/film/${pick.film.tmdbId}`)} />
                    )}
                  </div>
                ) : null}
              </div>
              {/* Item 96: no keyboard hints on a phone. */}
              <div className="flex flex-wrap gap-4 border-t border-line px-4 py-2.5 font-mono text-xs text-text-2 max-md:hidden">
                <span>
                  <kbd className="rounded-sm border border-line-strong px-1">↑↓</kbd> move
                </span>
                <span>
                  <kbd className="rounded-sm border border-line-strong px-1">↵</kbd> open or preview
                </span>
                <span>
                  type <span className="text-brass">&gt;</span> for commands only
                </span>
              </div>
            </Command>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </>
  )
}

const askKey = (r: { kind: string; tmdbId: number }) => `${r.kind}-${r.tmdbId}`

/** An ask row as Discover's item, so its preview is Discover's peek: the same facts and buttons. */
function asDiscoverItem(r: AskResult): DiscoverItem {
  return { ...r, backdropPath: '', rating: 0, date: '' }
}

/**
 * Members ask for new titles from ⌘K (they can't add them directly). A row
 * (a tap, or ↵) opens the title's details first, as Discover's peek sheet
 * does, with Ask or Me too there: nothing is asked for from the list itself
 * (item 122), so a remake or a same-named series can be told apart first.
 */
function AskGroup({ rows, onPick }: { rows: AskResult[]; onPick: (r: AskResult) => void }) {
  return (
    <Command.Group heading="Ask for it" className={groupCls}>
      {rows.length === 0 ? (
        <Command.Item value="ask-none" disabled className={itemCls + ' cursor-default'}>
          <span className="text-text-2">Nothing new to ask for. Try another title.</span>
        </Command.Item>
      ) : null}
      {rows.map((r) => (
        <Command.Item
          key={askKey(r)}
          value={`ask:${askKey(r)}`}
          onSelect={() => onPick(r)}
          className={itemCls}
        >
          <Thumb path={r.posterPath} />
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="truncate font-semibold">{r.title}</span>
            <span className="font-mono text-xs text-text-2">
              {r.kind} · {r.year || '—'} · {r.note}
            </span>
          </span>
          <span className="whitespace-nowrap font-mono text-[11px] font-semibold uppercase tracking-[0.06em] text-brass">
            {r.action === 'asked' ? '✓ Asked' : r.action === 'metoo' ? 'Me too' : 'Ask'}
          </span>
        </Command.Item>
      ))}
    </Command.Group>
  )
}

/**
 * A title a member may ask for, in the search's preview: Discover's peek
 * (the poster, the facts and where it stands, what it is about) with Ask,
 * Me too or ✓ Asked as its one action, and Details for the title's page.
 * It is drawn from the search's live answer, so Ask becomes ✓ Asked.
 */
function AskPreview({
  item,
  headingRef,
  onDetails,
}: {
  item: DiscoverItem
  /** The title's heading, which the phone's second step focuses (item 96). */
  headingRef?: React.Ref<HTMLHeadingElement>
  onDetails: () => void
}) {
  return (
    <div className="flex flex-col gap-3">
      <div className="flex gap-3">
        <Poster path={item.posterPath} />
        <div className="flex min-w-0 flex-col gap-2">
          <h2
            ref={headingRef}
            tabIndex={-1}
            data-programmatic-focus=""
            className="m-0 text-xl font-bold leading-tight"
          >
            {item.title}
          </h2>
          <TitleFacts item={item} />
        </div>
      </div>
      {item.overview ? (
        <p className="m-0 line-clamp-6 text-[13px] leading-normal text-text-2">{item.overview}</p>
      ) : null}
      <TitleActions item={item} size="md" onDetails={onDetails} />
    </div>
  )
}

function Thumb({ path }: { path?: string }) {
  const src = imageUrl(urlBase(), 'w185', path)
  return (
    <span
      aria-hidden="true"
      className="block h-12 w-8 flex-none overflow-hidden rounded-sm border border-line bg-hero"
    >
      {src ? <img src={src} alt="" className="h-full w-full object-cover" loading="lazy" /> : null}
    </span>
  )
}

function Poster({ path }: { path?: string }) {
  const src = imageUrl(urlBase(), 'w342', path)
  return (
    <span
      aria-hidden="true"
      className="block h-[168px] w-28 flex-none overflow-hidden rounded-md border border-line bg-hero"
    >
      {src ? <img src={src} alt="" className="h-full w-full object-cover" /> : null}
    </span>
  )
}

function LibraryPreview({ film, onOpen }: { film: FilmRow; onOpen: () => void }) {
  const st = stateInfo[film.state]
  return (
    <div className="flex flex-col gap-3">
      <div className="flex gap-3">
        <Poster path={film.posterPath} />
        <div className="flex min-w-0 flex-col gap-1.5">
          <span className="font-mono text-[11px] font-semibold uppercase tracking-[0.06em] text-text-2">
            {st.symbol} {st.label}
          </span>
          <span className="type-display text-xl leading-tight">{film.title}</span>
          <span className="font-mono text-xs text-text-2">film · {film.year || '—'}</span>
        </div>
      </div>
      <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 font-mono text-xs">
        <dt className="text-muted">status</dt>
        <dd className="m-0">{st.label}</dd>
        <dt className="text-muted">on disk</dt>
        <dd className="m-0">{film.fileSize ? formatBytes(film.fileSize) : 'nothing yet'}</dd>
      </dl>
      <Button variant="primary" onClick={onOpen}>
        Open film
      </Button>
    </div>
  )
}

function SeriesLibraryPreview({ series, onOpen }: { series: SeriesRow; onOpen: () => void }) {
  const st = seriesState[series.state]
  return (
    <div className="flex flex-col gap-3">
      <div className="flex gap-3">
        <Poster path={series.posterPath} />
        <div className="flex min-w-0 flex-col gap-1.5">
          <span className="font-mono text-[11px] font-semibold uppercase tracking-[0.06em] text-text-2">
            {st.symbol} {st.label}
          </span>
          <span className="type-display text-xl leading-tight">{series.title}</span>
          <span className="font-mono text-xs text-text-2">
            series · {series.year || '—'} · {series.network || series.seriesType}
          </span>
        </div>
      </div>
      <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 font-mono text-xs">
        <dt className="text-muted">episodes</dt>
        <dd className="m-0">
          {series.onDisk} of {series.episodes} on disk
        </dd>
        <dt className="text-muted">missing</dt>
        <dd className="m-0">{series.missing}</dd>
        <dt className="text-muted">size</dt>
        <dd className="m-0">{series.sizeOnDisk ? formatBytes(series.sizeOnDisk) : 'nothing yet'}</dd>
      </dl>
      <Button variant="primary" onClick={onOpen}>
        Open series
      </Button>
    </div>
  )
}

/**
 * A title that isn't in the library, in the search's preview: what it is,
 * and Add. The same split button and the same "Add with…" dialog as
 * everywhere else (field notes item 56, v0.3.2): one click adds with the
 * defaults, the arrow opens the choices.
 */
function NewTitlePreview({
  kind,
  tmdbId,
  title,
  year,
  posterPath,
  overview,
  where,
  headingRef,
  onDone,
}: {
  /** The title's heading, which the phone's second step focuses (item 96). */
  headingRef?: React.Ref<HTMLHeadingElement>
  kind: 'film' | 'series'
  tmdbId: number
  title: string
  year: number
  posterPath: string
  overview: string
  /** Where it is from ("GB"), for a series. */
  where?: string
  onDone: () => void
}) {
  return (
    <div className="flex flex-col gap-3">
      <div className="flex gap-3">
        <Poster path={posterPath} />
        <div className="flex min-w-0 flex-col gap-1.5">
          <span className="text-xs font-semibold text-text-2">
            <span aria-hidden="true">○ </span>Not in library
          </span>
          <h2
            ref={headingRef}
            tabIndex={-1}
            data-programmatic-focus=""
            className="m-0 text-xl font-bold leading-tight"
          >
            {title}
          </h2>
          <span className="t-small">
            {[kind === 'series' ? 'Series' : 'Film', year || '', where].filter(Boolean).join(' · ')}
          </span>
          <span className="line-clamp-4 text-[13px] leading-snug text-text-2">{overview}</span>
        </div>
      </div>
      <p className="t-small m-0">
        Add uses the defaults from Profiles; the arrow beside it picks the profile, the folder
        {kind === 'series' ? ', the seasons' : ''} and whether to search now.
      </p>
      <AddButton
        target={{ kind, tmdbId, title, year, posterPath }}
        verb="Add"
        size="md"
        source="palette"
        onDone={onDone}
      />
    </div>
  )
}
