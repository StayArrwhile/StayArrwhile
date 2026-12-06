import { useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { jobQuery } from '@/api/queries'
import {
  useAddAllFound,
  useStopAddAll,
  type FoundAddAll,
  type FoundItem,
  type FoundMonitor,
} from '@/api/found'
import { Button } from '@/components/primitives'
import { SelectBox, Sheet } from '@/components/v2'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { addAllWords, foundMonitorChoices } from './foundWords'

/**
 * A section's "Add all sure matches": every row whose match is sure, added
 * as one background job, one title at a time, each as its own Add would.
 * The confirm says how many it adds and how many it leaves; the line under
 * it follows the job ("◐ Adding 37 of 98 · AC/DC"), Stop stops it once the
 * title in hand is added, and it ends with a summary.
 */
export function AddAllBar({
  kind,
  rows,
  running,
}: {
  kind: FoundItem['kind']
  rows: FoundItem[]
  running?: FoundAddAll
}) {
  const start = useAddAllFound()
  const stop = useStopAddAll()
  const [asking, setAsking] = useState(false)
  const [stopping, setStopping] = useState(false)
  const jobId = start.data?.job.id ?? running?.job.id ?? 0
  const live = useQuery(jobQuery(jobId)).data
  const job = live ?? start.data?.job ?? running?.job
  const busy = job?.status === 'queued' || job?.status === 'running'
  const take = rows.filter((r) => r.addAll).length
  const words = addAllWords(kind, take, rows.length - take)
  if (!busy && take === 0 && !job) return null
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2.5">
        {busy ? (
          <Button
            variant="secondary"
            size="sm"
            busy={stop.isPending}
            disabled={stopping}
            onClick={() => {
              setStopping(true)
              stop.mutate(jobId, { onError: () => setStopping(false) })
            }}
          >
            {stopping ? 'Stopping after this one…' : 'Stop'}
          </Button>
        ) : take > 0 ? (
          <Button variant="secondary" size="sm" onClick={() => setAsking(true)}>
            {words.button}
          </Button>
        ) : null}
        <span role="status" aria-live="polite" className="t-small">
          {busy ? (
            <span className="text-teal">◐ {job?.message || 'Waiting to start…'}</span>
          ) : job?.status === 'done' ? (
            <span className="text-ok">● {job.message}</span>
          ) : job?.status === 'failed' ? (
            <span className="text-error-text">✕ {job.message}</span>
          ) : job?.status === 'cancelled' ? (
            <span>○ Stopped; the rest stay listed</span>
          ) : null}
        </span>
      </div>
      <InlineProblem error={start.error ?? stop.error} />
      {asking ? (
        <AddAllConfirm
          kind={kind}
          words={words}
          busy={start.isPending}
          onClose={() => setAsking(false)}
          onGo={(monitor) =>
            start.mutate(
              { kind, monitor },
              {
                onSuccess: () => {
                  setStopping(false)
                  setAsking(false)
                },
              },
            )
          }
        />
      ) : null}
    </div>
  )
}

function AddAllConfirm({
  kind,
  words,
  busy,
  onClose,
  onGo,
}: {
  kind: FoundItem['kind']
  words: ReturnType<typeof addAllWords>
  busy: boolean
  onClose: () => void
  onGo: (monitor?: FoundMonitor) => void
}) {
  const [monitor, setMonitor] = useState<FoundMonitor>('existing')
  const cancel = useRef<HTMLButtonElement>(null)
  const music = kind === 'music'
  return (
    <Sheet
      open
      onOpenChange={(o) => !o && onClose()}
      title={words.title}
      from="center"
      narrow
      initialFocus={cancel}
      footer={
        <div className="flex flex-wrap justify-end gap-2.5">
          <Button ref={cancel} variant="secondary" onClick={onClose}>
            Not now
          </Button>
          <Button variant="primary" busy={busy} onClick={() => onGo(music ? monitor : undefined)}>
            {words.go}
          </Button>
        </div>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="t-body m-0">{words.body}</p>
        {music ? (
          <SelectBox
            label="Follow"
            help="Which of each artist's albums StayArrwhile looks for."
            value={monitor}
            onChange={(e) => setMonitor(e.target.value as FoundMonitor)}
            options={foundMonitorChoices}
          />
        ) : null}
      </div>
    </Sheet>
  )
}
