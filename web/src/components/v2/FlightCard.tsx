import type { ReactNode } from 'react'
import { cx, toneVar } from '@/components/primitives'
import { flightName, flightWords, type Flight, type WordsContext } from './flight'
import { Pill } from './Title'

export type FlightSize = 'compact' | 'full' | 'row'

export interface FlightCardProps {
  flight: Flight
  size?: FlightSize
  /** The poster (or an album's cover) as a URL; none draws a quiet block. */
  image?: string
  /** The time zone and clock the words use. */
  ctx: WordsContext
  /** Draws the title as a link to the title's page (a router link). */
  renderLink?: (props: { className: string; children: ReactNode }) => ReactNode
  /** Controls at the card's end: Pause, Remove, a fix. */
  actions?: ReactNode
  /** Under the facts: Steps for a request, a note. */
  children?: ReactNode
  className?: string
}

const posterW: Record<FlightSize, string> = {
  compact: 'w-14',
  full: 'w-14 phone:w-[72px]',
  row: 'w-8',
}

/**
 * One title in flight (version 2, v0.3.3): the same card wherever a
 * download, an import or a request is shown, so it looks and reads the
 * same on Home, the status tray, Activity, Requests and the title's page.
 * Its words come from flightWords alone.
 *
 * - `compact`: the poster, the title, the harbour pill, a progress line and
 *   one line of what is happening (Home's board, the tray, Requests).
 * - `full`: adds what is done of the size, the speed and the time left, the
 *   client, the indexer and the score, and the release's name under it
 *   (Activity; owners and admins only, since only they get those facts).
 * - `row`: one line, for a title's page and lists.
 */
export function FlightCard({
  flight: f,
  size = 'compact',
  image,
  ctx,
  renderLink,
  actions,
  children,
  className,
}: FlightCardProps) {
  const w = flightWords(f, ctx)
  const square = f.kind === 'album'
  const live = f.state === 'inflight' || f.state === 'taxiing'
  const title = (
    <>
      <span className="[overflow-wrap:anywhere]">{f.title}</span>
      {f.label && f.kind !== 'album' ? <span className="font-normal text-text-2"> · {f.label}</span> : null}
    </>
  )
  const titleClass =
    'tap min-w-0 text-[15px] font-semibold leading-snug text-text no-underline hover:underline hover:text-text'
  const name =
    renderLink && f.href ? (
      renderLink({ className: titleClass, children: title })
    ) : (
      <span className={titleClass.replace('tap ', '')}>{title}</span>
    )
  const bar =
    w.progress !== undefined ? (
      <span
        role="progressbar"
        aria-label={`${flightName(f)}: ${w.word.toLowerCase()}`}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(w.progress * 100)}
        aria-valuetext={w.pill}
        className="block h-1 w-full overflow-hidden rounded-full bg-line-strong"
      >
        <span
          className="block h-full rounded-full"
          style={{ width: `${Math.round(w.progress * 100)}%`, background: toneVar[w.tone] }}
        />
      </span>
    ) : null

  if (size === 'row') {
    return (
      <div
        data-flight={f.state}
        className={cx('flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1', className)}
      >
        {w.event ? null : (
          <Pill tone={w.tone} symbol={w.symbol} live={live}>
            {w.pill}
          </Pill>
        )}
        <span className="t-small min-w-0 flex-1 [overflow-wrap:anywhere]">{w.line}</span>
        {bar ? <span className="basis-full">{bar}</span> : null}
        {children}
        {actions}
      </div>
    )
  }

  const facts: Array<[string, string]> =
    size === 'full'
      ? (
          [
            ['Speed', f.speedBps ? `${(f.speedBps / 1e6).toFixed(1)} MB/s` : ''],
            ['Client', f.client ?? ''],
            ['Indexer', f.indexer ?? ''],
            ['Score', f.score !== undefined && f.queueId !== undefined ? String(f.score) : ''],
            ['Quality', f.quality ?? ''],
          ] as Array<[string, string]>
        ).filter(([, v]) => v !== '')
      : []

  return (
    <article
      data-flight={f.state}
      aria-label={flightName(f)}
      className={cx(
        'flex min-w-0 gap-3 rounded-card border bg-panel p-3',
        f.state === 'delayed' ? 'border-warn-edge' : f.state === 'lost' ? 'border-error-edge' : 'border-line',
        size === 'full' && 'phone:gap-4 phone:p-4',
        className,
      )}
    >
      <span
        aria-hidden="true"
        className={cx(
          'block flex-none self-start overflow-hidden rounded-[6px] bg-panel-active',
          posterW[size],
          square ? 'aspect-square' : 'aspect-[2/3]',
        )}
      >
        {image ? (
          <img src={image} alt="" loading="lazy" className="block h-full w-full object-cover" />
        ) : null}
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <div className="flex min-w-0 flex-wrap items-start justify-between gap-x-3 gap-y-1">
          {name}
          {w.event ? null : (
            <Pill tone={w.tone} symbol={w.symbol} live={live}>
              {w.pill}
            </Pill>
          )}
        </div>
        {f.kind === 'album' && f.label ? <span className="t-small">{f.label}</span> : null}
        {bar}
        <span className="t-small [overflow-wrap:anywhere]">{w.line}</span>
        {facts.length ? (
          <dl className="m-0 flex flex-wrap gap-x-5 gap-y-1 text-[13px]">
            {facts.map(([k, v]) => (
              <div key={k} className="flex gap-1.5">
                <dt className="text-text-2">{k}</dt>
                <dd className="t-readout m-0 text-text">{v}</dd>
              </div>
            ))}
          </dl>
        ) : null}
        {size === 'full' && f.release ? (
          <span className="t-readout break-all text-xs text-text-2">{f.release}</span>
        ) : null}
        {f.forName ? <span className="t-small">For {f.forName}</span> : null}
        {children}
        {actions ? <div className="flex flex-wrap gap-2 pt-1">{actions}</div> : null}
      </div>
    </article>
  )
}
