import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { api, unwrap, type Schemas } from '@/api/client'
import { reportURL, useStartImport, type MigrateRun } from '@/api/migrate'
import {
  Button,
  buttonClass,
  DataTable,
  Dial,
  Panel,
  SegmentedProgress,
  StatusPill,
} from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'

/** The scan: reading the old apps (GET only). */
export function Scanning({ run }: { run: MigrateRun }) {
  const { data: job } = useQuery({
    queryKey: ['job', run.jobId],
    queryFn: () => unwrap(api.GET('/system/jobs/{id}', { params: { path: { id: run.jobId ?? 0 } } })),
    enabled: !!run.jobId,
    refetchInterval: 500,
  })
  const pct = job ? Math.round(job.progress * 100) : 0
  return (
    <Panel className="flex flex-col gap-4" aria-labelledby="scan-h">
      <h2 id="scan-h" className="t-section m-0">
        Reading your apps
      </h2>
      <SegmentedProgress
        value={job?.progress ?? 0}
        segments={24}
        label="Scan progress"
        valueText={`${pct} percent`}
      />
      <p role="status" className="m-0 font-mono text-sm text-text-2">
        {job?.message || 'Starting…'}
      </p>
      <p className="m-0 text-sm leading-normal text-text-2">
        Only GET requests are sent. A large Sonarr library takes a minute: each series’ episodes are read one
        by one.
      </p>
    </Panel>
  )
}

/** The import job, working through the plan. */
export function Running({ run }: { run: MigrateRun }) {
  const p = run.progress
  const frac = p.total ? p.done / p.total : 0
  return (
    <Panel className="flex flex-wrap items-center gap-8" aria-labelledby="run-h">
      <Dial
        value={frac * 100}
        size={180}
        ticks={21}
        tone="progress"
        label="Import progress"
        valueText={`${p.done} of ${p.total} steps`}
      >
        <span className="absolute inset-x-0 bottom-[18px] text-center font-mono text-[22px] font-semibold text-teal">
          {Math.round(frac * 100)}%
        </span>
      </Dial>
      <div className="flex min-w-0 flex-[1_1_360px] flex-col gap-3">
        <span className="t-label">{run.status === 'queued' ? '◐ Queued' : '◐ Importing'}</span>
        <h2 id="run-h" className="type-display m-0 text-[32px] leading-none">
          Bringing it over
        </h2>
        <SegmentedProgress value={frac} segments={24} decorative />
        <p role="status" className="m-0 font-mono text-sm text-text-2">
          {p.step || 'Starting…'} · {p.done} of {p.total}
        </p>
        <p className="m-0 text-sm leading-normal text-text-2">
          You can leave this page; the import keeps going. If StayArrwhile restarts, it carries on where it
          stopped and never brings anything over twice. Files are linked where they sit.
        </p>
      </div>
    </Panel>
  )
}

const outcomeWord: Record<Schemas['MigrateReportItem']['outcome'], string> = {
  imported: 'Imported',
  merged: 'Merged',
  carried: 'Kept for later',
  skipped: 'Skipped',
  failed: 'Failed',
}

/** What came over, what was skipped and why. */
export function Report({ run, inSetup }: { run: MigrateRun; inSetup: boolean }) {
  const resume = useStartImport(run.id)
  const rep = run.report
  const ok = run.status === 'done'
  const attention = rep?.items.filter((i) => i.outcome === 'skipped' || i.outcome === 'failed') ?? []
  return (
    <div className="flex flex-col gap-8">
      <Panel className="flex flex-col gap-4" aria-labelledby="rep-h">
        <span className="flex flex-wrap items-center gap-3">
          <StatusPill tone={ok ? 'ok' : 'error'} symbol={ok ? '✓' : '✕'} live>
            {ok ? 'Import finished' : run.status === 'cancelled' ? 'Import cancelled' : 'Import stopped'}
          </StatusPill>
        </span>
        <h2
          id="rep-h"
          tabIndex={-1}
          className="type-display m-0 text-[clamp(36px,4vw,56px)] leading-none outline-none"
        >
          {ok ? 'Moved in' : 'Not finished'}
        </h2>
        {!ok ? (
          <div className="flex flex-col gap-3">
            <p className="m-0 text-[15px] leading-normal">
              {run.error ? `It stopped: ${run.error}` : 'It stopped before the end.'} Everything brought over
              so far is kept. Starting again carries on from there without duplicates.
            </p>
            <Button
              variant="primary"
              size="lg"
              className="self-start"
              busy={resume.isPending}
              onClick={() => resume.mutate(run.plan?.decisions ?? { conflicts: {}, roots: {} })}
            >
              Carry on importing
            </Button>
            {resume.error ? <InlineProblem error={resume.error} /> : null}
          </div>
        ) : (
          <p className="m-0 max-w-[720px] text-[15px] leading-normal">
            Your films are in the library, linked where they sit. Series, music, subtitles and requests are
            kept safe and arrive with their modules. Your old apps were only read.
          </p>
        )}
        <div className="flex flex-wrap gap-3">
          <a className={buttonClass('secondary', 'lg')} href={reportURL(run.id)} download>
            Download report (JSON)
          </a>
          {inSetup ? (
            <Link to="/setup" className={buttonClass('primary', 'lg')}>
              Back to setup
            </Link>
          ) : (
            <Link to="/films" className={buttonClass('primary', 'lg')}>
              Open Films
            </Link>
          )}
        </div>
      </Panel>

      {rep ? (
        <>
          <section aria-labelledby="tot-h" className="flex flex-col gap-3.5">
            <h2 id="tot-h" className="t-section m-0">
              What came over{' '}
              <span className="t-small font-sans font-normal">
                {rep.safety.requestsToOldApps} reads from the old apps · {rep.safety.writesToOldApps} writes ·
                0 files moved
              </span>
            </h2>
            <DataTable
              caption="Import totals"
              rows={rep.totals}
              rowKey={(t) => t.kind}
              minWidth={720}
              columns={[
                { key: 'k', header: 'What', render: (t) => <span className="font-semibold">{t.label}</span> },
                { key: 'i', header: 'Imported', numeric: true, render: (t) => t.imported },
                { key: 'm', header: 'Merged', numeric: true, render: (t) => t.merged },
                { key: 'c', header: 'Kept for later', numeric: true, render: (t) => t.carried },
                { key: 's', header: 'Skipped', numeric: true, render: (t) => t.skipped },
                {
                  key: 'f',
                  header: 'Failed',
                  numeric: true,
                  render: (t) => (t.failed ? <span className="text-error-text">{t.failed}</span> : 0),
                },
              ]}
            />
          </section>
          {rep.notes.length > 0 ? (
            <section aria-labelledby="rn-h" className="flex flex-col gap-3">
              <h2 id="rn-h" className="t-section m-0">
                Next steps
              </h2>
              <ul className="m-0 flex list-none flex-col gap-2 p-0 text-sm leading-normal">
                {rep.notes.map((n) => (
                  <li key={n}>
                    <span aria-hidden="true" className="text-brass">
                      ◆{' '}
                    </span>
                    {n}
                  </li>
                ))}
              </ul>
            </section>
          ) : null}
          {attention.length > 0 ? (
            <section aria-labelledby="sk-h" className="flex flex-col gap-3.5">
              <h2 id="sk-h" className="t-section m-0">
                Skipped and why <span className="t-small font-sans font-normal">{attention.length}</span>
              </h2>
              <DataTable
                caption="Items skipped or failed"
                rows={attention.slice(0, 200)}
                rowKey={(i) => `${i.app}-${i.kind}-${i.sourceId}`}
                minWidth={720}
                columns={[
                  { key: 'a', header: 'From', render: (i) => <span className="capitalize">{i.app}</span> },
                  {
                    key: 't',
                    header: 'Item',
                    render: (i) => <span className="font-semibold">{i.title}</span>,
                  },
                  {
                    key: 'o',
                    header: 'Outcome',
                    render: (i) => (
                      <StatusPill tone={i.outcome === 'failed' ? 'error' : 'idle'}>
                        {outcomeWord[i.outcome]}
                      </StatusPill>
                    ),
                  },
                  { key: 'r', header: 'Why', render: (i) => <span className="text-text-2">{i.reason}</span> },
                ]}
              />
            </section>
          ) : null}
        </>
      ) : null}
    </div>
  )
}
