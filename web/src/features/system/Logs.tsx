import { useQuery } from '@tanstack/react-query'
import { useVirtualizer } from '@tanstack/react-virtual'
import { useDeferredValue, useRef, useState } from 'react'
import { logsDownloadUrl, logsQuery, type LogEntry } from '@/api/system'
import { buttonClass, cx } from '@/components/primitives'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { safeZone } from '@/lib/format'

type Level = '' | 'info' | 'warn' | 'error'

const levels: Array<{ label: string; value: Level }> = [
  { label: 'All', value: '' },
  { label: 'Info', value: 'info' },
  { label: 'Warnings', value: 'warn' },
  { label: 'Errors', value: 'error' },
]

// Level words with symbols, so a level never relies on colour alone.
const levelStyle: Record<string, { word: string; cls: string }> = {
  DEBUG: { word: 'DEBUG', cls: 'text-muted' },
  INFO: { word: 'INFO', cls: 'text-teal' },
  WARN: { word: '▲ WARN', cls: 'text-warn' },
  ERROR: { word: '✕ ERROR', cls: 'text-error-text' },
}

const ROW_H = 26

function attrsText(e: LogEntry): string {
  if (!e.attrs) return ''
  return Object.entries(e.attrs)
    .filter(([k]) => k !== 'job' && k !== 'attempt')
    .map(([k, v]) => `${k}=${v}`)
    .join(' ')
}

/** Logs (D2System): level filter, search, download, newest first. */
export function LogsSection({ tz, clock24 }: { tz: string; clock24: boolean }) {
  const [level, setLevel] = useState<Level>('')
  const [q, setQ] = useState('')
  const dq = useDeferredValue(q.trim())
  const logs = useQuery(logsQuery(level, dq))
  const scroller = useRef<HTMLDivElement>(null)
  const entries = logs.data?.entries ?? []
  // eslint-disable-next-line react-hooks/incompatible-library -- read only during this render (TanStack Virtual)
  const v = useVirtualizer({
    count: entries.length,
    getScrollElement: () => scroller.current,
    estimateSize: () => ROW_H,
    overscan: 20,
  })
  const fmt = new Intl.DateTimeFormat('en-GB', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: !clock24,
    timeZone: safeZone(tz),
  })
  const page = logs.data
  const counts = page?.counts ?? {}
  const kept = Object.values(counts).reduce((a, b) => a + b, 0)
  return (
    <section aria-labelledby="logs-h" className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 id="logs-h" className="t-section m-0">
          Logs{' '}
          <span className="t-small font-sans font-normal">
            {page
              ? `${page.matched.toLocaleString('en-GB')} shown · recording ${page.level} and above · last ${kept.toLocaleString('en-GB')} of ${page.capacity.toLocaleString('en-GB')} lines kept`
              : ''}
          </span>
        </h2>
        <div className="flex flex-wrap items-center gap-2">
          <div
            role="group"
            aria-label="Filter by level"
            className="flex gap-px overflow-hidden rounded-md border border-line bg-line"
          >
            {levels.map((l) => {
              const on = l.value === level
              const n = l.value ? (counts[l.value] ?? 0) : kept
              return (
                <button
                  key={l.label}
                  type="button"
                  aria-pressed={on}
                  onClick={() => setLevel(l.value)}
                  className={cx(
                    'min-h-11 phone:min-h-10 border-0 px-3.5 text-[13px]',
                    on
                      ? 'bg-panel-active font-bold text-text shadow-[inset_0_-2px_0_var(--brass)]'
                      : 'bg-panel font-medium text-text-2',
                  )}
                >
                  {l.label}
                  <span className="sr-only"> ({n} lines)</span>
                </button>
              )
            })}
          </div>
          <label htmlFor="logq" className="sr-only">
            Search logs
          </label>
          <input
            id="logq"
            type="search"
            placeholder="Search logs"
            value={q}
            onChange={(e) => setQ(e.target.value)}
            className="h-11 phone:h-10 w-[220px] rounded-md border border-line-strong bg-dial-face px-3 font-mono text-[13px] text-text placeholder:text-muted"
          />
          <a href={logsDownloadUrl()} download className={buttonClass('quiet', 'sm')}>
            Download logs
          </a>
        </div>
      </div>
      {logs.error ? <ErrorPanel error={logs.error} onRetry={() => void logs.refetch()} /> : null}
      <div
        ref={scroller}
        role="region"
        aria-label="Log lines, newest first (scrolls)"
        tabIndex={0}
        aria-busy={logs.isPending || undefined}
        className="relative max-h-[460px] min-h-[120px] overflow-auto rounded-md border border-line bg-dial-face py-3 font-mono text-xs leading-normal"
      >
        {logs.isPending ? (
          <p className="m-0 px-4 text-text-2">Reading the log…</p>
        ) : entries.length === 0 ? (
          <p className="m-0 px-4 text-text-2">
            {dq || level
              ? 'No log lines match. Clear the search or pick All.'
              : 'Nothing logged yet since this start.'}
          </p>
        ) : (
          <ol className="relative m-0 list-none p-0" style={{ height: v.getTotalSize() }}>
            {v.getVirtualItems().map((row) => {
              const e = entries[row.index]!
              const ls = levelStyle[e.level] ?? { word: e.level, cls: 'text-text-2' }
              const extra = attrsText(e)
              return (
                <li
                  key={e.seq}
                  className="absolute inset-x-0 flex gap-3.5 whitespace-nowrap px-4"
                  style={{ top: row.start, height: ROW_H, lineHeight: `${ROW_H}px` }}
                >
                  <span className="text-muted">{fmt.format(Date.parse(e.time))}</span>
                  <span className={cx('min-w-[72px] font-semibold', ls.cls)}>{ls.word}</span>
                  <span className="min-w-[92px] text-text-2">{e.source ?? ''}</span>
                  <span className="text-text">
                    {e.message}
                    {extra ? <span className="text-text-2"> · {extra}</span> : null}
                  </span>
                </li>
              )
            })}
          </ol>
        )}
      </div>
    </section>
  )
}
