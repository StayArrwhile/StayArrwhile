import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { jobQuery, useRunSchedule } from '@/api/queries'
import type { Overview } from '@/api/series'
import { Button } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'

type Pressure = Overview['pressure']

/**
 * What is missing, one click away (field notes item 5; since v0.3.3 under
 * Home's library pressure, where the Wanted rail was): each kind opens its
 * page already filtered, and "Search all missing" runs the missing search
 * for films, series and music.
 */
export function WantedActions({ p }: { p: Pressure }) {
  const run = useRunSchedule()
  const job = useQuery(jobQuery(run.data?.id ?? 0)).data
  const busy = run.isPending || job?.status === 'running' || job?.status === 'queued'
  const link = 'tap text-sm font-semibold'
  const n = (v?: number) => (v ? <span className="t-readout text-xs text-text-2"> {v}</span> : null)
  return (
    <div className="flex flex-col items-start gap-2">
      <nav aria-label="Open what's missing" className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Link to="/films" search={{ state: 'wanted' }} className={link}>
          Films{n(p.wantedFilms)}
        </Link>
        <Link to="/series" search={{ state: 'wanted' }} className={link}>
          Series{n(p.wantedEpisodes)}
        </Link>
        <Link to="/music" search={{ missing: true }} className={link}>
          Music{n(p.wantedAlbums)}
        </Link>
      </nav>
      <Button variant="secondary" size="sm" busy={busy} onClick={() => run.mutate('missing_search')}>
        {busy ? 'Searching…' : 'Search all missing'}
      </Button>
      <span aria-live="polite" data-wanted-result className="t-small">
        {job?.status === 'done' ? <span className="text-ok">● {job.message}</span> : null}
        {job?.status === 'failed' ? <span className="text-error-text">✕ {job.message}</span> : null}
        {busy && job?.message ? <span className="text-teal">◐ {job.message}</span> : null}
      </span>
      {run.error ? <InlineProblem error={run.error} /> : null}
    </div>
  )
}
