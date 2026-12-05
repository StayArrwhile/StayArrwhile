import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { useCallback } from 'react'
import { type Schemas } from '@/api/client'
import {
  historyQuery,
  queueQuery,
  usePauseAll,
  usePauseQueueItem,
  useRemoveQueueItem,
  type QueueItem,
} from '@/api/films'
import { subtitleActivityQuery } from '@/api/subtitles'
import { autopilotCardsQuery } from '@/api/autopilot'
import { AutopilotCard, AutopilotLog } from '@/features/autopilot/AutopilotCard'
import { Button, DataTable, type Column, type SortState } from '@/components/primitives'
import {
  flightOfQueue,
  flightWords,
  Page,
  PageHead,
  Pill,
  Section,
  SegmentedControl,
  Skeleton,
} from '@/components/v2'
import { eventWord, historyTone } from '@/features/films/filmStatus'
import { FlightView, useFlightCtx } from '@/features/flight/Flight'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { PageIcon } from '@/features/shell/pageIcons'
import { useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { useUrlSort } from '@/features/shell/useUrlSort'
import { SubtitleNeedsYou } from '@/features/subtitles/SubtitleNeedsYou'
import { SubtitleSyncs } from '@/features/subtitles/SubtitleSyncs'
import { historyDetail } from '@/features/subtitles/words'
import { formatBytes, formatClock, formatStamp } from '@/lib/format'
import { BlockedFix, HealLine } from './BlockedFix'
import { healing } from './healing'
import { Leftovers } from './Leftovers'

type HistoryRow = Schemas['HistoryItem']

/**
 * Activity (F25 phase 3, v0.3.3): a sentence of how things stand, then
 * Needs you first (each card says what happened and has its fix), At sea,
 * Waiting, and Lately. The queue is FlightCards, the same as on Home, the
 * tray, Requests and a title's page; a Table view keeps today's columns
 * and sort in the address (?view=table&qsort=…&qdir=…).
 */
export function ActivityPage() {
  usePageTitle('Activity')
  const { summary, live, now } = useShell()
  const tz = summary?.timeZone ?? 'UTC'
  const clock24 = summary?.ui.clock24 ?? true
  const search = useSearch({ strict: false }) as { view?: 'table' }
  const table = search.view === 'table'
  const q = useQuery(queueQuery)
  const subs = useQuery(subtitleActivityQuery)
  const items = q.data?.items ?? []
  // v0.4.0 (F13): an import the autopilot is trying again waits, it
  // doesn't need you yet.
  const blocked = items.filter((i) => i.status === 'blocked' && !healing(i))
  const fixing = items.filter((i) => i.status === 'blocked' && healing(i))
  const atSea = items
    .filter((i) => i.state === 'inflight' || i.state === 'taxiing' || i.state === 'delayed')
    .filter((i) => i.status !== 'blocked')
  const waiting = [...items.filter((i) => i.state === 'waiting'), ...fixing]
  const problems = subs.data?.problems ?? []
  const pending = q.data?.pending ?? []
  const speed = q.data?.speedBps ?? 0
  const cards = useQuery(autopilotCardsQuery).data?.cards ?? []
  const needs = blocked.length + problems.length + cards.length

  const lede = q.isPending ? (
    <Skeleton shape="text" />
  ) : (
    <>
      {sentence(atSea, waiting.length + pending.length, needs)}
      {speed > 0 ? ` ${formatBytes(speed)}/s in all.` : ''}
    </>
  )

  return (
    <Page>
      <PageHead
        title="Activity"
        icon={<PageIcon path="/activity" size={26} />}
        lede={lede}
        actions={
          <SegmentedControl
            label="Show the queue as"
            items={[
              { value: 'cards', label: 'Cards' },
              { value: 'table', label: 'Table' },
            ]}
            value={table ? 'table' : 'cards'}
            renderLink={(it, props, label) => (
              <Link
                to="/activity"
                search={(prev) => ({ ...prev, view: it.value === 'table' ? ('table' as const) : undefined })}
                replace
                {...props}
              >
                {label}
              </Link>
            )}
          />
        }
      >
        <p className="t-small m-0" role="status">
          {live === 'live' ? (
            <>
              <span aria-hidden="true" className="text-ok">
                ●{' '}
              </span>
              Live · updated {formatClock(now, tz, clock24)}
            </>
          ) : (
            <>
              <span aria-hidden="true" className="text-warn">
                ▲{' '}
              </span>
              Reconnecting to live updates
            </>
          )}
        </p>
      </PageHead>

      {q.isError ? <ErrorPanel error={q.error} onRetry={() => void q.refetch()} /> : null}

      <Section title="Needs you" note={needs ? `${needs} to fix here` : undefined}>
        {needs === 0 ? (
          <p role="status" className="t-body m-0 text-text-2">
            <span aria-hidden="true" className="text-ok">
              ●{' '}
            </span>
            Clear skies: nothing needs a decision. Everything else is handled by itself.
          </p>
        ) : (
          <ul className="m-0 grid list-none grid-cols-1 gap-3 p-0 tablet:grid-cols-2">
            {blocked.map((b) => (
              <li key={b.id} className="min-w-0">
                <BlockedFix item={b} />
              </li>
            ))}
            {problems.map((p) => (
              <li key={`sub-${p.id}`} className="min-w-0">
                <SubtitleNeedsYou problem={p} />
              </li>
            ))}
            {cards.map((c) => (
              <li key={`ap-${c.id}`} className="min-w-0">
                <AutopilotCard card={c} />
              </li>
            ))}
          </ul>
        )}
      </Section>

      {table ? (
        <QueueTable items={items} />
      ) : (
        <>
          <Section
            title="At sea"
            note={atSea.length ? `${atSea.length} on ${atSea.length === 1 ? 'its' : 'their'} way` : undefined}
            more={<PauseAll items={items} />}
          >
            {q.isPending ? (
              <Skeleton shape="row" />
            ) : atSea.length === 0 ? (
              <p className="t-body m-0 text-text-2">
                <span aria-hidden="true">○ </span>
                Nothing is at sea. Add a film or run a search, and it shows up here live.
              </p>
            ) : (
              <ul aria-label="At sea" className="m-0 grid list-none grid-cols-1 gap-3 p-0 bar:grid-cols-2">
                {atSea.map((i) => (
                  <li key={i.id} className="min-w-0">
                    <QueueFlight item={i} />
                  </li>
                ))}
              </ul>
            )}
          </Section>

          <Section title="Waiting">
            {waiting.length === 0 &&
            pending.length === 0 &&
            !subs.data?.syncs?.running &&
            !subs.data?.syncs?.queuedCount ? (
              <p className="t-body m-0 text-text-2">
                <span aria-hidden="true">○ </span>
                Nothing is waiting for a slot or a delay.
              </p>
            ) : null}
            {waiting.length ? (
              <ul aria-label="Waiting" className="m-0 grid list-none grid-cols-1 gap-3 p-0 bar:grid-cols-2">
                {waiting.map((i) => (
                  <li key={i.id} className="min-w-0">
                    <QueueFlight item={i} />
                  </li>
                ))}
              </ul>
            ) : null}
            {pending.length ? (
              <section aria-labelledby="held-h" className="flex flex-col gap-2">
                <h3 id="held-h" className="m-0 text-[15px] font-semibold">
                  Held by delay profiles
                </h3>
                <ul className="m-0 flex list-none flex-col gap-2 p-0">
                  {pending.map((p) => (
                    <li
                      key={`${p.itemId}-${p.title}`}
                      className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 rounded-card border border-line bg-panel px-4 py-3"
                    >
                      <Pill tone="idle">Waiting</Pill>
                      <span className="text-[15px] font-semibold">{p.itemTitle}</span>
                      <span className="t-small">until {formatClock(p.pendingUntil, tz, clock24)}</span>
                      <span className="t-readout basis-full break-all text-xs text-text-2">{p.title}</span>
                    </li>
                  ))}
                </ul>
              </section>
            ) : null}
            <SubtitleSyncs syncs={subs.data?.syncs} now={now} />
          </Section>
        </>
      )}

      <Leftovers />

      <Section
        id="autopilot"
        title="Autopilot"
        note="What it fixed by itself, and why"
        more={
          <Link to="/settings/autopilot" className="tap text-text-2 no-underline hover:text-text">
            Autopilot settings <span aria-hidden="true">›</span>
          </Link>
        }
      >
        <AutopilotLog />
      </Section>

      <Lately />
    </Page>
  )
}

/** "3 at sea, 1 unloading and 1 needs you." The lede, from the queue. */
function sentence(atSea: QueueItem[], waiting: number, needs: number): string {
  const sea = atSea.filter((i) => i.state === 'inflight').length
  const unloading = atSea.filter((i) => i.state === 'taxiing').length
  const delayed = atSea.filter((i) => i.state === 'delayed').length
  const parts = [
    sea ? `${sea} at sea` : '',
    unloading ? `${unloading} unloading` : '',
    delayed ? `${delayed} delayed` : '',
    waiting ? `${waiting} waiting` : '',
    needs ? `${needs} ${needs === 1 ? 'needs' : 'need'} you` : '',
  ].filter(Boolean)
  if (parts.length === 0) return 'Calm: nothing is at sea and nothing needs you.'
  const last = parts.pop()!
  return `${parts.length ? `${parts.join(', ')} and ${last}` : last}.`.replace(/^./, (c) => c.toUpperCase())
}

/** A download as a full FlightCard, with Pause or Resume and Remove. */
function QueueFlight({ item }: { item: QueueItem }) {
  const remove = useRemoveQueueItem()
  const pause = usePauseQueueItem()
  const name = item.itemTitle || item.title
  const pausable = item.status === 'downloading' || item.status === 'paused' || item.status === 'queued'
  return (
    <FlightView
      flight={flightOfQueue(item)}
      size="full"
      actions={
        <>
          {pausable ? (
            <Button
              variant="secondary"
              size="sm"
              aria-label={`${item.status === 'paused' ? 'Resume' : 'Pause'} ${name}`}
              busy={pause.isPending}
              onClick={() => pause.mutate({ id: item.id, paused: item.status !== 'paused' })}
            >
              {item.status === 'paused' ? 'Resume' : 'Pause'}
            </Button>
          ) : null}
          <Button
            variant="quiet"
            size="sm"
            aria-label={`Remove ${name} from the queue`}
            busy={remove.isPending}
            onClick={() => remove.mutate({ id: item.id })}
          >
            Remove
          </Button>
        </>
      }
    >
      {item.heal && item.heal.nextAt > 0 ? <HealLine item={item} /> : null}
      {item.watch ? (
        <p className="t-small m-0">
          <span className="font-semibold text-text">Autopilot · </span>
          {item.watch}
        </p>
      ) : null}
      <InlineProblem error={remove.error ?? pause.error} />
    </FlightView>
  )
}

/** Pause all / Resume all (D2Activity's queue header; phase 9). */
function PauseAll({ items }: { items: QueueItem[] }) {
  const pause = usePauseAll()
  const active = items.filter((i) => i.status === 'queued' || i.status === 'downloading').length
  const paused = items.filter((i) => i.status === 'paused').length
  if (active === 0 && paused === 0) return null
  const resume = active === 0
  return (
    <>
      <Button variant="secondary" size="sm" busy={pause.isPending} onClick={() => pause.mutate(!resume)}>
        {resume ? `Resume all (${paused})` : `Pause all (${active})`}
      </Button>
      <span aria-live="polite" className="t-small font-normal">
        {pause.data
          ? pause.data.failed.length
            ? `▲ ${pause.data.changed} changed · ${pause.data.failed.length} didn't: ${pause.data.failed[0]}`
            : `● ${pause.data.changed} ${pause.variables ? 'paused' : 'resumed'}`
          : ''}
      </span>
      {pause.error ? <InlineProblem error={pause.error} /> : null}
    </>
  )
}

/** The queue as a table, with today's columns; its sort is in the address (qsort, qdir). */
function QueueTable({ items }: { items: QueueItem[] }) {
  const ctx = useFlightCtx()
  const search = useSearch({ strict: false }) as { qsort?: string; qdir?: 'asc' | 'desc' }
  const navigate = useNavigate()
  const sort: SortState | null = search.qsort ? { key: search.qsort, dir: search.qdir ?? 'asc' } : null
  const setSort = useCallback(
    (s: SortState) =>
      void navigate({
        to: '.',
        search: (prev: Record<string, unknown>) => ({ ...prev, qsort: s.key, qdir: s.dir }),
        replace: true,
        resetScroll: false,
      }),
    [navigate],
  )
  const cols: Column<QueueItem>[] = [
    {
      key: 'title',
      header: 'Title',
      sort: (i) => i.itemTitle || i.title,
      render: (i) => (
        <span className="flex min-w-[180px] flex-col gap-0.5">
          {i.href ? (
            <Link to={i.href} className="font-semibold text-text">
              {i.itemTitle || i.title}
            </Link>
          ) : (
            <span className="font-semibold">{i.itemTitle || i.title}</span>
          )}
          {i.label ? <span className="t-small">{i.label}</span> : null}
        </span>
      ),
    },
    {
      key: 'state',
      header: 'Where it is',
      sort: (i) => ['delayed', 'inflight', 'taxiing', 'waiting', 'landed', 'lost'].indexOf(i.state),
      render: (i) => {
        const w = flightWords(flightOfQueue(i), ctx)
        return (
          <Pill tone={w.tone} symbol={w.symbol}>
            {w.pill}
          </Pill>
        )
      },
    },
    {
      key: 'size',
      header: 'Size',
      numeric: true,
      sort: (i) => i.size,
      render: (i) => `${formatBytes(Math.max(0, i.size - i.sizeLeft))} / ${formatBytes(i.size)}`,
    },
    {
      key: 'speed',
      header: 'Speed',
      numeric: true,
      sort: (i) => i.speedBps,
      render: (i) => `${formatBytes(i.speedBps)}/s`,
    },
    {
      key: 'eta',
      header: 'Time left',
      numeric: true,
      sort: (i) => i.etaS,
      render: (i) => (i.etaS ? eta(i.etaS) : '—'),
    },
    { key: 'client', header: 'Client', sort: (i) => i.client, render: (i) => i.client },
    { key: 'indexer', header: 'Indexer', sort: (i) => i.indexer, render: (i) => i.indexer },
    { key: 'score', header: 'Score', numeric: true, sort: (i) => i.score, render: (i) => String(i.score) },
    {
      key: 'release',
      header: 'Release',
      sort: (i) => i.title,
      className: 'max-w-[360px] break-all font-mono text-xs text-text-2',
      render: (i) => i.title,
    },
  ]
  return (
    <Section title="The queue" note={`${items.length} in all`}>
      <DataTable<QueueItem>
        caption="Queue"
        columns={cols}
        rows={items}
        rowKey={(i) => i.id}
        sort={sort}
        onSortChange={setSort}
        minWidth={980}
        empty="Nothing is in the queue."
      />
    </Section>
  )
}

function eta(s: number) {
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  return h ? `${h} h ${m} min` : `${Math.max(1, m)} min`
}

/** Lately: the recent history, sortable by its headings (field notes item 19). */
function Lately() {
  const { summary } = useShell()
  const tz = summary?.timeZone ?? 'UTC'
  const clock24 = summary?.ui.clock24 ?? true
  const { data: hist } = useQuery(historyQuery(12))
  const [sort, setSort] = useUrlSort()
  const cols: Column<HistoryRow>[] = [
    {
      key: 'time',
      header: 'Time',
      sort: (h) => h.at,
      sortFirst: 'desc',
      className: 'whitespace-nowrap text-sm text-text-2',
      render: (h) => formatStamp(h.at, tz, clock24, false),
    },
    {
      key: 'title',
      header: 'Title',
      sort: (h) => h.itemTitle,
      render: (h) =>
        h.itemKind === 'film' ? (
          <Link to="/films/$id" params={{ id: String(h.itemId) }} className="font-semibold text-text">
            {h.itemTitle || 'film'}
          </Link>
        ) : (
          h.itemTitle || <span className="text-text-2">No longer in the library</span>
        ),
    },
    {
      key: 'event',
      header: 'What happened',
      sort: (h) => h.event,
      render: (h) => <Pill tone={historyTone(h.event, h.data)}>{eventWord(h)}</Pill>,
    },
    {
      key: 'quality',
      header: 'Quality',
      className: 'text-sm',
      sort: (h) => historyDetail(h),
      render: (h) => historyDetail(h),
    },
    {
      key: 'source',
      header: 'Release',
      sort: (h) => h.sourceTitle,
      className: 'max-w-[360px] break-all font-mono text-xs text-text-2',
      // v0.4.3 (item 124): what became of the download's files after.
      render: (h) =>
        typeof h.data.cleanup === 'string' ? (
          <>
            {h.sourceTitle}
            <span className="mt-0.5 block break-normal font-sans">{h.data.cleanup}</span>
          </>
        ) : (
          h.sourceTitle
        ),
    },
  ]
  return (
    <Section title="Lately">
      <DataTable<HistoryRow>
        caption="Recent history"
        columns={cols}
        rows={hist?.items ?? []}
        rowKey={(h) => h.id}
        sort={sort}
        onSortChange={setSort}
        empty="No history yet."
      />
    </Section>
  )
}
