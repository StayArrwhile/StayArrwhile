import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { DropdownMenu } from 'radix-ui'
import { useState } from 'react'
import {
  feedQuery,
  forecastQuery,
  useStormFix,
  type Forecast,
  type ForecastItem,
  type StormWarning,
} from '@/api/series'
import { urlBase } from '@/api/client'
import { imageUrl } from '@/api/films'
import { coverUrl } from '@/api/music'
import { Button, buttonClass, cx } from '@/components/primitives'
import { Page, PageHead, Section, SegmentedControl, Skeleton } from '@/components/v2'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { PageIcon } from '@/features/shell/pageIcons'
import { useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'

const MS_DAY = 86_400_000

function addDays(day: string, n: number): string {
  const t = Date.parse(`${day}T12:00:00Z`) + n * MS_DAY
  return new Date(t).toISOString().slice(0, 10)
}

const utc = (opts: Intl.DateTimeFormatOptions) =>
  new Intl.DateTimeFormat('en-GB', { ...opts, timeZone: 'UTC' })

/** "Fri 20 – Thu 26 November 2026" */
function rangeLabel(from: string, to: string): string {
  const a = Date.parse(`${from}T12:00:00Z`)
  const b = Date.parse(`${to}T12:00:00Z`)
  const sameMonth = from.slice(0, 7) === to.slice(0, 7)
  const left = utc({ weekday: 'short', day: 'numeric', ...(sameMonth ? {} : { month: 'long' }) })
    .format(a)
    .replace(',', '')
  const right = utc({ weekday: 'short', day: 'numeric', month: 'long', year: 'numeric' })
    .format(b)
    .replace(',', '')
  return `${left} – ${right}`
}

const tagTone: Record<ForecastItem['state'], string> = {
  downloading: 'text-teal',
  armed: 'text-brass',
  waiting: 'text-text-2',
  aired: 'text-warn',
  ondisk: 'text-ok',
  warning: 'text-warn',
  fixed: 'text-ok',
  unmonitored: 'text-text-2',
}

const borderTone = (s: ForecastItem['state']) =>
  s === 'warning' ? 'border-warn' : s === 'armed' ? 'border-brass' : 'border-line'

type Lane = 'series' | 'films' | 'music'
const laneName: Record<Lane, string> = { series: 'Series', films: 'Films', music: 'Music' }

/**
 * One arrival as a poster card (v0.3.3): the poster or cover, when, the
 * title and what it is, and where it stands in words (the tag carries its
 * symbol). No colour squares: the lane is a word when all are shown.
 */
function EventCard({ it, lane }: { it: ForecastItem; lane?: Lane }) {
  const to = it.href
  // Albums open their artist page with the album selected (phase 8).
  const album = /^\/music\/(\d+)\?album=(\d+)$/.exec(to)
  const link = album
    ? ({ to: '/music/$id', params: { id: album[1]! }, search: { album: Number(album[2]) } } as const)
    : ({ to } as const)
  const image =
    it.kind === 'album'
      ? album
        ? coverUrl(urlBase(), Number(album[2]))
        : undefined
      : imageUrl(urlBase(), 'w185', it.posterPath)
  return (
    <Link
      {...link}
      className={cx(
        'flex min-w-0 gap-2.5 rounded-card border bg-panel p-2 text-text no-underline hover:bg-panel-active hover:text-text',
        borderTone(it.state),
      )}
    >
      <span
        aria-hidden="true"
        className={cx(
          'block w-11 flex-none self-start overflow-hidden rounded-[4px] bg-panel-active',
          it.kind === 'album' ? 'aspect-square' : 'aspect-[2/3]',
        )}
      >
        {image ? (
          <img src={image} alt="" loading="lazy" className="block h-full w-full object-cover" />
        ) : null}
      </span>
      <span className="flex min-w-0 flex-col gap-0.5">
        <span className="t-small">
          {it.time}
          {lane ? ` · ${laneName[lane]}` : ''}
        </span>
        <span className="text-sm font-semibold leading-tight [overflow-wrap:anywhere]">{it.title}</span>
        <span className="t-small leading-snug">{it.subtitle}</span>
        <span className={cx('text-xs font-semibold', tagTone[it.state])}>{it.tag}</span>
      </span>
    </Link>
  )
}

function PutAway({ w }: { w: StormWarning }) {
  const { putAway } = useStormFix()
  const item =
    'flex min-h-11 phone:min-h-10 cursor-pointer items-center rounded-sm px-3 text-sm text-text outline-none data-[highlighted]:bg-panel-active'
  return (
    <DropdownMenu.Root modal={false}>
      <DropdownMenu.Trigger
        className={buttonClass('quiet', 'md')}
        aria-label={`Snooze or dismiss the warning about ${w.title}`}
      >
        {putAway.isPending && putAway.variables?.id === w.id ? 'Putting it away…' : 'Snooze or dismiss'}
        <span aria-hidden="true">▾</span>
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          align="start"
          sideOffset={6}
          className="z-50 min-w-[220px] rounded-md border border-line-strong bg-panel p-1"
        >
          {([1, 3, 7] as const).map((d) => (
            <DropdownMenu.Item
              key={d}
              className={item}
              onSelect={() => putAway.mutate({ id: w.id, days: d })}
            >
              Snooze {d === 7 ? 'a week' : d === 1 ? 'a day' : `${d} days`}
            </DropdownMenu.Item>
          ))}
          <DropdownMenu.Separator className="my-1 h-px bg-line" />
          <DropdownMenu.Item className={item} onSelect={() => putAway.mutate({ id: w.id })}>
            Dismiss until it clears
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  )
}

function Storm({ w }: { w: StormWarning }) {
  const { fix, undo, putAway } = useStormFix()
  const { admin, summary } = useShell()
  const done = w.status === 'fixed' || w.status === 'dismissed' || w.status === 'snoozed'
  const busy = (fix.isPending && fix.variables?.id === w.id) || (undo.isPending && undo.variables === w.id)
  const tz = summary?.timeZone ?? 'UTC'
  const until = w.snoozedUntil
    ? new Intl.DateTimeFormat('en-GB', {
        weekday: 'short',
        day: 'numeric',
        month: 'short',
        hour: '2-digit',
        minute: '2-digit',
        timeZone: tz,
      })
        .format(w.snoozedUntil)
        .replace(',', '')
    : ''
  const putAwayWord =
    w.choice === 'dismiss' ? 'Dismissed until the problem clears or changes.' : w.secondary.done
  return (
    <article
      aria-labelledby={`storm-${w.id}`}
      className={cx(
        'flex flex-col gap-3 rounded-card border bg-panel p-5',
        done ? 'border-line' : 'border-warn-edge',
      )}
    >
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <span className={cx('text-sm font-semibold', done ? 'text-ok' : 'text-warn')}>
          {w.status === 'fixed'
            ? '● Cleared'
            : w.status === 'snoozed'
              ? '○ Snoozed'
              : w.status === 'dismissed'
                ? w.choice === 'dismiss'
                  ? '○ Dismissed'
                  : '○ Kept as it is'
                : '▲ Storm warning'}
        </span>
        <span className="t-small">{w.when}</span>
      </div>
      <h3 id={`storm-${w.id}`} className="t-section m-0">
        <Link to={w.href} className="tap text-text">
          {w.title}
        </Link>
      </h3>
      <p className="t-body m-0">{w.body}</p>
      <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-[13px]">
        {w.facts.map((f) => (
          <div key={f.k} className="contents">
            <dt className="text-text-2 first-letter:uppercase">{f.k}</dt>
            <dd className="m-0 text-text">{f.v}</dd>
          </div>
        ))}
      </dl>
      {!done && admin ? (
        <div className="flex flex-wrap gap-2.5">
          {w.primary.link ? (
            <Link
              to={w.primary.link.split('?')[0]}
              search={() =>
                Object.fromEntries(new URLSearchParams(w.primary.link?.split('?')[1] ?? '')) as never
              }
              className={buttonClass('primary', 'md')}
            >
              {w.primary.label}
            </Link>
          ) : (
            <Button
              variant="primary"
              busy={busy && fix.variables?.choice === 'primary'}
              onClick={() => fix.mutate({ id: w.id, choice: 'primary' })}
            >
              {w.primary.label}
            </Button>
          )}
          <Button
            variant="secondary"
            busy={busy && fix.variables?.choice === 'secondary'}
            onClick={() => fix.mutate({ id: w.id, choice: 'secondary' })}
          >
            {w.secondary.label}
          </Button>
          <PutAway w={w} />
        </div>
      ) : null}
      {done ? (
        <div
          role="status"
          className="flex flex-wrap items-center justify-between gap-3 rounded-card border border-line bg-panel-active px-3.5 py-2.5"
        >
          <span className="text-sm">
            <span className={cx('font-semibold', w.status === 'fixed' ? 'text-ok' : 'text-text-2')}>
              {w.status === 'fixed'
                ? '● Fixed · '
                : w.status === 'snoozed'
                  ? '○ Snoozed · '
                  : w.choice === 'dismiss'
                    ? '○ Dismissed · '
                    : '○ Kept · '}
            </span>
            {w.status === 'fixed'
              ? w.primary.done
              : w.status === 'snoozed'
                ? `Back on ${until} if it still applies.`
                : putAwayWord}
          </span>
          {admin ? (
            <Button variant="quiet" busy={busy} onClick={() => undo.mutate(w.id)}>
              {w.status === 'snoozed' || w.choice === 'dismiss' ? 'Show it again' : 'Undo'}
            </Button>
          ) : null}
        </div>
      ) : null}
      <InlineProblem
        error={
          fix.variables?.id === w.id
            ? fix.error
            : undo.variables === w.id
              ? undo.error
              : putAway.variables?.id === w.id
                ? putAway.error
                : null
        }
      />
    </article>
  )
}

function FeedLink() {
  const [shown, setShown] = useState(false)
  const feed = useQuery({ ...feedQuery, enabled: shown })
  const [copied, setCopied] = useState(false)
  if (!shown) {
    return (
      <Button variant="secondary" onClick={() => setShown(true)}>
        Calendar feed (iCal)
      </Button>
    )
  }
  return (
    <div className="flex flex-wrap items-end gap-2">
      <label className="flex flex-col gap-1">
        <span className="text-sm font-semibold">Subscribe from a calendar app</span>
        <input
          readOnly
          value={feed.data?.url ?? 'Loading…'}
          onFocus={(e) => e.currentTarget.select()}
          className="t-readout h-11 w-[min(440px,80vw)] rounded-control border border-line-strong bg-panel px-2.5 text-xs text-text phone:h-10"
        />
      </label>
      <Button
        variant="secondary"
        disabled={!feed.data}
        onClick={() => {
          if (!feed.data) return
          void navigator.clipboard?.writeText(feed.data.url).then(() => setCopied(true))
        }}
      >
        {copied ? '● Copied' : 'Copy address'}
      </Button>
      <span className="t-small w-full">
        The address carries your API key; share it only with your own devices.
      </span>
      <InlineProblem error={feed.error} />
    </div>
  )
}

/**
 * v0.2.4 (the phone pass): below 640 px the week reads as an agenda. Each
 * day is a section with its own heading, its arrivals are full-width cards
 * with the lane (Series, Films, Music) as a label, and a quiet day takes
 * one line. The seven-column grid showed two days at a time on a phone,
 * with the cards' words wrapping one or two to a line.
 */
function Agenda({ fc, todayISO }: { fc: Forecast; todayISO?: string }) {
  return (
    <ol aria-label="The week, day by day" className="m-0 flex list-none flex-col gap-5 p-0 phone:hidden">
      {fc.days.map((d) => {
        const items = [
          ...d.series.map((it) => ({ it, lane: 'series' as const })),
          ...d.films.map((it) => ({ it, lane: 'films' as const })),
          ...d.music.map((it) => ({ it, lane: 'music' as const })),
        ]
        const today = d.date === todayISO
        const t = Date.parse(`${d.date}T12:00:00Z`)
        const id = `agenda-${d.date}`
        return (
          <li key={d.date} aria-labelledby={id} className="flex flex-col gap-2">
            <h2 id={id} className="m-0 flex flex-wrap items-baseline gap-x-2.5 border-b border-line pb-1.5">
              <span className={cx('text-[15px] font-semibold', today ? 'text-brass' : 'text-text')}>
                {today ? 'Today' : utc({ weekday: 'long' }).format(t)}
              </span>
              <span className={cx('text-[15px] font-semibold', today ? 'text-brass' : 'text-text')}>
                {utc({ day: 'numeric', month: 'short' }).format(t)}
              </span>
              <span className="t-small ml-auto font-normal">
                {items.length} {items.length === 1 ? 'arrival' : 'arrivals'}
                {d.warnings > 0 ? ` · ▲ ${d.warnings} ${d.warnings === 1 ? 'warning' : 'warnings'}` : ''}
              </span>
            </h2>
            {items.length === 0 ? (
              <p className="t-small m-0">Nothing due</p>
            ) : (
              <ul className="m-0 flex list-none flex-col gap-2 p-0">
                {items.map(({ it, lane }) => (
                  <li key={`${it.kind}-${it.itemId}-${it.episodeId ?? it.time}`}>
                    <EventCard it={it} lane={lane} />
                  </li>
                ))}
              </ul>
            )}
          </li>
        )
      })}
    </ol>
  )
}

/**
 * Coming up (F25 phase 3, v0.3.3): a sentence, then storm warnings (and
 * their one-click fixes) above the week; the week as columns of poster
 * cards for the days that have something due, the quiet days said in one
 * line; Series, Films and Music as a filter in place of lanes; advisories
 * last. No legend: every card says where it stands in words. A phone
 * keeps its agenda (v0.2.4).
 */
export function ForecastPage() {
  usePageTitle('Coming up')
  const { admin } = useShell()
  const [from, setFrom] = useState<string | undefined>()
  const [show, setShow] = useState<'all' | Lane>('all')
  const q = useQuery(forecastQuery(from))
  const fc = q.data
  const open = fc?.warnings.filter((w) => w.status === 'open').length ?? 0
  const todayISO = fc && !from ? fc.from : undefined
  const shown = fc ? filtered(fc, show) : undefined

  return (
    <Page>
      <PageHead
        title="Coming up"
        icon={<PageIcon path="/forecast" size={26} />}
        lede={
          fc ? (
            <>
              <span>{rangeLabel(fc.from, fc.to)}</span>
              {`: ${fc.arrivals} ${fc.arrivals === 1 ? 'arrival' : 'arrivals'}${fc.next ? `, the next ${fc.next}` : ''}. `}
              {open ? (
                <span className="text-warn">
                  <span aria-hidden="true">▲ </span>
                  {open} storm {open === 1 ? 'warning' : 'warnings'}.
                </span>
              ) : (
                'No storm warnings.'
              )}
            </>
          ) : (
            <Skeleton shape="text" />
          )
        }
        actions={
          <div
            role="group"
            aria-label="Week"
            className="flex overflow-hidden rounded-control border border-line-strong"
          >
            <button
              type="button"
              aria-label="Previous week"
              disabled={!fc}
              onClick={() => fc && setFrom(addDays(fc.from, -7))}
              className="flex h-11 w-11 items-center justify-center border-0 bg-panel text-text hover:bg-panel-active phone:h-10"
            >
              <span aria-hidden="true">‹</span>
            </button>
            <button
              type="button"
              aria-pressed={!from}
              onClick={() => setFrom(undefined)}
              className={cx(
                'h-11 border-x border-line-strong px-3.5 text-sm font-semibold phone:h-10',
                !from
                  ? 'bg-panel-active text-text shadow-[inset_0_-2px_0_var(--brass)]'
                  : 'bg-panel text-text',
              )}
            >
              This week
            </button>
            <button
              type="button"
              aria-label="Next week"
              disabled={!fc}
              onClick={() => fc && setFrom(addDays(fc.from, 7))}
              className="flex h-11 w-11 items-center justify-center border-0 bg-panel text-text hover:bg-panel-active phone:h-10"
            >
              <span aria-hidden="true">›</span>
            </button>
          </div>
        }
      />

      {q.isError ? (
        <ErrorPanel error={q.error} onRetry={() => void q.refetch()} />
      ) : !fc || !shown ? (
        <Skeleton shape="row" />
      ) : (
        <>
          <Section
            id="storm-h"
            title="Storm warnings"
            note="predicted problems, before they happen"
            more={admin ? <FeedLink /> : undefined}
          >
            {fc.warnings.length === 0 ? (
              <p className="t-body m-0 text-text-2">
                <span aria-hidden="true" className="text-ok">
                  ●{' '}
                </span>
                Clear skies: nothing in the next two weeks looks likely to go wrong.
              </p>
            ) : (
              <div className="grid grid-cols-[repeat(auto-fit,minmax(min(420px,100%),1fr))] gap-4">
                {fc.warnings.map((w) => (
                  <Storm key={w.id} w={w} />
                ))}
              </div>
            )}
          </Section>

          <Section
            id="week-h"
            title="The week"
            more={
              <SegmentedControl
                label="Show"
                items={[
                  { value: 'all', label: 'All' },
                  { value: 'series', label: 'Series' },
                  { value: 'films', label: 'Films' },
                  { value: 'music', label: 'Music' },
                ]}
                value={show}
                onChange={(v) => setShow(v as typeof show)}
              />
            }
          >
            <Agenda fc={shown} todayISO={todayISO} />
            <Week fc={shown} todayISO={todayISO} show={show} />
          </Section>

          <Section id="adv-h" title="Advisories" note="no action needed">
            {fc.advisories.length === 0 ? (
              <p className="t-body m-0 text-text-2">Nothing to mention this week.</p>
            ) : (
              <ul className="m-0 flex list-none flex-col p-0">
                {fc.advisories.map((a, i) => (
                  <li
                    key={i}
                    className="flex flex-wrap items-baseline gap-x-4 gap-y-1 border-t border-line py-3 first:border-t-0"
                  >
                    <span className="w-20 text-sm font-semibold text-brass">{a.when}</span>
                    <span className="t-body min-w-0 flex-1">{a.text}</span>
                    <Link to={a.href} className="tap text-sm font-semibold">
                      {a.link}
                    </Link>
                  </li>
                ))}
              </ul>
            )}
          </Section>
        </>
      )}
    </Page>
  )
}

/** The week with only the chosen lane (Series, Films or Music) in it. */
function filtered(fc: Forecast, show: 'all' | Lane): Forecast {
  if (show === 'all') return fc
  return {
    ...fc,
    days: fc.days.map((d) => ({
      ...d,
      series: show === 'series' ? d.series : [],
      films: show === 'films' ? d.films : [],
      music: show === 'music' ? d.music : [],
    })),
  }
}

/**
 * From 640 px: the days that have something due as columns of poster
 * cards, today first and marked; the days with nothing are said in one
 * line under them.
 */
function Week({ fc, todayISO, show }: { fc: Forecast; todayISO?: string; show: 'all' | Lane }) {
  const days = fc.days.map((d) => ({
    d,
    items: [
      ...d.series.map((it) => ({ it, lane: 'series' as const })),
      ...d.films.map((it) => ({ it, lane: 'films' as const })),
      ...d.music.map((it) => ({ it, lane: 'music' as const })),
    ],
  }))
  const busy = days.filter((x) => x.items.length > 0)
  const quiet = days.filter((x) => x.items.length === 0)
  const name = (date: string) =>
    date === todayISO
      ? 'Today'
      : utc({ weekday: 'long', day: 'numeric' }).format(Date.parse(`${date}T12:00:00Z`))
  return (
    <div className="hidden flex-col gap-3 phone:flex">
      {busy.length === 0 ? (
        <p className="t-body m-0 text-text-2">Nothing is due this week.</p>
      ) : (
        <div
          role="region"
          aria-label="The week, day by day (scrolls sideways)"
          tabIndex={0}
          className="overflow-x-auto pb-1"
        >
          <ol
            className="m-0 grid list-none gap-3 p-0"
            style={{ gridTemplateColumns: `repeat(${busy.length}, minmax(190px, 1fr))` }}
          >
            {busy.map(({ d, items }) => (
              <li key={d.date} aria-labelledby={`wk-${d.date}`} className="flex min-w-0 flex-col gap-2">
                <h3
                  id={`wk-${d.date}`}
                  className={cx(
                    'm-0 flex items-baseline justify-between gap-2 border-b pb-1.5 text-[15px] font-semibold',
                    d.date === todayISO ? 'border-brass text-brass' : 'border-line text-text',
                  )}
                >
                  {name(d.date)}
                  <span className="t-small font-normal">
                    {items.length} {items.length === 1 ? 'arrival' : 'arrivals'}
                    {d.warnings > 0 ? ` · ▲ ${d.warnings}` : ''}
                  </span>
                </h3>
                <ul className="m-0 flex list-none flex-col gap-2 p-0">
                  {items.map(({ it, lane }) => (
                    <li key={`${it.kind}-${it.itemId}-${it.episodeId ?? it.time}`}>
                      <EventCard it={it} lane={show === 'all' ? lane : undefined} />
                    </li>
                  ))}
                </ul>
              </li>
            ))}
          </ol>
        </div>
      )}
      {busy.length > 0 && quiet.length > 0 ? (
        <p className="t-small m-0">
          <span aria-hidden="true">○ </span>
          Nothing due on {listWords(quiet.map((x) => name(x.d.date)))}.
        </p>
      ) : null}
    </div>
  )
}

function listWords(xs: string[]): string {
  return xs.length <= 1 ? (xs[0] ?? '') : `${xs.slice(0, -1).join(', ')} and ${xs[xs.length - 1]}`
}
