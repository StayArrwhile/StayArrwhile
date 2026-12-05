import { useQuery } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import {
  indexerListQuery,
  protoLine,
  useRetryIndexer,
  useSetEnabled,
  useTestAll,
  useTestIndexer,
  type Indexer,
  type IndexerTestResult,
} from '@/api/indexers'
import { schedulesQuery } from '@/api/queries'
import { Button, cx, DataTable, Switch, type Column, type Tone } from '@/components/primitives'
import { Page, PageHead, Pill, Section, Sheet, Skeleton } from '@/components/v2'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { PageIcon } from '@/features/shell/pageIcons'
import { useIsPhone } from '@/features/shell/useIsPhone'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { useUrlSort } from '@/features/shell/useUrlSort'
import { formatInterval, formatWhen } from '@/lib/format'
import { AddIndexer } from './AddIndexer'
import { IndexerDialog } from './IndexerDialog'
import { DefinitionsGroup, FeedsGroup, RateGroup, SearchGroup } from './IndexerSettings'
import {
  formatMs,
  indexersLede,
  indexerStatus,
  SLOW_MS,
  trouble,
  useClock,
  type Clock,
} from './indexerStatus'

function testText(r: IndexerTestResult | undefined): { text: string; tone?: Tone } {
  if (!r) return { text: 'Test' }
  if (r.skipped) return { text: '○ off', tone: 'idle' }
  if (r.ok)
    return {
      text: `${r.ms >= SLOW_MS ? '▲' : '✓'} ${r.ms < 1 ? '<1 ms' : formatMs(r.ms)}`,
      tone: r.ms >= SLOW_MS ? 'warn' : 'ok',
    }
  if (r.status) return { text: `▲ ${r.status}`, tone: 'warn' }
  if (/sign|login|cookie|captcha|password/i.test(r.message)) return { text: '✕ sign-in', tone: 'error' }
  return { text: '✕ failed', tone: 'error' }
}

const toneClass: Record<string, string> = {
  ok: 'border-ok text-ok',
  warn: 'border-warn text-warn',
  error: 'border-error text-error-text',
  idle: 'border-line-strong text-text-2',
}

function lastError(ix: Indexer, c: Clock): string {
  const st = ix.status
  const when = (ms: number) => formatWhen(ms, c.now, c.tz, c.clock24)
  if (!ix.enabled && st.disabledAt) {
    const day = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', timeZone: c.tz }).format(
      st.disabledAt,
    )
    return `Switched off by you ${day}${st.lastError ? ` · ${st.lastError}` : ''}`
  }
  if (!st.lastErrorAt || !st.lastError || c.now - st.lastErrorAt > 7 * 86_400_000)
    return 'None in the last 7 days'
  return `${when(st.lastErrorAt)} · ${st.lastError}`
}

function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? '' : 's'}`
}

/**
 * Indexers (F25 phase 3, v0.3.3): one page. A sentence names what is
 * failing and what rests until when; then one table, with each row's fix
 * on it (Try now, Replace, Edit, Test); then the settings that were on
 * Settings · Indexers, as groups: Search and FlareSolverr, rate limits,
 * feeds for other apps and the Cardigann definitions. Add indexer (the
 * page's one brass button) opens the picker in a sheet. Download clients
 * are on Connections only.
 */
export function IndexersPage() {
  usePageTitle('Indexers')
  const [sort, setSort] = useUrlSort()
  const c = useClock()
  const phone = useIsPhone()
  const ixs = useQuery(indexerListQuery)
  const schedules = useQuery(schedulesQuery)
  const [adding, setAdding] = useState(false)
  const [replacing, setReplacing] = useState<Indexer | null>(null)
  const [editing, setEditing] = useState<Indexer | null>(null)
  const [tested, setTested] = useState<Record<number, IndexerTestResult>>({})
  const testAll = useTestAll()
  const list = useMemo(() => ixs.data ?? [], [ixs.data])
  const total = list.length
  const allTested = total > 0 && list.every((i) => tested[i.id])
  const healthEvery = schedules.data?.find((s) => s.kind === 'indexer_health')
  const limited = list.some(
    (i) => i.enabled && i.status.state === 'backoff' && i.status.reason === 'rate_limited',
  )

  const doTestAll = () => {
    if (allTested) {
      setTested({})
      return
    }
    testAll.mutate(undefined, {
      onSuccess: (rs) => setTested(Object.fromEntries(rs.map((r) => [r.id, r]))),
    })
  }
  const closeAdd = () => {
    setAdding(false)
    setReplacing(null)
  }

  const cols: Column<Indexer>[] = [
    {
      key: 'name',
      header: 'Indexer',
      sort: (ix) => ix.name,
      render: (ix) => (
        <span className="flex min-w-[170px] flex-col gap-0.5 py-1">
          <button
            type="button"
            onClick={() => setEditing(ix)}
            aria-label={`Edit ${ix.name}`}
            className={cx(
              'min-h-11 min-w-11 self-start border-0 bg-transparent p-0 text-left text-[15px] font-semibold underline-offset-4 hover:underline phone:min-h-10 phone:min-w-10',
              ix.enabled ? 'text-text' : 'text-text-2',
            )}
          >
            {ix.name}
          </button>
          <span className="t-small">{protoLine(ix)}</span>
          {ix.throughProwlarr ? (
            <span className="flex flex-col items-start gap-1.5 pt-1">
              <Pill tone="warn" symbol="◐">
                Through Prowlarr
              </Pill>
              <span className="t-small max-w-[260px]">Stops working if Prowlarr stops.</span>
              <Button
                variant="secondary"
                size="sm"
                aria-label={`Replace with a direct connection: ${ix.name}`}
                onClick={() => {
                  setReplacing(ix)
                  setAdding(true)
                }}
              >
                Replace with a direct connection
              </Button>
            </span>
          ) : null}
        </span>
      ),
    },
    {
      key: 'status',
      header: 'Where it stands',
      sort: (ix) => indexerStatus(ix, c).text,
      render: (ix) => <StatusCell ix={ix} c={c} />,
    },
    {
      key: 'resp',
      header: 'Answers in',
      numeric: true,
      sort: (ix) => (ix.enabled && ix.stats.calls24h > 0 ? ix.status.avgMs : null),
      render: (ix) =>
        ix.enabled && ix.stats.calls24h > 0 ? (
          <span className={cx(ix.status.avgMs >= SLOW_MS ? 'text-warn' : 'text-text')}>
            {ix.status.avgMs >= SLOW_MS ? <span aria-hidden="true">▲ </span> : null}
            {ix.status.avgMs < 1 ? '<1 ms' : formatMs(ix.status.avgMs)}
          </span>
        ) : (
          <span className="text-text-2">—</span>
        ),
    },
    {
      key: 'success',
      header: 'Last 24 h',
      sort: (ix) => (ix.stats.success24h >= 0 ? ix.stats.success24h : null),
      sortFirst: 'desc',
      render: (ix) => (
        <span className="block min-w-[120px] text-[13px]">
          {ix.stats.calls24h === 0 ? (
            <span className="text-text-2">No calls</span>
          ) : (
            <>
              {ix.stats.success24h}% answered
              <span className="block text-text-2">
                {plural(ix.stats.calls24h, 'call')}, {ix.stats.failures24h} failed
              </span>
            </>
          )}
        </span>
      ),
    },
    {
      key: 'grabs',
      header: 'Grabs',
      sort: (ix) => ix.stats.grabsWeek,
      sortFirst: 'desc',
      render: (ix) => (
        <span className="block whitespace-nowrap text-[13px]">
          {ix.stats.grabsToday} today
          <span className="block text-text-2">{ix.stats.grabsWeek} this week</span>
        </span>
      ),
    },
    {
      key: 'err',
      header: 'Last error',
      render: (ix) => (
        <span className="block min-w-[130px] max-w-[260px] text-[13px] text-text-2">{lastError(ix, c)}</span>
      ),
    },
    {
      key: 'test',
      header: 'Test · on',
      render: (ix) => (
        <TestCell ix={ix} result={tested[ix.id]} onTested={(r) => setTested((t) => ({ ...t, [ix.id]: r }))} />
      ),
    },
  ]

  const failing = list.filter((ix) => trouble(ix) === 'failing').length
  const resting = list.filter((ix) => trouble(ix) === 'resting').length

  return (
    <Page>
      <PageHead
        title="Indexers"
        icon={<PageIcon path="/indexers" size={26} />}
        lede={ixs.isPending ? <Skeleton shape="text" /> : indexersLede(list, c)}
        saves="Each group below saves on its own."
        actions={
          <>
            <Button variant="secondary" busy={testAll.isPending} onClick={doTestAll} disabled={total === 0}>
              {allTested ? 'Clear test results' : 'Test all'}
            </Button>
            <Button
              variant="primary"
              aria-haspopup="dialog"
              onClick={() => {
                setReplacing(null)
                setAdding(true)
              }}
            >
              Add indexer
            </Button>
          </>
        }
      />
      <InlineProblem error={testAll.error} />
      {ixs.error ? <ErrorPanel error={ixs.error} onRetry={() => void ixs.refetch()} /> : null}

      <Section
        title="Your indexers"
        note={[
          `${total} set up`,
          failing ? `✕ ${failing} failing` : '',
          resting ? `▲ ${resting} resting` : '',
          healthEvery ? `checked every ${formatInterval(healthEvery.intervalS)}` : '',
        ]
          .filter(Boolean)
          .join(' · ')}
      >
        <DataTable
          caption="Indexer health"
          columns={cols}
          rows={list}
          sort={sort}
          onSortChange={setSort}
          rowKey={(ix) => ix.id}
          minWidth={1000}
          dense
          loading={ixs.isPending}
          empty={
            <span className="text-sm text-text-2">
              None set up: use Add indexer above, or bring them over from Prowlarr with the import.
            </span>
          }
        />
      </Section>

      <div className="flex flex-col gap-8">
        <SearchGroup />
        <RateGroup advice={limited || list.some((i) => i.rssFixed)} clock={c} />
        <FeedsGroup />
        <DefinitionsGroup />
      </div>

      <Sheet
        open={adding}
        onOpenChange={(o) => (o ? setAdding(true) : closeAdd())}
        title={replacing ? `Replace ${replacing.name} with a direct connection` : 'Add indexer'}
        from={phone ? 'bottom' : 'center'}
        narrow={false}
      >
        {adding ? (
          <AddIndexer key={replacing?.id ?? 'new'} replacing={replacing ?? undefined} onDone={closeAdd} />
        ) : null}
      </Sheet>
      {editing ? <IndexerDialog ix={editing} onClose={() => setEditing(null)} /> : null}
    </Page>
  )
}

function TestCell({
  ix,
  result,
  onTested,
}: {
  ix: Indexer
  result?: IndexerTestResult
  onTested: (r: IndexerTestResult) => void
}) {
  const test = useTestIndexer()
  const sw = useSetEnabled()
  const t = testText(ix.enabled ? result : result ? { ...result, skipped: true } : undefined)
  return (
    <span className="flex items-center gap-2.5">
      <Button
        variant="secondary"
        size="sm"
        title={result?.message || undefined}
        busy={test.isPending}
        disabled={!ix.enabled}
        className={cx('min-w-[84px]', t.tone && toneClass[t.tone])}
        onClick={() => test.mutate(ix.id, { onSuccess: onTested })}
      >
        {t.text === 'Test' ? (
          <>
            Test<span className="sr-only"> {ix.name}</span>
          </>
        ) : (
          <>
            <span className="sr-only">Test {ix.name}, last result: </span>
            {t.text}
          </>
        )}
      </Button>
      <Switch
        checked={ix.enabled}
        onCheckedChange={(on) => sw.mutate({ id: ix.id, enabled: on })}
        label={`${ix.name} enabled`}
        showText={false}
      />
      {result && !result.ok && !result.skipped ? (
        <span className="sr-only" role="status">{`${ix.name}: ${result.message}`}</span>
      ) : null}
    </span>
  )
}

/**
 * Where an indexer stands, as a pill; a resting one has "Try now", which
 * lifts the rest and tests it straight away (field notes item 60).
 */
function StatusCell({ ix, c }: { ix: Indexer; c: Clock }) {
  const s = indexerStatus(ix, c)
  const retry = useRetryIndexer()
  const resting = ix.enabled && ix.status.state === 'backoff'
  const failed = retry.data && !retry.data.ok ? retry.data.message : ''
  return (
    <span className="flex flex-wrap items-center gap-2">
      <Pill tone={s.tone}>{s.text}</Pill>
      {resting ? (
        <Button
          variant="secondary"
          size="sm"
          busy={retry.isPending}
          aria-label={`Try now ${ix.name}`}
          onClick={() => retry.mutate(ix.id)}
        >
          Try now
        </Button>
      ) : null}
      <span role="status" title={failed || undefined} className="t-small text-error-text">
        {failed ? (
          <>
            ✕ still failing
            <span className="sr-only">
              : {ix.name}, {failed}
            </span>
          </>
        ) : null}
      </span>
    </span>
  )
}
