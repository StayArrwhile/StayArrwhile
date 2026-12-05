import { useQuery } from '@tanstack/react-query'
import { fileFactsQuery, usePauseFileFacts, useResumeFileFacts } from '@/api/system'
import { Button, cx, SegmentedProgress } from '@/components/primitives'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { fileDetailsWords } from './words'

const toneClass = {
  ok: 'text-ok',
  progress: 'text-teal',
  idle: 'text-text-2',
  warn: 'text-warn',
} as const

/**
 * "Read file details" on System (v0.3.2): the job that reads what each film
 * and episode file is, a few files a minute and never changing one, with
 * how far it has got and Pause / Resume. The pause is kept by the server,
 * across restarts.
 */
export function FileDetails() {
  const q = useQuery(fileFactsQuery)
  const pause = usePauseFileFacts()
  const resume = useResumeFileFacts()
  const st = q.data
  if (!st && !q.error) return null
  const w = st ? fileDetailsWords(st) : null
  const busy = pause.isPending || resume.isPending
  const error = pause.error ?? resume.error
  return (
    <section aria-labelledby="facts-h" className="flex flex-col gap-3">
      <h2 id="facts-h" className="t-section m-0">
        File details
      </h2>
      {q.error ? <ErrorPanel error={q.error} onRetry={() => void q.refetch()} /> : null}
      {st && w ? (
        <div className="flex flex-col gap-2.5 rounded-md border border-line bg-panel px-4 py-3.5">
          <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2.5">
            <span className="flex min-w-0 flex-col gap-1">
              {/* Only the state is announced when it changes, not every file's count. */}
              <span role="status" className={cx('text-sm font-semibold', toneClass[w.tone])}>
                <span aria-hidden="true">{w.symbol} </span>
                {w.word}
              </span>
              <span className="break-words text-[15px] font-semibold">{st.message}</span>
            </span>
            {st.state === 'unavailable' && !st.paused ? null : (
              <Button
                variant={st.paused ? 'primary' : 'secondary'}
                size="md"
                aria-label={st.paused ? 'Resume reading file details' : 'Pause reading file details'}
                aria-disabled={busy || undefined}
                onClick={() => {
                  if (busy) return
                  pause.reset()
                  resume.reset()
                  if (st.paused) resume.mutate()
                  else pause.mutate()
                }}
              >
                {st.paused ? 'Resume' : 'Pause'}
              </Button>
            )}
          </div>
          <SegmentedProgress
            value={w.progress}
            segments={20}
            height={6}
            gap={2}
            label="File details read"
            valueText={`${st.read} of ${st.total} files read${st.failed > 0 ? `, ${st.failed} could not be read` : ''}`}
          />
          <span className="max-w-[760px] text-[13px] text-text-2">{w.help}</span>
          {error ? <ErrorPanel error={error} /> : null}
        </div>
      ) : null}
    </section>
  )
}
