import type { ReactNode } from 'react'
import { ChevronRight, cx, toneBorder, toneSymbol, toneText, type Tone } from '@/components/primitives'
import { HeroTitle } from './Hero'
import { Chip, Chips } from './PosterCard'

/**
 * A status as a pill (version 2): a symbol and words in the status colour,
 * with a hairline in the same colour, in the reading face and sentence
 * case. `onArt` stands it on the strong scrim, for a hero. Never colour
 * alone: the symbol and the words carry it.
 */
export function Pill({
  tone,
  symbol,
  onArt,
  live,
  className,
  children,
}: {
  tone: Tone
  /** Override the tone's symbol. */
  symbol?: string
  onArt?: boolean
  /** role="status": it changes while you look (a download's progress). */
  live?: boolean
  className?: string
  children: ReactNode
}) {
  return (
    <span
      role={live ? 'status' : undefined}
      className={cx(
        'inline-flex min-h-6 max-w-full items-center gap-1.5 rounded-chip border px-2 py-0.5 text-xs font-semibold leading-tight tracking-[0.02em]',
        toneText[tone],
        toneBorder[tone],
        onArt && 'bg-scrim-strong',
        className,
      )}
    >
      <span aria-hidden="true">{symbol ?? toneSymbol[tone]}</span>
      <span className="min-w-0">{children}</span>
    </span>
  )
}

/**
 * The line of facts under a hero's title, as chips on the strong scrim
 * ("2024", "12A", "1 h 52 min", "Drama", "★ 7.4"). Empty ones are left out.
 */
export function MetaChips({
  items,
  onArt = true,
  className,
}: {
  items: Array<ReactNode | false | null | undefined | ''>
  onArt?: boolean
  className?: string
}) {
  const shown = items.filter((x) => x !== false && x !== null && x !== undefined && x !== '')
  if (shown.length === 0) return null
  return (
    <Chips className={className}>
      {shown.map((x, i) => (
        <Chip key={i} onArt={onArt}>
          {x}
        </Chip>
      ))}
    </Chips>
  )
}

/**
 * A title on its page: logo art when there is some that reads on a dark
 * ground (the server checks; it sits on the strong scrim, and the name is
 * its accessible name), else the name in display type, scaled to its
 * length and never past what fits its longest word on one line.
 */
export function TitleLockup({
  title,
  logo,
  as = 'h1',
  id,
}: {
  title: string
  /** The logo's address, already checked to read on a dark ground. */
  logo?: string
  as?: 'h1' | 'h2'
  id?: string
}) {
  return (
    <HeroTitle as={as} id={id} logo={logo}>
      {title}
    </HeroTitle>
  )
}

export interface PageTab<V extends string = string> {
  value: V
  label: string
  /** A hairline before this tab: where the owner's tools start. */
  divide?: boolean
}

export interface PageTabLinkProps {
  className: string
  'aria-current'?: 'page'
}

/**
 * A page's tabs (version 2): a nav of links, each with its own address;
 * the current one has a brass underline and aria-current. It scrolls
 * sideways inside itself on a narrow screen and never widens the page.
 */
export function PageTabs<V extends string = string>({
  label,
  items,
  value,
  renderLink,
  className,
}: {
  /** Names the nav ("Northlight"). */
  label: string
  items: PageTab<V>[]
  value: V
  renderLink: (item: PageTab<V>, props: PageTabLinkProps, children: ReactNode) => ReactNode
  className?: string
}) {
  return (
    <nav
      aria-label={label}
      data-page-tabs=""
      className={cx('rail-scroll flex gap-2 overflow-x-auto border-b border-line phone:gap-4', className)}
    >
      {items.map((it) => {
        const on = it.value === value
        return (
          <span key={it.value} className="flex flex-none items-center gap-2 phone:gap-4">
            {it.divide ? <span aria-hidden="true" className="h-5 w-px flex-none bg-line-strong" /> : null}
            {renderLink(
              it,
              {
                className: cx(
                  'relative flex min-h-[52px] min-w-11 items-center whitespace-nowrap px-1.5 text-[15px] font-semibold no-underline',
                  on
                    ? 'text-text shadow-[inset_0_-2px_0_var(--brass)] hover:text-text'
                    : 'text-text-2 hover:text-text',
                ),
                'aria-current': on ? 'page' : undefined,
              },
              it.label,
            )}
          </span>
        )
      })}
    </nav>
  )
}

/**
 * The next episode, first under a series' hero: when, which one, and what
 * will happen to it. On the "moving" ground (teal). `ended` is the quiet
 * form for a series that is over.
 */
export function NextEpisode({
  when,
  title,
  note,
  ended,
  className,
}: {
  /** "Tonight, 21:00", "Fri 27 Nov"; with `ended`, what to say ("Ended"). */
  when: string
  /** "Next: S2E5 · Low Water". */
  title: string
  note?: ReactNode
  ended?: boolean
  className?: string
}) {
  return (
    <section
      aria-label={ended ? 'Ended' : 'Next episode'}
      className={cx(
        'flex flex-wrap items-center gap-x-4 gap-y-2 rounded-card border px-4 py-3.5',
        ended ? 'border-line bg-panel' : 'border-teal/35 bg-teal-wash',
        className,
      )}
    >
      <Pill tone={ended ? 'idle' : 'progress'} symbol="○">
        {when}
      </Pill>
      <strong className="text-[15px] font-semibold leading-snug">{title}</strong>
      {note ? <span className="t-small">{note}</span> : null}
    </section>
  )
}

const stepNames = ['Asked', 'Approved', 'Found', 'Ready']

/**
 * A request's four steps (version 2): Asked, Approved, Found, Ready. Each
 * is a tick or a ring and its word, so it reads without colour; the bar
 * above only repeats it.
 */
export function Steps({ step, title, className }: { step: number; title: string; className?: string }) {
  const at = Math.max(1, Math.min(4, step))
  return (
    <div
      role="img"
      aria-label={`${title}: step ${at} of 4, ${stepNames[at - 1]!.toLowerCase()}`}
      className={cx('grid max-w-[420px] grid-cols-4 gap-1.5', className)}
    >
      {stepNames.map((n, i) => (
        <span key={n} aria-hidden="true" className="flex min-w-0 flex-col gap-1.5">
          <span className={cx('block h-1 rounded-full', i < at ? 'bg-teal' : 'bg-line-strong')} />
          <span className={cx('truncate text-xs font-semibold', i < at ? 'text-teal' : 'text-text-2')}>
            {i < at ? '✓' : '○'} {n}
          </span>
        </span>
      ))}
    </div>
  )
}

/**
 * "Part of a collection: The Northern Coast · 2 of 3 in the library": a
 * film's collection, as a link to its list. (Not "here": a film counts
 * when the library follows it or has a file, and "here" means a file.)
 */
export function CollectionBanner({
  name,
  here,
  total,
  renderLink,
  className,
}: {
  name: string
  here: number
  /** 0 when not known yet. */
  total: number
  renderLink: (props: { className: string }, children: ReactNode) => ReactNode
  className?: string
}) {
  const count =
    total > 0
      ? here >= total
        ? `all ${total} in the library`
        : `${here} of ${total} in the library`
      : here > 0
        ? `${here} in the library`
        : ''
  return renderLink(
    {
      className: cx(
        'group flex min-h-14 items-center gap-3 rounded-card border border-line bg-panel px-4 py-3 text-text no-underline hover:border-line-strong hover:text-text',
        className,
      ),
    },
    <>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="t-label">Part of a collection</span>{' '}
        <span className="text-[15px] font-semibold leading-snug">
          {name}
          {count ? <span className="font-normal text-text-2"> · {count}</span> : null}
        </span>
      </span>
      <ChevronRight size={16} className="flex-none text-text-2 group-hover:text-text" />
    </>,
  )
}

export interface DetailItem {
  label: string
  value: ReactNode
}

/**
 * Details as a list you can read (version 2): a label and its value on a
 * line, in the reading face, with a hairline between. `quiet` is the
 * smaller, dimmer form for the app's own settings.
 */
export function DetailsList({
  items,
  quiet,
  className,
}: {
  items: Array<DetailItem | false | null | undefined>
  quiet?: boolean
  className?: string
}) {
  const rows = items.filter((x): x is DetailItem => !!x && x.value !== '' && x.value !== null)
  if (rows.length === 0) return null
  return (
    <dl className={cx('m-0 grid grid-cols-[minmax(96px,auto)_minmax(0,1fr)] gap-x-4', className)}>
      {rows.map((r) => (
        <div key={r.label} className="col-span-2 grid grid-cols-subgrid border-b border-row-rule py-2.5">
          <dt className="t-label pt-0.5">{r.label}</dt>
          <dd
            className={cx(
              'm-0 min-w-0 leading-snug [overflow-wrap:anywhere]',
              quiet ? 'text-[13.5px] text-text-2' : 'text-[14.5px] text-text',
            )}
          >
            {r.value}
          </dd>
        </div>
      ))}
    </dl>
  )
}

/** A quieter group: a panel with a small heading, for how the app handles a title. */
export function QuietGroup({
  title,
  action,
  children,
  className,
}: {
  title: string
  /** At the right of the heading (Edit). */
  action?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <section
      aria-label={title}
      className={cx('flex flex-col gap-1 rounded-card border border-line bg-panel p-4', className)}
    >
      <div className="flex min-h-10 flex-wrap items-center gap-3">
        <h3 className="m-0 text-[13px] font-semibold text-text">{title}</h3>
        {action ? <span className="ml-auto">{action}</span> : null}
      </div>
      {children}
    </section>
  )
}
