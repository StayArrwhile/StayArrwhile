import {
  memo,
  useCallback,
  useDeferredValue,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
} from 'react'
import type { Definition } from '@/api/indexers'
import { Button, cx } from '@/components/primitives'
import {
  countWords,
  searchCountWords,
  findSites,
  languageName,
  MEDIA,
  mediaOf,
  mediaWords,
  needBadges,
  needsOf,
  plainText,
  popularSites,
  SITE_TYPES,
  siteType,
  type Filters,
} from './picker'

export interface SitePickerProps {
  defs: Definition[]
  query: string
  onQuery: (q: string) => void
  filters: Filters
  onFilters: (f: Filters) => void
  onPick: (def: Definition) => void
  /** "Or connect by address (Newznab / Torznab)". */
  onAddress: () => void
}

/**
 * The Add indexer picker (field notes item 62): a search box that filters
 * the sites as you type, type and media toggles, a Popular row, and every
 * site as an option with its type, language, a line of description and
 * what it needs. Focus stays in the search box: the arrows move through
 * the options (aria-activedescendant), Enter picks, Escape clears the
 * search and then closes the sheet.
 */
export function SitePicker({ defs, query, onQuery, filters, onFilters, onPick, onAddress }: SitePickerProps) {
  const id = useId()
  const listId = `${id}-sites`
  const input = useRef<HTMLInputElement>(null)
  const head = useRef<HTMLDivElement>(null)
  // Typing stays quick: the list follows a step behind.
  const q = useDeferredValue(query)
  const narrowed = q.trim() !== '' || filters.types.length > 0 || filters.media.length > 0
  const sites = useMemo(() => findSites(defs, q, filters), [defs, q, filters])
  const popular = useMemo(() => (q.trim() ? [] : popularSites(defs, filters)), [defs, q, filters])
  const options = useMemo(
    () => [
      ...popular.map((d) => ({ def: d, key: `${listId}-p-${d.id}` })),
      ...sites.map((d) => ({ def: d, key: `${listId}-a-${d.id}` })),
    ],
    [popular, sites, listId],
  )
  // The highlighted option belongs to one list: a new search highlights
  // its best match, so Enter picks it.
  const listKey = `${q}|${filters.types.join()}|${filters.media.join()}`
  const [act, setAct] = useState({ key: listKey, i: -1 })
  const active = act.key === listKey ? Math.min(act.i, options.length - 1) : q.trim() ? 0 : -1
  const activeId = active >= 0 ? options[active]?.key : undefined
  const move = (i: number) => setAct({ key: listKey, i: Math.max(-1, Math.min(i, options.length - 1)) })
  // One callback for every option, whatever the parent passes, so a
  // keystroke redraws only the options that changed.
  const pickRef = useRef(onPick)
  useEffect(() => {
    pickRef.current = onPick
  })
  const pickOne = useCallback((d: Definition) => pickRef.current(d), [])

  useEffect(() => {
    input.current?.focus()
  }, [])

  // Escape clears the search first. The sheet (a Radix dialog) listens on
  // the document, so this runs before it, on the window.
  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key !== 'Escape' || e.target !== input.current || query === '') return
      e.preventDefault()
      e.stopPropagation()
      onQuery('')
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [query, onQuery])

  // Keep the highlighted option in view, clear of the sticky search box.
  useEffect(() => {
    if (!activeId) return
    const el = document.getElementById(activeId)
    if (el) keepInView(el, head.current)
  }, [activeId])

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault()
        move(active + 1)
        break
      case 'ArrowUp':
        e.preventDefault()
        move(active - 1)
        break
      case 'PageDown':
        e.preventDefault()
        move(Math.max(active, 0) + 10)
        break
      case 'PageUp':
        e.preventDefault()
        move(active - 10)
        break
      case 'Enter': {
        const o = options[active]
        if (o) {
          e.preventDefault()
          onPick(o.def)
        }
        break
      }
    }
  }

  const toggle = <T extends string>(list: T[], v: T) =>
    list.includes(v) ? list.filter((x) => x !== v) : [...list, v]
  const count = q.trim()
    ? searchCountWords(sites, q, defs.length)
    : countWords(sites.length, defs.length, narrowed)

  return (
    <div className="flex min-w-0 flex-col gap-3">
      <div ref={head} className="sticky top-0 z-10 flex flex-col gap-2.5 bg-raised pb-2 pt-1">
        <label htmlFor={`${id}-q`} className="text-[13.5px] font-semibold leading-snug text-text">
          Find a site
        </label>
        <input
          ref={input}
          id={`${id}-q`}
          type="text"
          role="combobox"
          aria-expanded="true"
          aria-controls={listId}
          aria-activedescendant={activeId}
          aria-autocomplete="list"
          aria-describedby={`${id}-count`}
          autoComplete="off"
          spellCheck={false}
          enterKeyHint="go"
          placeholder="A name or an address: 1337x, ext.to…"
          value={query}
          onChange={(e) => onQuery(e.target.value)}
          onKeyDown={onKeyDown}
          className="h-11 w-full min-w-0 rounded-control border border-line-strong bg-panel px-3 font-sans text-[15px] text-text placeholder:text-muted"
        />
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <Toggles
            label="Kind of site"
            items={SITE_TYPES}
            value={filters.types}
            onToggle={(v) => onFilters({ ...filters, types: toggle(filters.types, v) })}
          />
          <Toggles
            label="What it has"
            items={MEDIA}
            value={filters.media}
            onToggle={(v) => onFilters({ ...filters, media: toggle(filters.media, v) })}
          />
        </div>
        <p id={`${id}-count`} role="status" className="t-small m-0">
          {count}
          {narrowed && sites.length === 0 ? '.' : ''}
        </p>
      </div>

      <div id={listId} role="listbox" aria-label="Sites" className="flex min-w-0 flex-col gap-4">
        {popular.length ? (
          <div role="group" aria-label="Popular" className="flex flex-col gap-2">
            <span aria-hidden="true" className="t-label">
              Popular
            </span>
            <div className="flex flex-wrap gap-2">
              {popular.map((d, i) => (
                <Option
                  key={d.id}
                  id={`${listId}-p-${d.id}`}
                  def={d}
                  active={active === i}
                  compact
                  onPick={pickOne}
                />
              ))}
            </div>
          </div>
        ) : null}
        {sites.length ? (
          <div
            role="group"
            aria-label={q.trim() ? 'Matching sites' : 'All sites, A to Z'}
            className="flex flex-col gap-1"
          >
            <span aria-hidden="true" className="t-label">
              {q.trim() ? 'Matching sites' : 'All sites, A to Z'}
            </span>
            {sites.map((d, i) => (
              <Option
                key={d.id}
                id={`${listId}-a-${d.id}`}
                def={d}
                active={active === popular.length + i}
                onPick={pickOne}
              />
            ))}
          </div>
        ) : null}
      </div>
      {sites.length === 0 && narrowed ? (
        <div className="flex flex-col items-start gap-2 text-sm text-text-2">
          <p className="m-0">
            {q.trim() ? `No site matches “${q.trim()}”` : 'No site passes these filters'}. Try fewer letters,
            clear a filter, or connect by address below.
          </p>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              onQuery('')
              onFilters({ types: [], media: [] })
              input.current?.focus()
            }}
          >
            Clear the search and filters
          </Button>
        </div>
      ) : null}
      <div className="border-t border-line pt-3">
        <Button variant="secondary" onClick={onAddress} className="rounded-control">
          Or connect by address (Newznab / Torznab)
        </Button>
      </div>
    </div>
  )
}

/** A filter's choices as toggles: any number pressed; none pressed is all. */
function Toggles<T extends string>({
  label,
  items,
  value,
  onToggle,
}: {
  label: string
  items: Array<{ value: T; label: string }>
  value: T[]
  onToggle: (v: T) => void
}) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-1.5">
      {items.map((it) => {
        const on = value.includes(it.value)
        return (
          <button
            key={it.value}
            type="button"
            aria-pressed={on}
            onClick={() => onToggle(it.value)}
            className={cx(
              'inline-flex min-h-11 items-center gap-1.5 rounded-chip border px-3 font-sans text-sm font-semibold phone:min-h-10',
              on
                ? 'border-brass bg-brass-wash text-text'
                : 'border-line-strong bg-panel text-text-2 hover:text-text',
            )}
          >
            {on ? <span aria-hidden="true">✓</span> : null}
            {it.label}
          </button>
        )
      })}
    </div>
  )
}

/** A site in the list: its name and what it needs; in full, its type, language and a line about it. */
const Option = memo(function Option({
  id,
  def,
  active,
  compact,
  onPick,
}: {
  id: string
  def: Definition
  active: boolean
  compact?: boolean
  onPick: (def: Definition) => void
}) {
  const badges = needBadges(needsOf(def))
  const meta = [
    SITE_TYPES.find((t) => t.value === siteType(def))!.label,
    languageName(def.language),
    mediaWords(mediaOf(def.categories)),
  ]
    .filter(Boolean)
    .join(' · ')
  const desc = plainText(def.description)
  const needs = badges.length ? (
    <span id={`${id}-n`} className="flex flex-none flex-wrap gap-1">
      {badges.map((b, i) => (
        <span
          key={b.key}
          className="inline-flex min-h-6 items-center gap-1 rounded-chip border border-warn-edge px-1.5 text-xs font-semibold leading-tight text-warn"
        >
          {' '}
          <span aria-hidden="true">{b.symbol}</span>
          <span className="sr-only">{i === 0 ? 'needs' : 'and'}</span> {b.word}
        </span>
      ))}
    </span>
  ) : null
  return (
    // Its name is its content (the site and what it needs, as heard); the
    // type, language and description are its description, kept out of the
    // name so axe's label-in-name holds and a name stays short (v0.3.3).
    // Focus stays in the search box (aria-activedescendant), so an option is
    // picked with the pointer here and with Enter there.
    // eslint-disable-next-line jsx-a11y/click-events-have-key-events
    <div
      id={id}
      role="option"
      tabIndex={-1}
      aria-selected={active}
      aria-describedby={compact ? undefined : `${id}-meta${desc ? ` ${id}-desc` : ''}`}
      onClick={() => onPick(def)}
      className={cx(
        'min-w-0 cursor-pointer rounded-control border',
        compact
          ? 'inline-flex min-h-11 items-center gap-2 bg-panel px-3 py-1.5 phone:min-h-10'
          : 'flex flex-col gap-0.5 px-3 py-2',
        active
          ? 'border-brass bg-panel-active shadow-[inset_0_0_0_1px_var(--brass)]'
          : compact
            ? 'border-line-strong hover:bg-panel-active'
            : 'border-transparent hover:bg-panel-active',
      )}
    >
      <span className={cx('flex min-w-0 items-center gap-2', !compact && 'justify-between')}>
        <span id={`${id}-name`} className="min-w-0 truncate text-[15px] font-semibold text-text">
          {def.name}
        </span>{' '}
        {needs}
      </span>
      {compact ? null : (
        <>
          <span id={`${id}-meta`} aria-hidden="true" className="t-small truncate">
            {meta}
          </span>
          {desc ? (
            <span id={`${id}-desc`} aria-hidden="true" className="t-small truncate">
              {desc}
            </span>
          ) : null}
        </>
      )}
    </div>
  )
})

/** Scrolls el into its scrolling box, clear of a sticky head at the top. */
function keepInView(el: HTMLElement, head: HTMLElement | null) {
  let box: HTMLElement | null = el.parentElement
  while (box && !/(auto|scroll)/.test(getComputedStyle(box).overflowY)) box = box.parentElement
  if (!box) {
    el.scrollIntoView?.({ block: 'nearest' })
    return
  }
  const r = el.getBoundingClientRect()
  const b = box.getBoundingClientRect()
  const top = Math.max(b.top, head?.getBoundingClientRect().bottom ?? b.top)
  if (r.top < top) box.scrollTop -= top - r.top + 8
  else if (r.bottom > b.bottom) box.scrollTop += r.bottom - b.bottom + 8
}
