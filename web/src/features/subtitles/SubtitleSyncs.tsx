import type { Schemas } from '@/api/client'
import { useCancelSubtitleSyncs } from '@/api/subtitles'
import { Button } from '@/components/primitives'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { aboutTime } from './words'

type SyncQueue = Schemas['SubtitleSyncQueue']

/**
 * Subtitle syncs on Activity (field notes item 58): they run one at a time,
 * so this says which one is running, how long each is likely to take, how
 * many are waiting, and offers Cancel all.
 */
export function SubtitleSyncs({ syncs, now }: { syncs?: SyncQueue; now: number }) {
  const cancel = useCancelSubtitleSyncs()
  if (!syncs || (!syncs.running && syncs.queuedCount === 0)) return null
  const run = syncs.running
  const left = run ? Math.max(0, run.expectedS - Math.round((now - (run.startedAt ?? now)) / 1000)) : 0
  const more = syncs.queuedCount - syncs.queued.length
  return (
    <section
      aria-labelledby="ssync-h"
      className="flex flex-col gap-3 rounded-card border border-line bg-panel p-4"
    >
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <h3 id="ssync-h" className="m-0 text-[15px] font-semibold">
          Subtitle syncs <span className="t-small font-normal">one at a time, at low priority</span>
        </h3>
        <Button
          variant="secondary"
          size="sm"
          busy={cancel.isPending}
          onClick={() => cancel.mutate()}
          aria-describedby="ssync-sum"
        >
          Cancel all
        </Button>
      </div>
      <ul className="m-0 flex list-none flex-col gap-1.5 p-0 text-sm">
        {run ? (
          <li className="flex flex-wrap items-baseline justify-between gap-x-3">
            <span>
              <span aria-hidden="true" className="text-teal">
                ◐{' '}
              </span>
              <span className="font-semibold">{run.title}</span> · {run.lang} · syncing
            </span>
            <span className="t-readout text-xs text-text-2">
              {left > 0 ? `${aboutTime(left)} left` : 'finishing'}
            </span>
          </li>
        ) : null}
        {syncs.queued.map((q) => (
          <li
            key={q.jobId ?? q.mediaFileId}
            className="flex flex-wrap items-baseline justify-between gap-x-3"
          >
            <span>
              <span aria-hidden="true" className="text-text-2">
                ○{' '}
              </span>
              {q.title || 'A subtitle'} · {q.lang} · waiting
            </span>
            <span className="t-readout text-xs text-text-2">
              {q.expectedS ? aboutTime(q.expectedS) : '—'}
            </span>
          </li>
        ))}
        {more > 0 ? <li className="t-readout text-xs text-text-2">and {more} more</li> : null}
      </ul>
      <p id="ssync-sum" className="t-small m-0">
        {syncs.queuedCount === 0
          ? 'Nothing waiting.'
          : `${syncs.queuedCount} queued · ${aboutTime(syncs.queuedExpectedS)} in all`}
      </p>
      <span role="status" className="sr-only">
        {cancel.data ? `${cancel.data.cancelled} subtitle syncs cancelled` : ''}
      </span>
      {cancel.error ? <ErrorPanel error={cancel.error} /> : null}
    </section>
  )
}
