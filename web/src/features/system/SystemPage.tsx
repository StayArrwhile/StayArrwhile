import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { AlertDialog } from 'radix-ui'
import { healthQuery, useRetryIndexer } from '@/api/indexers'
import { jobQuery } from '@/api/queries'
import {
  runningJobsQuery,
  statusQuery,
  useBackupNow,
  useRestart,
  useRunHealthChecks,
  type SystemStatus,
} from '@/api/system'
import { Button, buttonClass, Logo, SegmentedProgress, Wordmark } from '@/components/primitives'
import { HealthRow, Instrument, InstrumentStrip, Page, PageHead, Section, Skeleton } from '@/components/v2'
import { PageIcon } from '@/features/shell/pageIcons'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { formatStamp } from '@/lib/format'
import { BackgroundWork } from './BackgroundWork'
import { BackupsSection, Restarting } from './Backups'
import { FileDetails } from './FileDetails'
import { LogsSection } from './Logs'
import { memoryReading, mib, uptime } from './words'

interface Gauge {
  label: string
  value: string
  sub: string
  tone?: 'warn'
}

/**
 * The resources as readings with a sentence each (v0.3.3: no dials here;
 * only what measures against a limit keeps one, and that is on Home).
 */
function gauges(st: SystemStatus | undefined): Gauge[] {
  if (!st) {
    return ['CPU', 'Memory', 'Database', 'Job queue'].map((label) => ({
      label,
      value: '—',
      sub: 'No reading yet',
    }))
  }
  const cores = st.cpuCores >= 10 ? Math.round(st.cpuCores) : Number(st.cpuCores.toFixed(1))
  const cpu = Math.round(st.cpuPercent)
  const mem = memoryReading(st)
  const db = st.dbSizeBytes
  const dbPct = st.diskFreeBytes > 0 ? (db / (db + st.diskFreeBytes)) * 100 : 0
  const q = st.queue
  const qPct = q.workers > 0 ? (q.running / q.workers) * 100 : 0
  return [
    {
      label: 'CPU',
      value: st.cpuKnown ? `${cpu}%` : '—',
      sub: `${cores} ${cores === 1 ? 'core' : 'cores'}${st.cpuPeakPercent > 0 ? ` · peak ${Math.round(st.cpuPeakPercent)}% in 24 h` : ''}`,
    },
    { label: 'Memory', value: mem.value, sub: mem.note, tone: mem.tone },
    {
      label: 'Database',
      value: mib(db),
      sub: `SQLite ${st.sqliteVersion} · ${st.journalMode.toUpperCase()}${st.dbWalBytes > 0 ? ` · WAL ${mib(st.dbWalBytes)}` : ''} · ${dbPct < 1 && dbPct > 0 ? 'under 1' : Math.round(dbPct)}% of its disk`,
    },
    {
      label: 'Job queue',
      value: `${q.running} running`,
      sub: `of ${q.workers} workers (${Math.round(qPct)}%) · ${q.queued} waiting · ${q.failedToday} failed today`,
    },
  ]
}

function RestartButton() {
  const restart = useRestart()
  if (restart.isSuccess) {
    return (
      <Restarting what="StayArrwhile is stopping every service and starting again. This page reloads when it answers." />
    )
  }
  return (
    <AlertDialog.Root onOpenChange={(o) => !o && restart.reset()}>
      <AlertDialog.Trigger className={buttonClass('secondary', 'md')}>Restart</AlertDialog.Trigger>
      <AlertDialog.Portal>
        <AlertDialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <AlertDialog.Content className="fixed left-1/2 top-1/2 z-50 flex w-[min(480px,92vw)] -translate-x-1/2 -translate-y-1/2 flex-col gap-4 rounded-card border border-line-strong bg-raised p-6">
          <AlertDialog.Title className="t-section m-0">Restart StayArrwhile?</AlertDialog.Title>
          <AlertDialog.Description className="t-body m-0 text-text-2">
            Every service stops and starts again, which takes a few seconds. Running jobs stop and are queued
            again; downloads carry on in their clients.
          </AlertDialog.Description>
          {restart.error ? <ErrorPanel error={restart.error} /> : null}
          <div className="flex flex-wrap justify-end gap-2.5">
            <AlertDialog.Cancel className={buttonClass('secondary', 'md')}>Cancel</AlertDialog.Cancel>
            <AlertDialog.Action
              className={buttonClass('primary', 'md')}
              onClick={(e) => {
                e.preventDefault()
                restart.mutate()
              }}
            >
              {restart.isPending ? 'Restarting…' : 'Restart now'}
            </AlertDialog.Action>
          </div>
        </AlertDialog.Content>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  )
}

export function BackupNow() {
  const run = useBackupNow()
  const job = useQuery(jobQuery(run.data?.id ?? 0)).data
  const busy = run.isPending || job?.status === 'running' || job?.status === 'queued'
  return (
    <span className="flex max-w-[280px] flex-col items-end gap-1">
      <Button
        variant="primary"
        size="md"
        onClick={() => {
          if (!busy) run.mutate()
        }}
        aria-disabled={busy || undefined}
      >
        {busy ? 'Backing up…' : 'Back up now'}
      </Button>
      <span aria-live="polite" className="t-small break-words text-right">
        {job?.status === 'done' ? (
          <span className="text-ok">● Written: it’s first in the Backups list</span>
        ) : null}
        {job?.status === 'failed' ? <span className="text-error-text">✕ {job.message}</span> : null}
      </span>
      {run.error ? <ErrorPanel error={run.error} /> : null}
    </span>
  )
}

function HealthSection() {
  const health = useQuery(healthQuery)
  const runNow = useRunHealthChecks()
  const checks = health.data ?? []
  return (
    <Section
      id="health-h"
      title="Health checks"
      more={
        <Button
          variant="secondary"
          size="sm"
          onClick={() => runNow.mutate()}
          aria-disabled={runNow.isPending || undefined}
        >
          {runNow.isPending ? 'Checking…' : 'Check now'}
        </Button>
      }
    >
      {health.error ? <ErrorPanel error={health.error} onRetry={() => void health.refetch()} /> : null}
      {runNow.error ? <ErrorPanel error={runNow.error} /> : null}
      <ul
        className="m-0 flex max-w-[900px] list-none flex-col p-0"
        aria-busy={health.isPending || undefined}
        data-health-list=""
      >
        {health.isPending ? (
          <li>
            <Skeleton shape="row" />
          </li>
        ) : null}
        {[...checks]
          .sort((a, b) => rank[a.tone] - rank[b.tone])
          .map((c) => {
            const external = c.href ? /^https?:/i.test(c.href) : false
            // Item 100: a row that is fine carries no button (one with a
            // button read as something to do); its name goes to the place.
            const needsLook = c.tone !== 'ok'
            const fixCls = buttonClass('secondary', 'sm')
            const title =
              !needsLook && c.href ? (
                external ? (
                  <a href={c.href} target="_blank" rel="noreferrer noopener" className={nameCls}>
                    {c.title}
                    <span className="sr-only"> (opens in a new tab)</span>
                  </a>
                ) : (
                  <Link to={c.href} className={nameCls}>
                    {c.title}
                  </Link>
                )
              ) : (
                c.title
              )
            return (
              <HealthRow
                key={c.id}
                tone={c.tone}
                word={c.state}
                title={title}
                detail={c.detail}
                fix={
                  needsLook && (c.retryIndexerId || (c.fix && c.href)) ? (
                    <>
                      {c.retryIndexerId ? <TryNow id={c.retryIndexerId} title={c.title} /> : null}
                      {c.fix && c.href ? (
                        external ? (
                          <a href={c.href} target="_blank" rel="noreferrer noopener" className={fixCls}>
                            {c.fix}
                            <span className="sr-only"> (opens in a new tab)</span>
                          </a>
                        ) : (
                          <Link to={c.href} className={fixCls}>
                            {c.fix}
                          </Link>
                        )
                      ) : null}
                    </>
                  ) : undefined
                }
              />
            )
          })}
      </ul>
    </Section>
  )
}

function RunningSection() {
  const jobs = useQuery(runningJobsQuery)
  const list = jobs.data ?? []
  return (
    <Section id="tasks-h" title="Running now" note={`${list.length} ${list.length === 1 ? 'job' : 'jobs'}`}>
      {jobs.error ? <ErrorPanel error={jobs.error} onRetry={() => void jobs.refetch()} /> : null}
      {list.length === 0 && !jobs.isPending ? (
        <p className="t-body m-0 text-text-2">
          <span aria-hidden="true">○ </span>Nothing running. Scheduled jobs show here with live progress while
          they work.
        </p>
      ) : null}
      {list.map((j) => {
        const pct = Math.round(j.progress * 100)
        return (
          <div key={j.id} className="flex flex-col gap-2 border-t border-line py-3 first:border-t-0">
            <span className="flex justify-between gap-2.5">
              <span className="text-[15px] font-semibold">{j.label}</span>
              <span className="t-readout text-xs text-teal">
                <span aria-hidden="true">◐ </span>
                {pct}%
              </span>
            </span>
            <SegmentedProgress
              value={j.progress}
              segments={20}
              height={6}
              gap={2}
              label={j.label}
              valueText={`${pct} percent`}
            />
            <span className="t-small">{j.message || 'Starting…'}</span>
          </div>
        )
      })}
    </Section>
  )
}

function About({ st, tz, clock24 }: { st: SystemStatus; tz: string; clock24: boolean }) {
  const rows: Array<[string, string]> = [
    ['Version', `${st.version}${st.commit && st.commit !== 'none' ? ` · ${st.commit}` : ''}`],
    [
      'Runtime',
      `${st.goVersion.replace(/^go/, 'Go ')} · single binary · ${st.os}/${st.arch}${st.inContainer ? ' · in a container' : ''}`,
    ],
    ['Database', `SQLite ${st.sqliteVersion} · ${st.journalMode.toUpperCase()} · schema ${st.schema}`],
    ['Config folder', st.configDir],
    ['Media folder', st.mediaDir],
    [
      'Web',
      `${st.listen}${st.urlBase ? ` · base ${st.urlBase}` : ''}${st.publicUrl ? ` · ${st.publicUrl}` : ''}`,
    ],
    ['Compatible APIs', st.compat.join(' · ')],
    ['Started', `${formatStamp(st.startedAt, tz, clock24)} · ${st.timeZone}`],
  ]
  return (
    <section aria-labelledby="about-h" className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-4">
        <Logo height={48} />
        <div className="flex min-w-0 flex-col gap-1.5">
          <h2 id="about-h" className="t-section m-0">
            About this install
          </h2>
          <p className="m-0 text-sm text-text-2">
            <Wordmark size={17} className="inline-block text-text" /> {st.version}
          </p>
        </div>
      </div>
      <dl className="m-0 grid grid-cols-1 gap-x-8 gap-y-2.5 tablet:grid-cols-[180px_minmax(0,1fr)]">
        {rows.map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-sm font-semibold text-text-2">{k}</dt>
            <dd className="t-readout m-0 break-words text-text">{v}</dd>
          </div>
        ))}
      </dl>
    </section>
  )
}

/**
 * System (F25 phase 3, v0.3.3): a sentence, then the health checks first,
 * each with its fix; running jobs and background work; the file details;
 * the resources as readings (no dials); backups with restore; the log
 * viewer; about this install.
 */
export function SystemPage() {
  usePageTitle('System')
  const { summary } = useShell()
  const status = useQuery(statusQuery)
  const health = useQuery(healthQuery)
  const checks = health.data ?? []
  // A resting indexer comes back by itself: said apart, not as needing a look (v0.3.3).
  const resting = checks.filter((c) => c.tone !== 'ok' && c.resting).length
  const warn = checks.filter((c) => c.tone !== 'ok' && !c.resting).length
  const passing = checks.length - warn - resting
  const restingWords = resting ? `${resting} ${resting === 1 ? 'indexer is' : 'indexers are'} resting` : ''
  const st = status.data
  const tz = summary?.timeZone ?? st?.timeZone ?? 'UTC'
  const clock24 = summary?.ui.clock24 ?? true
  const now = summary?.now ?? 0
  const lede = health.isPending ? (
    <Skeleton shape="text" />
  ) : (
    <>
      {warn || resting
        ? `${[warn ? `${warn} ${warn === 1 ? 'check needs' : 'checks need'} a look` : '', restingWords].filter(Boolean).join(', ')}; ${passing} ${passing === 1 ? 'passes' : 'pass'}.`
        : `All ${passing} ${passing === 1 ? 'check passes' : 'checks pass'}.`}
      {st
        ? ` ${st.version}, up ${uptime(st.uptimeS)}, ${st.inContainer ? 'in Docker on ' : 'on '}${st.os}/${st.arch}.`
        : ''}
    </>
  )
  return (
    <Page>
      <PageHead
        title="System"
        icon={<PageIcon path="/system" size={26} />}
        lede={lede}
        actions={
          <>
            <RestartButton />
            <BackupNow />
          </>
        }
      />
      {status.error ? <ErrorPanel error={status.error} onRetry={() => void status.refetch()} /> : null}
      <HealthSection />
      <div className="grid gap-8 bar:grid-cols-2">
        <RunningSection />
        <BackgroundWork />
      </div>
      <FileDetails />
      <InstrumentStrip title="Resources" note="what StayArrwhile itself is using">
        {gauges(st).map((g) => (
          <Instrument key={g.label} label={g.label} value={g.value} note={g.sub} tone={g.tone} />
        ))}
      </InstrumentStrip>
      <BackupsSection tz={tz} now={now} clock24={clock24} />
      <LogsSection tz={tz} clock24={clock24} />
      {st ? <About st={st} tz={tz} clock24={clock24} /> : null}
    </Page>
  )
}

const rank = { error: 0, warn: 1, ok: 2 } as const

/** A fine check's name, as the link to its place (item 100). */
const nameCls = 'tap text-text underline decoration-line-strong underline-offset-4 hover:decoration-text'

/** "Try now" for a resting indexer: lifts the rest and tests it (field notes item 60). */
function TryNow({ id, title }: { id: number; title: string }) {
  const retry = useRetryIndexer()
  const failed = retry.data && !retry.data.ok ? retry.data.message : ''
  return (
    <>
      <Button
        variant="secondary"
        size="sm"
        busy={retry.isPending}
        aria-label={`Try now: ${title}`}
        onClick={() => retry.mutate(id)}
      >
        Try now
      </Button>
      <span role="status" title={failed || undefined} className="font-mono text-xs text-error-text">
        {failed ? '✕ still failing' : null}
      </span>
    </>
  )
}
