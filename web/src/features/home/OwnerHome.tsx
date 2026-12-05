import { useQuery } from '@tanstack/react-query'
import { autopilotCardsQuery } from '@/api/autopilot'
import { AutopilotCard } from '@/features/autopilot/AutopilotCard'
import { healing } from '@/features/activity/healing'
import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { urlBase } from '@/api/client'
import { imageUrl, queueQuery } from '@/api/films'
import { requestsQuery, usersQuery, type MediaRequest } from '@/api/household'
import { homeQuery } from '@/api/library'
import { overviewQuery, overviewWeekQuery, type Overview } from '@/api/series'
import { buttonClass, cx, Dial, type Tone } from '@/components/primitives'
import {
  Badge,
  Chip,
  Chips,
  Hero,
  HeroTitle,
  Instrument,
  InstrumentStrip,
  Lede,
  NeedsYouCard,
  Row,
  Skeleton,
  Trace,
} from '@/components/v2'
import { BlockedFix } from '@/features/activity/BlockedFix'
import { parseTitlePath, TitleLink } from '@/features/discover/TitleLink'
import { FlightView } from '@/features/flight/Flight'
import { useSpeedTrace } from '@/features/flight/useSpeedTrace'
import { indexersInstrument } from './indexersInstrument'
import { BrowseProvider } from '@/features/library/Browse'
import { CardRail, HrefLink } from '@/features/library/LibraryRows'
import { WantedActions } from '@/features/overview/WantedActions'
import { tintStyle, weekSize } from '@/features/overview/arrivalsWords'
import { PendingRequest } from '@/features/requests/PendingRequest'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { PlayButton } from '@/features/shell/PlayButton'
import { useHeroTop, useShell } from '@/features/shell/ShellContext'
import { PhoneSearch } from '@/features/shell/PhoneSearch'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { formatBytes } from '@/lib/format'
import { useMotionAllowed } from '@/lib/useMotionAllowed'
import { EmptyHome } from './EmptyHome'

/** How many cards Needs you shows on Home; the rest are on Activity. */
const needsOnHome = 3

/**
 * The owner's Home (F25 decision 4, re-ordered in v0.3.3): something to
 * watch first (the latest arrival with Play, else tonight's episode), then
 * Needs you with its fixes in place, the harbour board, New in the library,
 * tonight and this week, and the instruments last. Everything that left
 * Home is one click away: the Wanted rail behind the pressure reading,
 * the requests in Needs you, the queue behind the board and the speed.
 */
export function OwnerHome({ onViewAsHousehold }: { onViewAsHousehold?: () => void }) {
  usePageTitle('Home')
  const overview = useQuery({ ...overviewQuery, refetchInterval: 30_000 })
  const d = overview.data
  const landed = d?.landed[0]
  const tonight = !landed && d?.hero ? d.hero : undefined
  useHeroTop(overview.isPending || !!landed || !!tonight)
  if (d?.empty) return <EmptyHome />
  return (
    <div>
      <BrowseProvider>
        <h1 className="sr-only">Home</h1>
        {/* The latest arrival's colour stays in the hero: Approve and the other
            buttons keep brass, apart from ◐ At sea's teal (v0.3.3). */}
        <div style={tintStyle(d?.tint)} data-tint={d?.tint ? d.tint.accent : undefined}>
          {overview.isPending ? (
            <Skeleton shape="hero" />
          ) : landed ? (
            <LandedHero slide={landed} />
          ) : tonight ? (
            <TonightHero hero={tonight} />
          ) : null}
        </div>
        <div className="flex flex-col gap-[var(--row-gap)] pb-14 pt-5">
          <div className="gut phone:hidden">
            <PhoneSearch />
          </div>
          <div className="gut flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
            <HomeLede d={d} />
            {onViewAsHousehold ? (
              <button
                type="button"
                aria-pressed={false}
                onClick={onViewAsHousehold}
                className={buttonClass('secondary', 'md', 'rounded-control')}
              >
                View as the household
              </button>
            ) : null}
          </div>
          {overview.error ? (
            <div className="gut">
              <ErrorPanel error={overview.error} onRetry={() => void overview.refetch()} />
            </div>
          ) : null}
          {d ? <NeedsYou d={d} /> : null}
          {d ? <HarbourBoard board={d.board} /> : null}
          <NewInTheLibrary />
          {d ? <ThisWeekDays days={d.days} warnings={d.warnings} /> : null}
          {d ? <HomeInstruments d={d} /> : null}
        </div>
      </BrowseProvider>
    </div>
  )
}

function LandedHero({ slide }: { slide: Overview['landed'][number] }) {
  const { now } = useShell()
  const moving = useMotionAllowed()
  const title = parseTitlePath(slide.href)
  const ago = agoWords(slide.at, now)
  return (
    <section aria-label="Latest arrival">
      <Hero image={imageUrl(urlBase(), 'w1280', slide.backdropPath)} eager height="short" pan={moving}>
        <Badge
          badge={
            slide.upgrade
              ? { tone: 'ok', symbol: '◐', text: `Upgraded · ${ago}` }
              : { tone: 'ok', text: `Docked · ${ago}` }
          }
          className="h-[26px] !text-[13px]"
        />
        <HeroTitle>{slide.title}</HeroTitle>
        <Chips>
          {slide.year > 0 ? <Chip onArt>{slide.year}</Chip> : null}
          {slide.label ? <Chip onArt>{slide.label}</Chip> : null}
          {slide.upgrade ? (
            <Chip onArt>{slide.upgrade}</Chip>
          ) : slide.quality ? (
            <Chip onArt>{slide.quality}</Chip>
          ) : null}
        </Chips>
        <div className="flex flex-wrap items-start gap-2.5 pt-0.5">
          {slide.playable && (slide.kind === 'film' || slide.kind === 'series') ? (
            <PlayButton kind={slide.kind} id={slide.id} className="rounded-control" />
          ) : null}
          {title ? (
            <TitleLink
              kind={title.kind}
              tmdbId={title.tmdbId}
              aria-label={`Details: ${slide.title}`}
              className={buttonClass('onart', 'lg', 'rounded-control')}
            >
              Details
            </TitleLink>
          ) : null}
        </div>
      </Hero>
    </section>
  )
}

function TonightHero({ hero }: { hero: NonNullable<Overview['hero']> }) {
  const moving = useMotionAllowed()
  return (
    <section aria-label="Tonight">
      <Hero
        image={hero.backdropPath ? imageUrl(urlBase(), 'w1280', hero.backdropPath) : undefined}
        eager
        height="short"
        pan={moving}
      >
        <Badge
          badge={{ tone: 'idle', text: hero.eyebrow.replace(/^[◷○]\s*/, '') }}
          className="h-[26px] !text-[13px]"
        />
        <HeroTitle>{hero.title}</HeroTitle>
        <p className="t-lead m-0 max-w-[56ch] text-text max-wide:hidden">{hero.body}</p>
        <div className="flex flex-wrap items-start gap-2.5 pt-0.5">
          <HrefLink
            href={hero.href}
            aria-label={`Details: ${hero.title}`}
            className={buttonClass('onart', 'lg', 'rounded-control')}
          >
            Details
          </HrefLink>
        </div>
      </Hero>
    </section>
  )
}

function agoWords(at: number, now: number): string {
  const m = Math.max(0, Math.round((now - at) / 60_000))
  if (m < 1) return 'just now'
  if (m < 60) return `${m} min ago`
  const h = Math.round(m / 60)
  if (h < 24) return `${h} h ago`
  const days = Math.round(h / 24)
  return days === 1 ? 'yesterday' : `${days} days ago`
}

/** This week in a sentence, and what is at sea now (the old This week tiles, folded in). */
function HomeLede({ d }: { d?: Overview }) {
  const week = useQuery(overviewWeekQuery).data
  const atSea = d?.board.filter((f) => f.state === 'inflight').length ?? 0
  const unloading = d?.board.filter((f) => f.state === 'taxiing').length ?? 0
  const parts: string[] = []
  if (week) {
    const c = week.current
    const got = [
      c.films ? `${c.films} ${c.films === 1 ? 'film' : 'films'}` : '',
      c.episodes ? `${c.episodes} ${c.episodes === 1 ? 'episode' : 'episodes'}` : '',
      c.albums ? `${c.albums} ${c.albums === 1 ? 'album' : 'albums'}` : '',
    ].filter(Boolean)
    const before = week.previous.films + week.previous.episodes + week.previous.albums
    const now = c.films + c.episodes + c.albums
    const size = weekSize(c.bytes)
    parts.push(
      got.length
        ? `This week ${listWords(got)} docked, ${size.value} ${size.unit} in all, ${
            now > before
              ? `${now - before} more than`
              : now < before
                ? `${before - now} fewer than`
                : 'as many as'
          } the week before.`
        : 'Nothing docked this week.',
    )
  }
  if (atSea || unloading)
    parts.push(
      [atSea ? `${atSea} at sea` : '', unloading ? `${unloading} unloading` : ''].filter(Boolean).join(', ') +
        ' now.',
    )
  else if (d) parts.push('Nothing is at sea right now.')
  return <Lede className="min-w-0 flex-[1_1_480px]">{parts.join(' ') || ' '}</Lede>
}

function listWords(xs: string[]): string {
  return xs.length <= 1 ? (xs[0] ?? '') : `${xs.slice(0, -1).join(', ')} and ${xs[xs.length - 1]}`
}

/**
 * Needs you, directly under the hero: a held-up import and a request
 * waiting for a yes are fixed here, in place; anything else links to
 * where it is dealt with. Its total is the server's one Needs you list,
 * the same the status chip and the tray show (v0.3.3, design review).
 * Three cards at most; the rest are named with where they are.
 */
function NeedsYou({ d }: { d: Overview }) {
  const queue = useQuery(queueQuery)
  const pending = useQuery(requestsQuery('pending'))
  const users = useQuery(usersQuery)
  const blocked = (queue.data?.items ?? []).filter((q) => q.status === 'blocked' && !healing(q))
  // A request decided here stays until Home is left, saying what happened
  // ("Approved · looking for it now") with Undo in reach, as on Requests.
  const [decided, setDecided] = useState<MediaRequest[]>([])
  const fresh = (pending.data?.requests ?? []).filter((r) => r.status === 'pending')
  const waiting = [...fresh, ...decided.filter((d) => !fresh.some((f) => f.id === d.id))]
  const autopilot = useQuery(autopilotCardsQuery).data?.cards ?? []
  const others = (d.needs?.items ?? []).filter(
    (n) => n.kind !== 'blocked' && n.kind !== 'requests' && n.kind !== 'autopilot',
  )
  // Where the ones that don't fit are: one link per place.
  type Where = { to: string; one: string; many: string; n: number; words?: string }
  type Card = { key: string; node: ReactNode; where: Where }
  const cards: Card[] = [
    ...blocked.map((b) => ({
      key: `b${b.id}`,
      node: <BlockedFix item={b} compact />,
      where: { to: '/activity', one: 'held-up import', many: 'held-up imports', n: 1 },
    })),
    // v0.4.0: what the autopilot couldn't fix, or asks about, fixed here too.
    ...autopilot.map((c) => ({
      key: `a${c.id}`,
      node: <AutopilotCard card={c} compact />,
      where: { to: '/activity', one: 'autopilot decision', many: 'autopilot decisions', n: 1 },
    })),
    ...waiting.map((r) => ({
      key: `r${r.id}`,
      node: (
        <PendingRequest
          r={r}
          asker={users.data?.find((u) => u.id === r.user.id)}
          onDecided={() => setDecided((ds) => (ds.some((x) => x.id === r.id) ? ds : [...ds, r]))}
        />
      ),
      where: { to: '/requests', one: 'request waiting', many: 'requests waiting', n: 1 },
    })),
    ...others.map((n) => ({
      key: n.kind,
      node: (
        <NeedsYouCard
          tone={n.tone}
          title={n.title}
          detail={n.detail}
          actions={
            <HrefLink href={n.href} className={buttonClass('secondary', 'sm')}>
              {n.kind === 'storms'
                ? 'Open Coming up'
                : n.kind === 'found'
                  ? 'Open Found on disk'
                  : n.kind === 'system' || n.kind === 'vpn'
                    ? 'Open System'
                    : 'Open Activity'}
            </HrefLink>
          }
        />
      ),
      where: { to: n.href, one: '', many: '', n: n.count, words: n.title },
    })),
  ]
  const total =
    d.needs?.total ??
    blocked.length + waiting.length + autopilot.length + others.reduce((t, n) => t + n.count, 0)
  const rest: Where[] = []
  for (const c of cards.slice(needsOnHome)) {
    const same = rest.find((w) => w.to === c.where.to && !w.words && !c.where.words)
    if (same) same.n += 1
    else rest.push({ ...c.where })
  }
  return (
    <Row
      title="Needs you"
      note={total ? `${total} waiting on you` : undefined}
      more={
        <Link to="/activity" className="tap text-text-2 no-underline hover:text-text">
          Open Activity <span aria-hidden="true">›</span>
        </Link>
      }
    >
      {cards.length === 0 ? (
        <p role="status" className="t-body m-0 text-text-2">
          <span aria-hidden="true" className="text-ok">
            ●{' '}
          </span>
          Clear skies: nothing needs a decision. Imports, subtitles, requests and checks are all handled.
        </p>
      ) : (
        <>
          <ul className="m-0 grid list-none grid-cols-1 gap-3 p-0 bar:grid-cols-3 tablet:grid-cols-2">
            {cards.slice(0, needsOnHome).map((c) => (
              <li key={c.key} className="min-w-0">
                {c.node}
              </li>
            ))}
          </ul>
          {rest.length ? (
            <p className="m-0 flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
              <span className="text-text-2">And</span>
              {rest.map((w) => (
                <HrefLink key={`${w.to}-${w.words ?? ''}`} href={w.to} className="tap font-semibold">
                  {w.words ?? `${w.n} ${w.n === 1 ? w.one : w.many}`} <span aria-hidden="true">›</span>
                </HrefLink>
              ))}
            </p>
          ) : null}
        </>
      )}
    </Row>
  )
}

/** The harbour board: what is delayed, at sea, unloading, and docked or upgraded in the last day, as flights. */
function HarbourBoard({ board }: { board: Overview['board'] }) {
  return (
    <Row
      title="Harbour board"
      note={board.length ? boardNote(board) : undefined}
      more={
        <Link to="/activity" className="tap text-text-2 no-underline hover:text-text">
          See all in Activity <span aria-hidden="true">›</span>
        </Link>
      }
    >
      {board.length === 0 ? (
        <p className="t-body m-0 text-text-2">
          <span aria-hidden="true">○ </span>
          Nothing at sea and nothing docked in the last day. A grab shows up here the moment a search finds
          it.
        </p>
      ) : (
        <ul
          aria-label="Harbour board"
          className="m-0 grid list-none grid-cols-1 gap-3 p-0 tablet:grid-cols-2 bar:grid-cols-3"
        >
          {board.slice(0, 9).map((f) => (
            <li key={`${f.state}-${f.kind}-${f.id}-${f.queueId ?? f.at}`} className="min-w-0">
              <FlightView flight={f} size="compact" />
            </li>
          ))}
        </ul>
      )}
    </Row>
  )
}

function boardNote(board: Overview['board']): string {
  const n = (s: string) => board.filter((f) => f.state === s).length
  // Item 92: the board keeps a landed title for a day (not since midnight),
  // and an upgrade is counted apart from a new arrival.
  const docked = board.filter((f) => f.state === 'landed' && !f.upgrade).length
  const upgraded = board.filter((f) => f.state === 'landed' && f.upgrade).length
  const day = [docked ? `${docked} docked` : '', upgraded ? `${upgraded} upgraded` : '']
    .filter(Boolean)
    .join(' · ')
  return [
    n('delayed') ? `${n('delayed')} delayed` : '',
    n('inflight') ? `${n('inflight')} at sea` : '',
    n('taxiing') ? `${n('taxiing')} unloading` : '',
    n('waiting') ? `${n('waiting')} waiting` : '',
    day ? `${day} in the last day` : '',
  ]
    .filter(Boolean)
    .join(' · ')
}

/**
 * New in the library: the newest titles added, as posters. It sorts on when
 * a title was added (one brought over from Radarr counts), so it isn't
 * called "Just docked", the library pages' row of arrivals (item 107).
 */
function NewInTheLibrary() {
  const home = useQuery(homeQuery)
  const recent = home.data?.recent ?? []
  if (recent.length === 0) return null
  return (
    <Row
      title="New in the library"
      more={
        <Link to="/films" className="tap text-text-2 no-underline hover:text-text">
          Browse the library <span aria-hidden="true">›</span>
        </Link>
      }
    >
      <CardRail label="New in the library" cards={recent} shape="poster" />
    </Row>
  )
}

/** Tonight and this week: what is due, day by day; days with nothing are said once. */
function ThisWeekDays({ days, warnings }: { days: Overview['days']; warnings: number }) {
  const { canSee } = useShell()
  const utc = (opts: Intl.DateTimeFormatOptions) =>
    new Intl.DateTimeFormat('en-GB', { ...opts, timeZone: 'UTC' })
  const dayName = (date: string, i: number) =>
    i === 0
      ? 'Today'
      : i === 1
        ? 'Tomorrow'
        : utc({ weekday: 'long', day: 'numeric' }).format(Date.parse(`${date}T12:00:00Z`))
  const busy = days.map((d, i) => ({ ...d, i })).filter((d) => d.items.length > 0)
  const quiet = days.map((d, i) => ({ ...d, i })).filter((d) => d.items.length === 0)
  return (
    <Row
      title="Tonight and this week"
      note={warnings ? `▲ ${warnings} storm warning${warnings === 1 ? '' : 's'}` : undefined}
      more={
        canSee('forecast') ? (
          <Link to="/forecast" className="tap text-text-2 no-underline hover:text-text">
            Open Coming up <span aria-hidden="true">›</span>
          </Link>
        ) : undefined
      }
    >
      {busy.length === 0 ? (
        <p className="t-body m-0 text-text-2">Nothing is due this week.</p>
      ) : (
        <ol className="m-0 grid list-none grid-cols-1 gap-3 p-0 phone:grid-cols-2 bar:grid-cols-4">
          {busy.map((d) => (
            <li
              key={d.date}
              className="flex min-w-0 flex-col gap-2 rounded-card border border-line bg-panel p-3.5"
            >
              <h3 className={cx('m-0 text-[15px] font-semibold', d.i === 0 && 'text-brass')}>
                {dayName(d.date, d.i)}
              </h3>
              <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
                {d.items.map((it, j) => (
                  <li key={j} className="min-w-0">
                    <HrefLink
                      href={it.href}
                      className="tap flex min-w-0 flex-col text-text no-underline hover:text-text"
                    >
                      <span className="text-[14px] font-semibold leading-snug">{it.title}</span>
                      <span className={cx('t-small', it.warn && 'text-warn')}>
                        {it.warn ? <span aria-hidden="true">▲ </span> : null}
                        {it.note}
                      </span>
                    </HrefLink>
                  </li>
                ))}
              </ul>
            </li>
          ))}
        </ol>
      )}
      {busy.length > 0 && quiet.length > 0 ? (
        <p className="t-small m-0">Nothing due on {listWords(quiet.map((d) => dayName(d.date, d.i)))}.</p>
      ) : null}
    </Row>
  )
}

const weather: Record<Overview['pressure']['word'], { tone: Tone; symbol: string }> = {
  Fair: { tone: 'ok', symbol: '●' },
  Change: { tone: 'warn', symbol: '◐' },
  Stormy: { tone: 'warn', symbol: '▲' },
  Idle: { tone: 'idle', symbol: '○' },
}

/**
 * The instruments, last: library pressure and disk keep their dials;
 * speed is a trace with its number; indexers is a sentence. The strip's
 * title is the weather word, so the headline reads at a glance.
 */
function HomeInstruments({ d }: { d: Overview }) {
  const { summary } = useShell()
  const p = d.pressure
  const c = summary?.counts
  const disk = summary?.disk
  const speed = summary?.throughputBps ?? 0
  const trace = useSpeedTrace(speed)
  const w = weather[p.word]
  const used = disk?.known ? (disk.totalBytes - disk.freeBytes) / disk.totalBytes : 0
  const indexers = indexersInstrument(c)
  return (
    <div className="gut">
      <InstrumentStrip
        title={
          <>
            <span
              aria-hidden="true"
              className={cx(w.tone === 'ok' ? 'text-ok' : w.tone === 'warn' ? 'text-warn' : 'text-text-2')}
            >
              {w.symbol}{' '}
            </span>
            {p.word === 'Idle' ? 'Idle' : p.word} · {p.onDisk} of {p.monitored} followed titles here
          </>
        }
      >
        <Instrument
          label="Library pressure"
          value={`${p.wanted} wanted`}
          note={`${p.cutoffUnmet} below cutoff · ${p.failed} failed`}
          visual={
            <Dial
              value={p.reading}
              size={72}
              ticks={11}
              variant="barometer"
              idle={p.word === 'Idle'}
              label="Library pressure"
              valueText={`${p.onDisk} of ${p.monitored} followed titles here`}
            />
          }
        >
          <WantedActions p={p} />
        </Instrument>
        <Instrument
          label={disk ? `Disk ${disk.path}` : 'Disk'}
          value={disk?.known ? `${formatBytes(disk.freeBytes)} free` : '—'}
          note={
            disk?.known
              ? `${formatBytes(disk.totalBytes - disk.freeBytes)} of ${formatBytes(disk.totalBytes)} used`
              : 'Not mounted'
          }
          tone={disk?.known ? undefined : 'warn'}
          visual={
            <Dial
              value={used * 100}
              size={72}
              ticks={11}
              tone="brass"
              label={disk ? `Disk ${disk.path}` : 'Disk'}
              valueText={disk?.known ? `${Math.round(used * 100)} percent used` : 'not mounted'}
            />
          }
          more={
            <Link to="/settings/media" className="tap">
              Files and naming <span aria-hidden="true">›</span>
            </Link>
          }
        />
        <Instrument
          label="Speed"
          value={`${formatBytes(speed)}/s`}
          note="The last half hour"
          visual={<Trace samples={trace} />}
          more={
            <Link to="/activity" className="tap">
              Open Activity <span aria-hidden="true">›</span>
            </Link>
          }
        />
        <Instrument
          label="Indexers"
          value={indexers.value}
          note={indexers.text}
          tone={indexers.tone}
          more={
            <Link to="/indexers" className="tap">
              Open Indexers <span aria-hidden="true">›</span>
            </Link>
          }
        />
      </InstrumentStrip>
    </div>
  )
}
