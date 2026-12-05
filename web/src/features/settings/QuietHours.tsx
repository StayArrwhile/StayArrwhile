import { useId } from 'react'
import type { NotifySettings } from '@/api/household'
import { cx, SelectField, Switch } from '@/components/primitives'
import { SettingsGroup } from '@/components/v2'
import { formatClock } from '@/lib/format'
import { bandPieces, endOf, hhmm, inQuiet, lengthWords, quietLength, startOf, stripAt } from './quietWords'

type Quiet = NotifySettings['quiet']

/** Every half hour of the day, for the two dropdowns. */
const TIMES = Array.from({ length: 48 }, (_, i) => ({ value: String(i * 30), label: hhmm(i * 30) }))

/**
 * The noon-to-noon strip (item 101, concept A): a flat 24-hour bar from
 * 12:00 to 12:00 with the quiet band in brass and a teal line for now. The
 * picture is decorative: its words are the status line beside it.
 */
export function QuietStrip({ from, to, on, now }: { from: number; to: number; on: boolean; now: number }) {
  const pieces = on ? bandPieces(from, to) : []
  return (
    <div data-quiet-strip="" className="flex min-w-0 flex-col gap-1.5">
      <div
        role="img"
        aria-label={
          on && from !== to
            ? `Quiet from ${hhmm(from)} to ${hhmm(to)}, ${lengthWords(quietLength(from, to))}, on a day drawn from noon to noon.`
            : 'Quiet hours are off.'
        }
        className="relative h-9 overflow-hidden rounded-control border border-line bg-dial-face"
      >
        {[6, 12, 18].map((q) => (
          <span
            key={q}
            aria-hidden="true"
            className="absolute inset-y-0 w-px bg-line-strong"
            style={{ left: `${(q / 24) * 100}%` }}
          />
        ))}
        {pieces.map((p) => (
          <span
            key={p.left}
            data-quiet-band=""
            aria-hidden="true"
            className="absolute inset-y-0 bg-brass"
            style={{ left: `${p.left}%`, width: `${p.width}%` }}
          />
        ))}
        <span
          data-quiet-now=""
          aria-hidden="true"
          className="absolute -inset-y-px w-0.5 -translate-x-1/2 bg-teal"
          style={{ left: `${stripAt(now)}%` }}
        />
      </div>
      <div aria-hidden="true" className="relative h-4 font-mono text-[11px] text-text-2">
        {['12:00', '18:00', '00:00', '06:00', '12:00'].map((l, i) => (
          <span
            key={i}
            className={cx('absolute top-0', i === 0 ? 'left-0' : i === 4 ? 'right-0' : '-translate-x-1/2')}
            style={i > 0 && i < 4 ? { left: `${i * 25}%` } : undefined}
          >
            {l}
          </span>
        ))}
      </div>
    </div>
  )
}

const EXCEPTIONS: Array<[string, string]> = [
  ['fail', 'Failed / import blocked'],
  ['health', 'Health warning'],
  ['storm', 'Storm warning'],
  ['rsub', 'Request submitted'],
]

/**
 * Notifications · Quiet hours (item 101): two half-hour dropdowns, the
 * noon-to-noon strip following them live, a status line with the time
 * now, and the exceptions as "Still send at once".
 */
export function QuietHours({
  draft,
  setDraft,
  now,
  tz,
  clock24,
}: {
  draft: NotifySettings
  setDraft: (s: NotifySettings) => void
  now: number
  tz: string
  clock24: boolean
}) {
  const q = draft.quiet
  const from = startOf(q)
  const to = endOf(q)
  const nowText = formatClock(now, tz, clock24)
  const [h, m] = formatClock(now, tz, true).split(':').map(Number)
  const nowMin = (h ?? 0) * 60 + (m ?? 0)
  const same = from === to
  const holding = q.enabled && inQuiet(from, to, nowMin)
  const set = (p: Partial<Quiet>) => setDraft({ ...draft, quiet: { ...q, ...p } })
  const pick = (which: 'start' | 'end', v: string) => {
    const min = Number(v)
    set(
      which === 'start'
        ? { start: Math.floor(min / 60), startMinute: min % 60 }
        : { end: Math.floor(min / 60), endMinute: min % 60 },
    )
  }
  const exId = useId()
  const status = !q.enabled
    ? { sym: '○', cls: 'text-text-2', text: 'Quiet hours are off. Everything is sent at once.' }
    : same
      ? {
          sym: '○',
          cls: 'text-text-2',
          text: `Now ${nowText} · they start and end at the same time, so nothing is held.`,
        }
      : holding
        ? {
            sym: '◐',
            cls: 'text-teal',
            text: `Now ${nowText} · inside quiet hours. Notifications wait until ${hhmm(to)}, apart from the ones below.`,
          }
        : {
            sym: '●',
            cls: 'text-ok',
            text: `Now ${nowText} · outside quiet hours, so everything is sent at once. From ${hhmm(from)}, notifications wait until ${hhmm(to)}.`,
          }
  return (
    <SettingsGroup
      id="quiet-hours"
      title="Quiet hours"
      help="Hold notifications overnight and send them together when quiet hours end. The exceptions below are sent at once."
      status={<Switch checked={q.enabled} onCheckedChange={(v) => set({ enabled: v })} label="Quiet hours" />}
    >
      <div className="flex flex-col gap-4">
        <div className="flex flex-wrap items-end gap-4">
          <SelectField
            label="From"
            options={TIMES}
            value={String(from - (from % 30))}
            onChange={(e) => pick('start', e.target.value)}
            className="w-[120px]"
          />
          <SelectField
            label="To"
            options={TIMES}
            value={String(to - (to % 30))}
            onChange={(e) => pick('end', e.target.value)}
            className="w-[120px]"
          />
          {q.enabled && !same ? (
            <span className="t-small pb-2.5">{lengthWords(quietLength(from, to))}</span>
          ) : null}
        </div>
        <QuietStrip from={from} to={to} on={q.enabled} now={nowMin} />
        <p role="status" data-quiet-status="" className="m-0 text-[13px] leading-normal text-text-2">
          <span aria-hidden="true" className={status.cls}>
            {status.sym}{' '}
          </span>
          {status.text}
        </p>
      </div>
      <div className="flex flex-col gap-1">
        <h3 id={exId} className="m-0 text-sm font-semibold">
          Still send at once
        </h3>
        <ul aria-labelledby={exId} className="m-0 flex list-none flex-col gap-1 p-0">
          {EXCEPTIONS.map(([k, label]) => {
            const at = q.exceptions.includes(k)
            return (
              <li key={k} className="flex min-h-12 items-center justify-between gap-3">
                <span className="flex flex-col">
                  <span className="text-[15px]">{label}</span>
                  <span className="text-xs text-text-2">
                    {at || !q.enabled || same ? 'Sends at once' : `Waits until ${hhmm(to)}`}
                  </span>
                </span>
                <Switch
                  checked={at}
                  onCheckedChange={(v) =>
                    set({ exceptions: v ? [...q.exceptions, k] : q.exceptions.filter((x) => x !== k) })
                  }
                  label={`${label}: send at once in quiet hours`}
                  showText={false}
                />
              </li>
            )
          })}
        </ul>
      </div>
    </SettingsGroup>
  )
}
