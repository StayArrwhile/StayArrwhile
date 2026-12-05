import { useId, type ReactNode } from 'react'
import { cx, toneSymbol, toneText, type Tone } from '@/components/primitives'
import { DividedGrid } from './DividedGrid'

/**
 * The instruments in one strip (version 2, v0.3.3), in place of D2's row
 * of gauge boxes: one hairline panel, its title a sentence (the weather
 * word on Home), and a cell per instrument. Only an instrument that
 * measures against a limit keeps a dial (library pressure, disk); speed is
 * a trace; the rest are sentences. Each cell says where it is dealt with.
 */
export function InstrumentStrip({
  title,
  note,
  children,
  className,
}: {
  title: ReactNode
  note?: ReactNode
  children: ReactNode
  className?: string
}) {
  const id = useId()
  return (
    <section aria-labelledby={id} className={cx('flex min-w-0 flex-col gap-3', className)}>
      <div className="flex flex-wrap items-baseline gap-x-3.5 gap-y-1">
        <h2 id={id} className="t-section m-0">
          {title}
        </h2>
        {note ? <span className="t-small">{note}</span> : null}
      </div>
      <DividedGrid as="ul" cols={{ phone: 2, bar: 4 }}>
        {children}
      </DividedGrid>
    </section>
  )
}

/** One instrument: what it shows (a dial or a trace, optional), its reading and where to go. */
export function Instrument({
  label,
  value,
  note,
  tone,
  visual,
  more,
  children,
}: {
  label: string
  /** The reading, in mono: "4.1 TB free", "52 MB/s". */
  value: ReactNode
  /** A sentence under it. With `tone`, it carries that status's symbol. */
  note?: ReactNode
  tone?: Tone
  /** A small Dial or a Trace, decorative: the words carry the reading. */
  visual?: ReactNode
  /** The link to where it is dealt with ("Open Activity ›"). */
  more?: ReactNode
  /** A control that goes with it ("Search all missing"). */
  children?: ReactNode
}) {
  return (
    <li className="flex min-w-0 gap-4 bg-panel p-4">
      {visual ? <span className="flex-none self-center">{visual}</span> : null}
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="t-label">{label}</span>
        <span className="t-readout text-[20px] font-semibold leading-tight text-text">{value}</span>
        {note ? (
          <span className={cx('t-small', tone && toneText[tone])}>
            {tone ? <span aria-hidden="true">{toneSymbol[tone]} </span> : null}
            {note}
          </span>
        ) : null}
        {children ? <div className="flex flex-wrap items-center gap-2 pt-1">{children}</div> : null}
        {more ? <span className="pt-0.5 text-sm font-semibold">{more}</span> : null}
      </div>
    </li>
  )
}

/**
 * A speed trace: the last half hour as a line, the newest on the right.
 * Still and decorative (the reading is printed beside it), so reduced
 * motion has nothing to stop.
 */
export function Trace({
  samples,
  width = 96,
  height = 40,
}: {
  samples: number[]
  width?: number
  height?: number
}) {
  const max = Math.max(1, ...samples)
  const pts =
    samples.length > 1
      ? samples
          .map(
            (v, i) =>
              `${((i / (samples.length - 1)) * width).toFixed(1)},${(height - 2 - (v / max) * (height - 4)).toFixed(1)}`,
          )
          .join(' ')
      : `0,${height - 2} ${width},${height - 2}`
  return (
    <svg
      aria-hidden="true"
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      className="block overflow-visible"
    >
      <line x1="0" y1={height - 1} x2={width} y2={height - 1} stroke="var(--line-strong)" strokeWidth="1" />
      <polyline points={pts} fill="none" stroke="var(--teal)" strokeWidth="2" strokeLinejoin="round" />
    </svg>
  )
}

/**
 * Something that waits on a person (version 2, v0.3.3): what happened in
 * one line, why in a sentence, and the fix in place, as buttons. Warn or
 * error ground, with the status's symbol beside the title.
 */
export function NeedsYouCard({
  tone = 'warn',
  title,
  subject,
  detail,
  image,
  square,
  actions,
  children,
  className,
}: {
  tone?: 'warn' | 'error'
  /** What happened: "The tracks don't clearly match". */
  title: string
  /** Which title it is about (a link, or words). */
  subject?: ReactNode
  detail?: ReactNode
  image?: string
  square?: boolean
  /** The fix first, then the other choices. */
  actions?: ReactNode
  children?: ReactNode
  className?: string
}) {
  const id = useId()
  return (
    <article
      aria-labelledby={id}
      data-needs-you
      className={cx(
        'flex min-w-0 gap-3 rounded-card border p-4',
        tone === 'error' ? 'border-error-edge' : 'border-warn-edge',
        className,
      )}
      style={{
        background: `color-mix(in srgb, var(--${tone === 'error' ? 'error' : 'warn'}) 7%, var(--panel))`,
      }}
    >
      {image !== undefined ? (
        <span
          aria-hidden="true"
          className={cx(
            'block w-14 flex-none self-start overflow-hidden rounded-[6px] bg-panel-active',
            square ? 'aspect-square' : 'aspect-[2/3]',
          )}
        >
          {image ? (
            <img src={image} alt="" loading="lazy" className="block h-full w-full object-cover" />
          ) : null}
        </span>
      ) : null}
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <h3 id={id} className={cx('m-0 text-[15px] font-semibold leading-snug', toneText[tone])}>
          <span aria-hidden="true">{toneSymbol[tone]} </span>
          {title}
        </h3>
        {subject ? (
          <span className="text-[15px] font-semibold [overflow-wrap:anywhere]">{subject}</span>
        ) : null}
        {detail ? <p className="t-small m-0 [overflow-wrap:anywhere]">{detail}</p> : null}
        {children}
        {actions ? <div className="flex flex-wrap gap-2 pt-1">{actions}</div> : null}
      </div>
    </article>
  )
}

/**
 * A request waiting for a yes (version 2, v0.3.3): the poster, who asked
 * and when, their allowance and the profile it would use, in words, then
 * Approve | ▾ and Decline. No fields on the card: "Approve with…" (the
 * Add dialog) holds the profile, the folder and a note.
 */
export function RequestCard({
  title,
  facts,
  who,
  image,
  actions,
  status,
  className,
}: {
  title: ReactNode
  /** "Film · 2024". */
  facts?: string
  /** "Asked by Sam · 2 h ago". */
  who: ReactNode
  image?: string
  /** "2 of 5 this week · Best Quality". */
  status?: ReactNode
  actions?: ReactNode
  className?: string
}) {
  const id = useId()
  return (
    <article
      aria-labelledby={id}
      data-request-card
      className={cx('flex min-w-0 gap-3 rounded-card border border-line-strong bg-panel p-4', className)}
    >
      <span
        aria-hidden="true"
        className="block aspect-[2/3] w-16 flex-none self-start overflow-hidden rounded-[6px] bg-panel-active phone:w-20"
      >
        {image ? (
          <img src={image} alt="" loading="lazy" className="block h-full w-full object-cover" />
        ) : null}
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <h3 id={id} className="m-0 text-[17px] font-semibold leading-snug [overflow-wrap:anywhere]">
          <span className="sr-only">Request for </span>
          {title}
        </h3>
        {facts ? <span className="t-small">{facts}</span> : null}
        <span className="text-sm text-text">{who}</span>
        {status ? <span className="t-small">{status}</span> : null}
        {actions ? <div className="flex flex-wrap items-center gap-2 pt-1.5">{actions}</div> : null}
      </div>
    </article>
  )
}
