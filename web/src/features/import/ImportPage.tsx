import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { setupStatusQuery } from '@/api/queries'
import { latestMigrateQuery, useScan, type MigratePlan, type MigrateRun } from '@/api/migrate'
import { buttonClass, Logo, Wordmark } from '@/components/primitives'
import { formatStamp } from '@/lib/format'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { Review } from './Review'
import { Report, Running, Scanning } from './RunViews'
import { SourcesForm } from './SourcesForm'

/** Import review (D2Import): sources → scan → dry run → import → report. */
export function ImportPage() {
  const { data: run, isPending, error, refetch } = useQuery(latestMigrateQuery)
  const { data: setup } = useQuery(setupStatusQuery)
  const scan = useScan()
  // The run whose sources are being changed. A scan started from the form
  // makes a new run, so the page moves on to it (137 W1-7).
  const [editingRun, setEditingRun] = useState<number | null>(null)
  const [now, setNow] = useState(() => Date.now())
  const inSetup = !setup?.completed

  useEffect(() => {
    document.title = 'Import review · StayArrwhile'
    const id = window.setInterval(() => setNow(Date.now()), 15_000)
    return () => window.clearInterval(id)
  }, [])

  const status = run?.status
  const editing = editingRun !== null && editingRun === run?.id
  const hasPlan = (r?: MigrateRun | null): r is MigrateRun & { plan: MigratePlan } => !!r?.plan
  const answered = run?.plan?.apps.filter((a) => a.status === 'connected').length ?? 0
  const configured = run?.plan?.apps.filter((a) => a.status !== 'skipped').length ?? 0
  const scanSecs = run && run.scannedAt ? Math.max(0, Math.round((run.scannedAt - run.startedAt) / 1000)) : 0

  let body
  if (isPending) {
    body = <p className="m-0 px-4 py-10 font-mono text-sm text-text-2 wide:px-8">◐ Loading the import…</p>
  } else if (error) {
    body = (
      <div className="px-4 py-8 wide:px-8">
        <ErrorPanel error={error} onRetry={() => void refetch()} />
      </div>
    )
  } else if (!run || editing || (status === 'failed' && !run.plan)) {
    body = (
      <Intro>
        <SourcesForm
          scanError={status === 'failed' && !run?.plan ? run?.error : undefined}
          onCancel={hasPlan(run) && status === 'planned' ? () => setEditingRun(null) : undefined}
        />
      </Intro>
    )
  } else if (status === 'scanning') {
    body = (
      <Intro>
        <Scanning run={run} />
      </Intro>
    )
  } else if (status === 'planned' && hasPlan(run)) {
    body = (
      <Review
        key={run.id}
        run={run}
        onChangeSources={() => setEditingRun(run.id)}
        onRescan={() => scan.mutate()}
        rescanning={scan.isPending}
      />
    )
  } else if (status === 'queued' || status === 'running') {
    body = (
      <div className="px-4 py-8 wide:px-8">
        <Running run={run} />
      </div>
    )
  } else {
    body = (
      <div className="flex flex-col gap-6 px-4 py-8 wide:px-8">
        <Report run={run} inSetup={inSetup} />
        <button
          type="button"
          onClick={() => setEditingRun(run.id)}
          className={buttonClass('quiet', 'md', 'self-start')}
        >
          Scan again
        </button>
      </div>
    )
  }

  return (
    <div className="flex min-h-screen flex-col bg-bg text-text">
      <header className="flex flex-wrap items-center gap-x-5 gap-y-3 border-b border-line bg-sidebar px-4 py-3.5 wide:px-8">
        <Link
          to={inSetup ? '/setup' : '/'}
          aria-label={inSetup ? 'StayArrwhile setup' : 'StayArrwhile overview'}
          className="flex min-h-11 phone:min-h-10 items-center gap-2.5 text-text no-underline"
        >
          <Logo />
          <Wordmark />
        </Link>
        <nav
          aria-label="Breadcrumb"
          className="flex flex-wrap items-center gap-2 text-sm font-semibold text-muted"
        >
          {inSetup ? (
            <>
              <Link to="/setup" className="flex min-h-11 phone:min-h-10 items-center no-underline">
                Setup
              </Link>
              <span aria-hidden="true">/</span>
              <span>Step 4</span>
            </>
          ) : (
            <Link
              to="/"
              className="flex min-h-11 min-w-11 phone:min-h-10 phone:min-w-0 items-center no-underline"
            >
              Home
            </Link>
          )}
          <span aria-hidden="true">/</span>
          <span aria-current="page" className="text-text">
            Import review
          </span>
        </nav>
        <div className="flex-1" />
        <span className="font-mono text-xs text-text-2">
          {formatStamp(now, Intl.DateTimeFormat().resolvedOptions().timeZone)}
          {run?.plan && run.scannedAt ? (
            <span className="text-teal">
              {' '}
              · SCAN {String(Math.floor(scanSecs / 60)).padStart(2, '0')}:
              {String(scanSecs % 60).padStart(2, '0')} · {answered} OF {configured} ANSWERED
            </span>
          ) : null}
        </span>
        <Link to={inSetup ? '/setup' : '/'} className={buttonClass('secondary', 'md')}>
          Import later
        </Link>
      </header>
      <main className="flex min-w-0 flex-1 flex-col">{body}</main>
    </div>
  )
}

function Intro({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-6 px-4 py-10 wide:px-8">
      <div className="flex max-w-[760px] flex-col gap-3">
        <span className="text-sm font-semibold text-teal">Read-only · step 1 of 2</span>
        <h1 className="type-display m-0 text-[clamp(40px,5vw,72px)] leading-[0.94]">Bring your library</h1>
        <p className="m-0 text-[17px] leading-normal">
          StayArrwhile reads your Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr, then shows a dry run.
          Nothing is written until you press “Start import”, and nothing is ever written to the old apps.
        </p>
      </div>
      {children}
    </div>
  )
}
