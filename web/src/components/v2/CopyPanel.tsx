import { useEffect, useState, type ReactNode } from 'react'
import { cx, Dial, toneSymbol, toneText, type Tone } from '@/components/primitives'
import { Pill } from './Title'

export interface CopyChip {
  text: string
  /** A status in front of the words ("● English subtitles", "▲ Welsh subtitles wanted"). */
  tone?: Tone
}

export interface CopyFact {
  label: string
  value: string
  /** A string a machine wrote (a file name, a folder): the code face. */
  mono?: boolean
  /** Across the whole panel. */
  wide?: boolean
  /** Offer a Copy button for the value. */
  copy?: boolean
}

export interface CopyPanelProps {
  /** What it counts as: "Remux-2160p". */
  heading: string
  /** The verdict in words, with its symbol: "● Cutoff met". */
  verdict?: { tone: Tone; text: string }
  /** A sentence beside it: "The best this profile asks for. Nothing more to look for." */
  note?: string
  /** The one dial that stays: the score against the profile's cutoff. */
  score?: { value: number; of: number }
  chips: CopyChip[]
  facts: CopyFact[]
  /** Where the facts came from, when not from the file itself. */
  source?: { tone: Tone; text: string }
  /** Under the facts (a link to the subtitles tab, say). */
  footer?: ReactNode
  className?: string
}

/** Chips for what a file is: on the panel's own surface, never an outline. */
export function FactChips({ chips, className }: { chips: CopyChip[]; className?: string }) {
  if (chips.length === 0) return null
  return (
    <ul className={cx('m-0 flex list-none flex-wrap gap-1.5 p-0', className)}>
      {chips.map((c) => (
        <li
          key={c.text}
          className="inline-flex min-h-[26px] items-center gap-1.5 rounded-chip bg-panel-active px-[9px] py-0.5 text-[13px] font-semibold text-text"
        >
          {c.tone ? (
            <span aria-hidden="true" className={toneText[c.tone]}>
              {toneSymbol[c.tone]}
            </span>
          ) : null}
          {c.text}
        </li>
      ))}
    </ul>
  )
}

function CopyButton({ value, what }: { value: string; what: string }) {
  const [done, setDone] = useState(false)
  useEffect(() => {
    if (!done) return
    const t = window.setTimeout(() => setDone(false), 2500)
    return () => window.clearTimeout(t)
  }, [done])
  return (
    <button
      type="button"
      aria-label={`Copy the ${what.toLowerCase()}`}
      onClick={() => {
        void navigator.clipboard?.writeText(value).then(
          () => setDone(true),
          () => setDone(false),
        )
      }}
      className="inline-flex min-h-11 min-w-11 flex-none items-center justify-center gap-1.5 rounded-control border border-line-strong bg-transparent px-3 text-[13px] font-semibold text-text hover:bg-panel-active phone:min-h-10"
    >
      <span role="status">{done ? '✓ Copied' : 'Copy'}</span>
    </button>
  )
}

/**
 * "Your copy" (version 2, field notes F24): what the file is, in words.
 * The verdict first ("Cutoff met"), with the one small dial for the score;
 * then the facts as chips; then a short list. Mono only for the file name
 * and the folder. What isn't known is left out or said to be, never guessed.
 */
export function CopyPanel({
  heading,
  verdict,
  note,
  score,
  chips,
  facts,
  source,
  footer,
  className,
}: CopyPanelProps) {
  return (
    <div
      data-copy-panel=""
      className={cx('flex flex-col gap-4 rounded-card border border-line bg-panel p-4 phone:p-5', className)}
    >
      <div className="flex flex-wrap items-center gap-x-3.5 gap-y-2.5">
        {verdict ? <Pill tone={verdict.tone}>{verdict.text}</Pill> : null}
        <strong className="text-lg font-semibold leading-tight">{heading}</strong>
        {note ? (
          <span className="t-small min-w-0 basis-full phone:basis-auto phone:flex-1">{note}</span>
        ) : null}
        {score ? (
          <span className="ml-auto flex items-center gap-2.5">
            <Dial
              value={score.of > 0 ? (score.value / score.of) * 100 : 0}
              size={44}
              ticks={0}
              tone={score.value >= score.of ? 'ok' : 'progress'}
              decorative
            />
            <span className="flex flex-col">
              <span className="t-label">Score</span>
              <span className="t-readout text-text">
                {score.value}
                <span className="text-text-2"> of {score.of}</span>
              </span>
            </span>
          </span>
        ) : null}
      </div>
      {chips.length > 0 ? (
        <FactChips chips={chips} />
      ) : (
        <p className="t-small m-0">Nothing is known about this file yet beyond its name.</p>
      )}
      {source ? (
        <p className={cx('m-0 text-[13px] leading-snug', toneText[source.tone])}>
          <span aria-hidden="true">{toneSymbol[source.tone]} </span>
          {source.text}
        </p>
      ) : null}
      {facts.length > 0 ? (
        <dl className="m-0 grid grid-cols-1 gap-x-6 gap-y-4 border-t border-row-rule pt-4 phone:grid-cols-3">
          {facts.map((f) => (
            <div key={f.label} className={cx('min-w-0', f.wide && 'phone:col-span-3')}>
              <dt className="t-label">{f.label}</dt>
              <dd className="m-0 mt-1 flex items-center gap-2.5">
                <span
                  className={cx(
                    'min-w-0 [overflow-wrap:anywhere]',
                    f.mono ? 'font-mono text-[13px] leading-normal' : 'text-[15px] font-medium leading-snug',
                  )}
                >
                  {f.value}
                </span>
                {f.copy ? <CopyButton value={f.value} what={f.label} /> : null}
              </dd>
            </div>
          ))}
        </dl>
      ) : null}
      {footer}
    </div>
  )
}
