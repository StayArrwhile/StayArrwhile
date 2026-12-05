import {
  useEffect,
  useId,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
} from 'react'
import {
  buttonClass,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  cx,
  toneSymbol,
  toneVar,
  type Tone,
} from '@/components/primitives'
import { useMotionAllowed } from '@/lib/useMotionAllowed'
import { Pill } from './Title'

export interface SeasonCard {
  /** The season's number (0 for Specials). */
  number: number
  /** "Season 2", "Specials". */
  name: string
  /** A count in words: "3 of 8". */
  count: string
  /** Where it stands, in a word ("airing", "complete", "not followed"). */
  state: string
  tone: Tone
  /** 0 to 1: how much of it is here. */
  progress: number
}

/** A season's tab id, so its episode list can be labelled by it. */
export function seasonTabId(base: string, number: number): string {
  return `${base}-season-${number}`
}

/** How many seasons before the picker also offers a "Season…" menu. */
export const SEASON_MENU_FROM = 7

/**
 * The season picker (version 2, field notes F24): each season is a card
 * with its name, a count in words and a progress line; the current one is
 * outlined in brass. Arrows step through; a long-running series also gets
 * a "Season…" menu. The page orders them, Specials last.
 *
 * It is a tab list: Left and Right move between seasons and choose them,
 * Home and End jump to the ends, and the episode list is its panel
 * (`seasonTabId`). On a phone the cards swipe sideways.
 */
export function SeasonPicker({
  id,
  seasons,
  value,
  onChange,
  panelId,
  className,
}: {
  /** The base for the tabs' ids (see seasonTabId). */
  id: string
  seasons: SeasonCard[]
  value: number
  onChange: (number: number) => void
  /** The episode list's id. */
  panelId: string
  className?: string
}) {
  const list = useRef<HTMLDivElement>(null)
  const moving = useMotionAllowed()
  const menuId = useId()
  const at = Math.max(
    0,
    seasons.findIndex((s) => s.number === value),
  )
  // The chosen card stays in view (a long series scrolls sideways).
  useEffect(() => {
    const el = list.current?.querySelector<HTMLElement>('[aria-selected="true"]')
    el?.scrollIntoView?.({ block: 'nearest', inline: 'nearest', behavior: moving ? 'smooth' : 'auto' })
  }, [value, moving])
  const go = (i: number, focus?: boolean) => {
    const next = seasons[Math.max(0, Math.min(seasons.length - 1, i))]
    if (!next) return
    if (next.number !== value) onChange(next.number)
    if (focus) {
      window.requestAnimationFrame(() =>
        list.current?.querySelector<HTMLElement>(`#${CSS.escape(seasonTabId(id, next.number))}`)?.focus(),
      )
    }
  }
  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    if (e.altKey || e.ctrlKey || e.metaKey) return
    const to =
      e.key === 'ArrowRight'
        ? at + 1
        : e.key === 'ArrowLeft'
          ? at - 1
          : e.key === 'Home'
            ? 0
            : e.key === 'End'
              ? seasons.length - 1
              : -1
    if (to < 0 || to > seasons.length - 1) {
      if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') e.preventDefault()
      return
    }
    e.preventDefault()
    go(to, true)
  }
  const step =
    'hidden min-h-11 w-11 flex-none items-center justify-center self-stretch rounded-control border border-line-strong bg-transparent text-text hover:bg-panel-active disabled:opacity-40 phone:flex'
  return (
    <div data-season-picker="" className={cx('flex min-w-0 flex-wrap items-stretch gap-2.5', className)}>
      <button
        type="button"
        aria-label="Previous season"
        disabled={at <= 0}
        onClick={() => go(at - 1)}
        className={step}
      >
        <ChevronLeft size={18} />
      </button>
      <div
        ref={list}
        role="tablist"
        aria-label="Season"
        className="rail-scroll -mx-[var(--gut)] flex min-w-0 flex-1 snap-x snap-proximity scroll-px-[var(--gut)] gap-2.5 overflow-x-auto px-[var(--gut)] py-1 phone:mx-0 phone:scroll-px-0 phone:px-1"
      >
        {seasons.map((s) => {
          const on = s.number === value
          return (
            <button
              key={s.number}
              type="button"
              role="tab"
              id={seasonTabId(id, s.number)}
              aria-selected={on}
              aria-controls={panelId}
              tabIndex={on ? 0 : -1}
              onKeyDown={onKeyDown}
              onClick={() => onChange(s.number)}
              className={cx(
                'flex min-h-[72px] min-w-[150px] flex-none snap-start flex-col gap-1.5 rounded-card border px-3.5 py-3 text-left font-sans phone:min-w-[168px]',
                on
                  ? 'border-brass bg-brass-wash text-text shadow-[inset_0_-2px_0_var(--brass)]'
                  : 'border-line bg-panel text-text hover:border-line-strong',
              )}
            >
              <span className="text-[15px] font-semibold leading-tight">{s.name}</span>{' '}
              <span className="text-[13px] leading-snug text-text-2">
                {s.count} · <span aria-hidden="true">{toneSymbol[s.tone]}</span> {s.state}
              </span>
              <span
                aria-hidden="true"
                className="mt-auto block h-1 rounded-full"
                style={
                  {
                    background: `linear-gradient(90deg, ${toneVar[s.tone]} ${Math.round(
                      Math.max(0, Math.min(1, s.progress)) * 100,
                    )}%, var(--line-strong) 0)`,
                  } as CSSProperties
                }
              />
            </button>
          )
        })}
      </div>
      <button
        type="button"
        aria-label="Next season"
        disabled={at >= seasons.length - 1}
        onClick={() => go(at + 1)}
        className={step}
      >
        <ChevronRight size={18} />
      </button>
      {seasons.length >= SEASON_MENU_FROM ? (
        <span className="relative flex flex-none items-center self-stretch max-phone:basis-full">
          <label htmlFor={menuId} className="sr-only">
            Season…
          </label>
          <select
            id={menuId}
            value={value}
            onChange={(e) => onChange(Number(e.target.value))}
            className="h-full min-h-11 w-full appearance-none rounded-control border border-line-strong bg-panel pl-3.5 pr-9 font-sans text-sm font-semibold text-text phone:w-auto"
          >
            {seasons.map((s) => (
              <option key={s.number} value={s.number}>
                {s.name} · {s.count}
              </option>
            ))}
          </select>
          <ChevronDown size={14} className="pointer-events-none absolute right-3 text-text-2" />
        </span>
      ) : null}
    </div>
  )
}

export interface EpisodeRowProps {
  /** The episode's number in its season. */
  number: number
  title: string
  /** The still. Without one, `backdrop` cropped, or a plain tile with the number. */
  still?: string
  /** The series' backdrop, for an episode TMDB has no still for yet (item 103). */
  backdrop?: string
  /** "12 Nov · 59 min", "Tonight at 21:00". */
  line: string
  status: { tone: Tone; text: string }
  /** 0 to 1 while it downloads: a bar under the status. */
  progress?: ReactNode
  /**
   * What sets this episode's file apart from the rest of its season, in
   * words ("720p web"). The facts every episode shares are said once,
   * above the list (SeasonFacts), never on every row (item 103).
   */
  differs?: string
  /** The synopsis. */
  overview?: string
  /** Not aired yet: the picture is dimmed. */
  upcoming?: boolean
  open: boolean
  onToggle: () => void
  /** Shown when open, under the synopsis: the file's facts. */
  children?: ReactNode
  /** Controls at the row's end (search for this episode), outside the toggle. */
  actions?: ReactNode
  className?: string
}

/** The picture: the still, the series' backdrop cropped, or a numbered tile. */
function EpisodePicture({
  number,
  src,
  still,
  upcoming,
  onError,
}: Pick<EpisodeRowProps, 'number' | 'still' | 'upcoming'> & {
  /** The picture to show (the row picks it and keeps the ones that failed). */
  src?: string
  onError: (src: string) => void
}) {
  return (
    <span
      data-episode-picture={src ? (src === still ? 'still' : 'backdrop') : 'tile'}
      className={cx(
        'relative block aspect-video overflow-hidden rounded-control border border-line bg-panel',
        upcoming && 'opacity-55',
      )}
    >
      {src ? (
        <img
          key={src}
          src={src}
          alt=""
          loading="lazy"
          decoding="async"
          onError={() => onError(src)}
          className={cx(
            'absolute inset-0 h-full w-full object-cover',
            // A backdrop stands in for many episodes: crop it closer, so a
            // season's rows don't read as one picture repeated.
            src !== still && 'scale-[1.35] object-[50%_30%]',
          )}
        />
      ) : (
        <span
          aria-hidden="true"
          className="absolute inset-0 flex items-center justify-center font-display text-[28px] font-extrabold tabular-nums text-text-2"
        >
          {number}
        </span>
      )}
    </span>
  )
}

/**
 * One episode (version 2, field notes F24; laid out again for item 103): a
 * picture, then the number and title on one line with the date and length
 * under them and a two-line summary, then where it stands as a symbol and
 * a word. The words always get the room: the end column holds only the
 * status, the search and the arrow. What the file is, is said once for the
 * season (SeasonFacts); a row adds only what differs. The row opens for
 * the whole synopsis and the file's facts. On a phone the status moves
 * under the words; nothing scrolls sideways.
 */
export function EpisodeRow({
  number,
  title,
  still,
  backdrop,
  line,
  status,
  progress,
  differs,
  overview,
  upcoming,
  open,
  onToggle,
  children,
  actions,
  className,
}: EpisodeRowProps) {
  const panel = useId()
  // The row holds what failed to load, so the title knows when the tile
  // shows the number instead (item 106: the number is said once).
  const [failed, setFailed] = useState<string[]>([])
  const src = [still, backdrop].find((s): s is string => !!s && !failed.includes(s))
  return (
    <li data-episode={number} className={cx('border-b border-row-rule py-3 phone:py-3.5', className)}>
      <div className="flex items-start gap-2">
        <button
          type="button"
          aria-expanded={open}
          aria-controls={panel}
          onClick={onToggle}
          className="group grid min-w-0 flex-1 grid-cols-[104px_minmax(0,1fr)] items-start gap-x-3.5 gap-y-2 rounded-control border-0 bg-transparent p-0 text-left font-sans text-text phone:grid-cols-[136px_minmax(0,1fr)_auto] phone:gap-x-4"
        >
          <EpisodePicture
            number={number}
            src={src}
            still={still}
            upcoming={upcoming}
            onError={(s) => setFailed((f) => [...f, s])}
          />{' '}
          <span className="flex min-w-0 flex-col gap-1">
            <span
              data-episode-title=""
              className="line-clamp-2 text-[15px] font-semibold leading-tight phone:text-base"
            >
              {/* With no picture the tile shows the number, so it is said once (item 106). */}
              <span className={cx('mr-2 font-medium tabular-nums text-text-2', !src && 'sr-only')}>
                {number}
              </span>
              {title}
            </span>{' '}
            <span className="t-small">{line}</span>{' '}
            {overview ? (
              <span
                className={cx(
                  'mt-0.5 max-w-[64ch] text-sm leading-normal text-text-2',
                  open ? '' : 'line-clamp-2 max-phone:hidden',
                )}
              >
                {overview}
              </span>
            ) : null}{' '}
            {differs ? (
              <span data-episode-differs="" className="t-small">
                <span aria-hidden="true">◐ </span>
                {differs} · differs from the rest of the season
              </span>
            ) : null}
          </span>{' '}
          <span className="col-span-2 flex min-w-0 flex-wrap items-center gap-2 phone:col-span-1 phone:max-w-[200px] phone:flex-col phone:items-end">
            <Pill tone={status.tone}>{status.text}</Pill> {progress}
          </span>
        </button>
        <span className="flex flex-none items-center gap-1">
          {actions}
          <span
            aria-hidden="true"
            className={cx(
              'hidden h-10 w-6 items-center justify-center text-text-2 transition-transform duration-[var(--dur-quick)] phone:flex',
              open && 'rotate-180',
            )}
          >
            <ChevronDown size={14} />
          </span>
        </span>
      </div>
      <div id={panel} hidden={!open} className="mt-3 phone:ml-[152px]">
        {open ? (
          <div className="flex flex-col gap-3 rounded-card border border-line bg-panel p-4">
            {!overview ? <p className="t-small m-0">TMDB has no summary for this episode yet.</p> : null}
            {children}
          </div>
        ) : null}
      </div>
    </li>
  )
}

/**
 * What every episode of a season has in common, said once above its list
 * (item 103): "All 8 episodes: 1080p web · H.264 · DD+ 5.1 · subtitles in
 * 27 languages", with **Show** for the languages.
 */
export function SeasonFacts({
  lead,
  facts,
  languages,
}: {
  /** "All 8 episodes", "The 5 episodes here". */
  lead: string
  facts: string[]
  /** The subtitle languages every episode has, listed on Show. */
  languages?: string[]
}) {
  const [show, setShow] = useState(false)
  const list = useId()
  if (facts.length === 0) return null
  return (
    <div data-season-facts="" className="flex flex-col gap-1.5 py-1">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <p className="t-small m-0">
          <span className="font-semibold text-text">{lead}:</span> {facts.join(' · ')}
        </p>
        {languages && languages.length > 1 ? (
          <button
            type="button"
            aria-expanded={show}
            aria-controls={list}
            onClick={() => setShow(!show)}
            className={buttonClass('ghost', 'sm', 'rounded-control')}
          >
            {show ? 'Hide the languages' : 'Show the languages'}
          </button>
        ) : null}
      </div>
      {languages && languages.length > 1 ? (
        <p id={list} hidden={!show} className="t-small m-0 max-w-[80ch]">
          {languages.join(', ')}
        </p>
      ) : null}
    </div>
  )
}
