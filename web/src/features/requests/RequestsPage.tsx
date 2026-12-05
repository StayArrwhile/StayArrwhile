import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import {
  myAccountQuery,
  requestsQuery,
  usersQuery,
  type HouseholdUser,
  type MediaRequest,
} from '@/api/household'
import type { LibraryCard } from '@/api/library'
import { buttonClass, DataTable, Dial, type Column } from '@/components/primitives'
import {
  flightWords,
  Page,
  PageHead,
  Pill,
  Section,
  SegmentedControl,
  Skeleton,
  Steps,
  HashLink,
  DividedGrid,
} from '@/components/v2'
import { FlightView, useFlightCtx } from '@/features/flight/Flight'
import { BrowseProvider } from '@/features/library/Browse'
import { CardRail } from '@/features/library/LibraryRows'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { PageIcon } from '@/features/shell/pageIcons'
import { PlayButton } from '@/features/shell/PlayButton'
import { useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { useUrlSort } from '@/features/shell/useUrlSort'
import { asksLine, periodWords } from '@/features/discover/words'
import { formatWhen } from '@/lib/format'
import { PendingRequest } from './PendingRequest'
import { Thumb } from './bits'
import { kindWord } from './words'

/** On their way shows six; the table below holds every request (v0.3.3). */
const wayOnPage = 6
/** What needs a look first: held up, then at sea, unloading, waiting, lost. */
const wayOrder: Record<string, number> = {
  delayed: 0,
  inflight: 1,
  taxiing: 2,
  waiting: 3,
  lost: 4,
  landed: 5,
}

/**
 * Requests (F25 phase 3, v0.3.3). The owner's: a sentence, then Waiting for
 * you as request cards (Approve | ▾, Decline), On their way as flights,
 * the allowances as small dials, Arrived as a row, and every request in a
 * table. A member's: their own, each a flight with its steps, and Play
 * once it is ready. People (and Invite) moved to Settings · People.
 */
export function RequestsPage() {
  const { admin } = useShell()
  usePageTitle('Requests')
  return admin ? <AdminRequests /> : <MyRequests />
}

const onTheirWay = (r: MediaRequest) =>
  r.status === 'approved' || r.status === 'searching' || r.status === 'failed'

function AdminRequests() {
  const all = useQuery(requestsQuery('all'))
  const users = useQuery(usersQuery)
  const list = useMemo(() => all.data?.requests ?? [], [all.data])
  // Cards decided here stay until the page is left, so Undo stays in reach.
  const [decidedHere, setDecidedHere] = useState<number[]>([])
  const pending = list.filter((r) => r.status === 'pending')
  const desk = list.filter((r) => r.status === 'pending' || decidedHere.includes(r.id))
  const moving = list
    .filter((r) => onTheirWay(r) && !decidedHere.includes(r.id) && r.flight)
    .sort((a, b) => (wayOrder[a.flight!.state] ?? 9) - (wayOrder[b.flight!.state] ?? 9))
  const arrived = list.filter((r) => r.status === 'available')
  const asker = (r: MediaRequest) => users.data?.find((u) => u.id === r.user.id)
  const lede = all.isPending ? (
    <Skeleton shape="text" />
  ) : (
    <>
      {pending.length
        ? `${pending.length} ${pending.length === 1 ? 'request is' : 'requests are'} waiting for your yes`
        : 'Nothing is waiting for your yes'}
      {moving.length
        ? `, ${moving.length} ${moving.length === 1 ? 'is' : 'are'} on ${moving.length === 1 ? 'its' : 'their'} way`
        : ''}
      {arrived.length ? ` and ${arrived.length} ${arrived.length === 1 ? 'has' : 'have'} arrived` : ''}.
    </>
  )
  return (
    <Page>
      <PageHead title="Requests" icon={<PageIcon path="/requests" size={26} />} lede={lede} />
      {all.error ? <ErrorPanel error={all.error} onRetry={() => void all.refetch()} /> : null}

      <Section title="Waiting for you" note={pending.length ? `${pending.length} to decide` : undefined}>
        {desk.length === 0 ? (
          <p className="t-body m-0 text-text-2">
            <span aria-hidden="true" className="text-ok">
              ●{' '}
            </span>
            Nothing is waiting. New requests appear here, and you're told on the channels set in
            Notifications.
          </p>
        ) : (
          <ul className="m-0 grid list-none grid-cols-1 gap-3 p-0 tablet:grid-cols-2 bar:grid-cols-3">
            {desk.map((r) => (
              <li key={r.id} className="min-w-0">
                <PendingRequest
                  r={r}
                  asker={asker(r)}
                  onDecided={() => setDecidedHere((d) => (d.includes(r.id) ? d : [...d, r.id]))}
                />
              </li>
            ))}
          </ul>
        )}
      </Section>

      {moving.length ? (
        <Section title="On their way" note={`${moving.length} approved`}>
          <ul className="m-0 grid list-none grid-cols-1 gap-3 p-0 tablet:grid-cols-2 bar:grid-cols-3">
            {moving.slice(0, wayOnPage).map((r) => (
              <li key={r.id} className="min-w-0">
                <FlightView flight={r.flight!} size="compact" />
              </li>
            ))}
          </ul>
          {moving.length > wayOnPage ? (
            <HashLink to="all-requests" className="tap self-start text-sm font-semibold">
              See all {moving.length} <span aria-hidden="true">›</span>
            </HashLink>
          ) : null}
        </Section>
      ) : null}

      <Allowances users={users.data ?? []} requests={list} />

      {arrived.length ? (
        <BrowseProvider>
          <Section title="Arrived" note={`${arrived.length} ready to watch`}>
            <CardRail label="Arrived" cards={arrived.map(arrivedCard)} shape="poster" />
          </Section>
        </BrowseProvider>
      ) : null}

      <AllRequests list={list} loading={all.isLoading} />
    </Page>
  )
}

/** An arrived request as a poster in the Arrived row (it opens the title's page). */
function arrivedCard(r: MediaRequest): LibraryCard {
  return {
    kind: r.kind === 'series' ? 'series' : 'film',
    id: r.itemId ?? r.id,
    tmdbId: r.tmdbId,
    title: r.title,
    href: r.flight?.href ?? '',
    posterPath: r.posterPath,
    backdropPath: '',
    coverAlbumId: 0,
    year: r.year,
    // Arrived: here, so the badge is quiet; "Docked 2 h ago" is the line under it.
    tone: 'ok',
    badge: '',
    meta: `For ${r.user.name}`,
    progress: -1,
    at: r.availableAt,
    atWord: 'docked',
    playable: true,
  }
}

/** Each person's allowance for its period, as a small dial with the words beside it. */
function Allowances({ users, requests }: { users: HouseholdUser[]; requests: MediaRequest[] }) {
  const { now, summary } = useShell()
  const tz = summary?.timeZone ?? 'UTC'
  const people = users.filter((u) => u.role !== 'owner' && u.role !== 'admin')
  if (people.length === 0) return null
  // The note says the allowances' period and when they reset, as set
  // (a Seerr import can bring a 30-day one): not always "this week" (W2-6).
  const first = users.flatMap((u) => u.quotas).find((q) => q.limit >= 0)
  const period = periodWords(first?.periodDays ?? 7)
  return (
    <Section
      title="Allowances"
      note={
        first
          ? `${period} · resets ${formatWhen(first.resetsAt, now, tz).replace(/ \d\d:\d\d$/, '')}`
          : period
      }
    >
      <DividedGrid as="ul" cols={{ phone: 2, bar: 3 }}>
        {people.map((u) => {
          const film = u.quotas.find((q) => q.kind === 'film')
          const series = u.quotas.find((q) => q.kind === 'series')
          const none = (film?.limit ?? 0) === 0 && (series?.limit ?? 0) === 0
          const pend = requests.filter((r) => r.user.id === u.id && r.status === 'pending').length
          const left = film && film.limit >= 0 ? Math.max(0, film.limit - film.used) : -1
          const share = film && film.limit > 0 ? (film.used / film.limit) * 100 : 0
          return (
            <li key={u.id} className="flex min-w-0 items-center gap-3.5 bg-panel px-4 py-3">
              <Dial
                value={share}
                size={52}
                ticks={11}
                tone={left === 0 ? 'warn' : 'progress'}
                label={`${u.displayName}'s films ${periodWords(film?.periodDays ?? 7)}`}
                valueText={
                  !film || film.limit < 0
                    ? 'no limit'
                    : `${film.used} of ${film.limit} films ${periodWords(film.periodDays)}`
                }
              />
              <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                <Link
                  to="/settings/users/$id"
                  params={{ id: String(u.id) }}
                  className="tap font-semibold text-text no-underline hover:underline"
                >
                  {u.displayName}
                </Link>
                <span className="t-small">
                  {none
                    ? '▲ No requests allowed'
                    : !film || film.limit < 0
                      ? 'No limit'
                      : `${film.used} of ${film.limit} films${series && series.limit >= 0 ? ` · ${series.used} of ${series.limit} series` : ''}`}
                  {pend ? ` · ${pend} waiting` : ''}
                </span>
              </div>
            </li>
          )
        })}
      </DividedGrid>
    </Section>
  )
}

/** Every request, in a table sorted by its headings (sort in the address). */
function AllRequests({ list, loading }: { list: MediaRequest[]; loading: boolean }) {
  const { now, summary } = useShell()
  const tz = summary?.timeZone ?? 'UTC'
  const ctx = useFlightCtx()
  const [sort, setSort] = useUrlSort()
  const [filter, setFilter] = useState<'all' | 'open' | 'available'>('all')
  const open = list.filter((r) => r.status === 'pending' || onTheirWay(r))
  const available = list.filter((r) => r.status === 'available')
  const shown = filter === 'all' ? list : filter === 'open' ? open : available
  const status = (r: MediaRequest) => {
    if (r.status === 'declined') return <Pill tone="error">Declined</Pill>
    if (!r.flight) return <Pill tone="idle">{r.status}</Pill>
    const w = flightWords(r.flight, ctx)
    return (
      <Pill tone={w.tone} symbol={w.symbol}>
        {r.status === 'pending' ? 'Waiting for you' : w.pill}
      </Pill>
    )
  }
  const cols: Column<MediaRequest>[] = [
    {
      key: 'title',
      header: 'Title',
      sort: (r) => r.title,
      render: (r) => (
        <span className="flex min-w-[200px] items-center gap-3 py-1.5">
          <Thumb path={r.posterPath} />
          <span className="flex flex-col gap-0.5">
            {r.flight?.href ? (
              <Link to={r.flight.href} className="font-semibold text-text no-underline hover:underline">
                {r.title}
              </Link>
            ) : (
              <span className="font-semibold">{r.title}</span>
            )}
            <span className="t-small">
              {kindWord(r.kind)}
              {r.year ? ` · ${r.year}` : ''}
              {r.seasons.length ? ` · season ${r.seasons.join(', ')}` : ''}
              {r.votes.length ? ` · and ${r.votes.map((v) => v.name).join(', ')}` : ''}
            </span>
          </span>
        </span>
      ),
    },
    { key: 'who', header: 'Asked by', render: (r) => r.user.name, sort: (r) => r.user.name },
    {
      key: 'when',
      header: 'When',
      sort: (r) => r.createdAt,
      sortFirst: 'desc',
      render: (r) => <span className="t-readout text-xs">{formatWhen(r.createdAt, now, tz)}</span>,
    },
    { key: 'profile', header: 'Profile', render: (r) => r.profileName || '—', sort: (r) => r.profileName },
    { key: 'status', header: 'Where it is', render: status, sort: (r) => r.status },
    {
      key: 'next',
      header: 'What happens next',
      render: (r) => <span className="t-small block min-w-[240px]">{r.next}</span>,
    },
  ]
  return (
    <Section
      id="all-requests"
      title="All requests"
      note={`${list.length} in all · ${open.length} open`}
      more={
        <SegmentedControl
          label="Filter requests"
          items={[
            { value: 'all', label: `All ${list.length}` },
            { value: 'open', label: `Open ${open.length}` },
            { value: 'available', label: `Available ${available.length}` },
          ]}
          value={filter}
          onChange={(v) => setFilter(v as typeof filter)}
        />
      }
    >
      <DataTable
        caption="Request history"
        columns={cols}
        rows={shown}
        sort={sort}
        onSortChange={setSort}
        rowKey={(r) => r.id}
        minWidth={900}
        loading={loading}
        empty="No requests yet. Household members ask from their phone, ⌘K or their Plex watchlist."
      />
    </Section>
  )
}

/** A member's own requests: each a flight with its steps, and Play when it's ready. */
function MyRequests() {
  const { me, canSee } = useShell()
  const mine = useQuery(requestsQuery('all', me.id))
  const account = useQuery(myAccountQuery)
  const list = mine.data?.requests ?? []
  const open = list.filter((r) => r.status !== 'available' && r.status !== 'declined')
  const film = account.data?.quotas.find((q) => q.kind === 'film')
  return (
    <Page>
      <PageHead
        title="Requests"
        icon={<PageIcon path="/requests" size={26} />}
        lede={
          mine.isPending ? (
            <Skeleton shape="text" />
          ) : (
            <>
              {open.length
                ? `${open.length} on ${open.length === 1 ? 'its' : 'their'} way`
                : 'Nothing on its way'}
              {asksLine(film)}
            </>
          )
        }
        actions={
          // F7: asking happens in Discover; without it there's nowhere to go.
          canSee('discover') ? (
            <Link to="/ask" className={buttonClass('primary', 'md', 'rounded-control')}>
              Ask for something
            </Link>
          ) : undefined
        }
      />
      {mine.error ? <ErrorPanel error={mine.error} onRetry={() => void mine.refetch()} /> : null}
      <Section title="Your requests">
        <MyRequestList requests={list} loading={mine.isLoading} />
      </Section>
    </Page>
  )
}

export function MyRequestList({ requests, loading }: { requests: MediaRequest[]; loading?: boolean }) {
  if (loading) return <Skeleton shape="row" />
  if (requests.length === 0)
    return (
      <p className="t-body m-0 text-text-2">
        Nothing asked yet. Ask for a film or series and you'll be told when it's ready to watch.
      </p>
    )
  return (
    <ul className="m-0 grid list-none grid-cols-1 gap-3 p-0 tablet:grid-cols-2 bar:grid-cols-3">
      {requests.map((r) => (
        <li key={r.id} className="min-w-0">
          {r.flight ? (
            <FlightView flight={r.flight} size="compact">
              <Steps step={r.step} title={r.title} />
              {r.voted ? (
                <span className="t-small">{r.user.name} asked first; you added your vote.</span>
              ) : null}
              {r.status === 'available' && r.itemId && (r.kind === 'film' || r.kind === 'series') ? (
                <span className="pt-1">
                  <PlayButton kind={r.kind} id={r.itemId} size="sm" className="rounded-control" />
                </span>
              ) : null}
            </FlightView>
          ) : (
            <article
              aria-label={r.title}
              className="flex min-w-0 flex-col gap-1.5 rounded-card border border-line bg-panel p-3"
            >
              <span className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-[15px] font-semibold">{r.title}</span>
                <Pill tone="error">Declined</Pill>
              </span>
              <span className="t-small">{r.next}</span>
            </article>
          )}
        </li>
      ))}
    </ul>
  )
}
