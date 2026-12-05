import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import type { Schemas } from '@/api/client'
import { keys, useRunSchedule } from '@/api/queries'
import { Button, DataTable, SegmentedProgress, Stepper } from '@/components/primitives'
import { formatClock, formatInterval, formatWhen } from '@/lib/format'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { SettingsGroup } from '@/components/v2'

type Schedule = Schemas['Schedule']

export interface SchedulerTableProps {
  schedules?: Schedule[]
  loading: boolean
  error: unknown
  onRetry: () => void
  /** Pending (unsaved) intervals by kind. */
  intervals: Record<string, number>
  onInterval: (kind: string, intervalS: number) => void
  now: number
  timeZone: string
  clock24: boolean
}

/** Scheduler table: interval steppers, last/next run, Run now with live progress over SSE. */
export function SchedulerTable({
  schedules,
  loading,
  error,
  onRetry,
  intervals,
  onInterval,
  now,
  timeZone,
  clock24,
}: SchedulerTableProps) {
  const runNow = useRunSchedule()
  return (
    <SettingsGroup
      id="scheduler"
      title="Scheduler"
      help={
        <>
          How often each job runs ({schedules?.length ?? 0} jobs, times in {timeZone}), and Run now.{' '}
          <Link to="/system" className="underline underline-offset-2">
            Job history is in System
          </Link>
          .
        </>
      }
    >
      {error ? (
        <ErrorPanel error={error} onRetry={onRetry} />
      ) : (
        <DataTable<Schedule>
          caption="Scheduled jobs"
          loading={loading}
          rows={schedules ?? []}
          rowKey={(r) => r.kind}
          columns={[
            {
              key: 'job',
              header: 'Job',
              render: (r) => (
                <span className="flex flex-col gap-0.5">
                  <span className="font-semibold">{r.label}</span>
                  <span className="text-xs text-text-2">{r.help}</span>
                </span>
              ),
            },
            {
              key: 'every',
              header: 'Every',
              render: (r) =>
                r.manual ? (
                  <span className="t-small">when asked</span>
                ) : (
                  <Stepper
                    options={r.optionsS}
                    value={intervals[r.kind] ?? r.intervalS}
                    format={formatInterval}
                    onChange={(v) => onInterval(r.kind, v)}
                    label={`${r.label} interval`}
                    decreaseLabel={`Run ${r.label} more often`}
                    increaseLabel={`Run ${r.label} less often`}
                  />
                ),
            },
            {
              key: 'last',
              header: 'Last run',
              render: (r) => <LastRun schedule={r} timeZone={timeZone} clock24={clock24} />,
            },
            {
              key: 'next',
              header: 'Next run',
              className: 'font-mono text-xs',
              render: (r) =>
                r.manual ? (
                  <span className="text-text-2">—</span>
                ) : intervals[r.kind] !== undefined ? (
                  <span className="text-brass">after saving</span>
                ) : (
                  formatWhen(r.nextRun, now, timeZone, clock24)
                ),
            },
            {
              key: 'run',
              header: 'Run now',
              srHeader: true,
              align: 'right',
              render: (r) => (
                <Button
                  variant="quiet"
                  size="sm"
                  busy={runNow.isPending && runNow.variables === r.kind}
                  onClick={() => runNow.mutate(r.kind)}
                >
                  Run now<span className="sr-only">: {r.label}</span>
                </Button>
              ),
            },
          ]}
        />
      )}
    </SettingsGroup>
  )
}

/** Last run: live progress while the job runs (fed by SSE), then its result. */
function LastRun({
  schedule: r,
  timeZone,
  clock24,
}: {
  schedule: Schedule
  timeZone: string
  clock24: boolean
}) {
  const { data: job } = useQuery({
    queryKey: keys.job(r.lastJobId),
    queryFn: () => null as Schemas['Job'] | null,
    enabled: false,
    staleTime: Infinity,
  })
  const live = job && job.id === r.lastJobId ? job : null
  if (live && (live.status === 'running' || live.status === 'queued')) {
    return (
      <span className="flex min-w-[180px] flex-col gap-1.5">
        <SegmentedProgress
          value={live.progress}
          segments={12}
          height={6}
          label={`${r.label} progress`}
          valueText={`${Math.round(live.progress * 100)} percent${live.message ? `, ${live.message}` : ''}`}
        />
        <span className="t-small text-teal" aria-live="polite">
          <span aria-hidden="true">◐ </span>
          {live.status === 'queued' ? 'Queued' : live.message || 'Running'}
        </span>
      </span>
    )
  }
  const status = live?.status ?? r.lastStatus
  const message = live?.message ?? r.lastMessage
  const at = live?.finishedAt || r.lastFinishedAt || r.lastRun
  if (!at) return <span className="t-small">○ Not run yet</span>
  const failed = status === 'failed'
  return (
    <span className={`t-small ${failed ? 'text-warn' : ''}`}>
      {failed ? <span aria-hidden="true">▲ </span> : null}
      {formatClock(at, timeZone, clock24)}
      {message ? ` · ${message}` : ''}
    </span>
  )
}
