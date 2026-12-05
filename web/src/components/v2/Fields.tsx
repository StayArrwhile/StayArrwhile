import { useId, type InputHTMLAttributes, type ReactNode } from 'react'
import { cx } from '@/components/primitives'

/**
 * A labelled text field (version 2, v0.3.3): its label in sentence case
 * above it, as SelectBox's, a line of help under it, and a problem in
 * words with ✕. `mono` for what a machine reads (an address, a key).
 * `hideLabel` keeps the label for screen readers only, when the line
 * above already says it (a radio's "Another address").
 */
export function TextBox({
  label,
  help,
  error,
  mono,
  hideLabel,
  id,
  className,
  ...rest
}: Omit<InputHTMLAttributes<HTMLInputElement>, 'id'> & {
  label: string
  help?: ReactNode
  error?: string
  mono?: boolean
  hideLabel?: boolean
  id?: string
}) {
  const auto = useId()
  const fid = id ?? auto
  const described = [error ? `${fid}-error` : null, help ? `${fid}-help` : null].filter(Boolean).join(' ')
  return (
    <div className={cx('flex min-w-0 flex-col gap-1.5', className)}>
      <label
        htmlFor={fid}
        className={cx('text-[13.5px] font-semibold leading-snug text-text', hideLabel && 'sr-only')}
      >
        {label}
      </label>
      <input
        id={fid}
        aria-invalid={error ? true : undefined}
        aria-describedby={described || undefined}
        className={cx(
          'h-11 w-full min-w-0 rounded-control border bg-panel px-3 text-text placeholder:text-muted',
          mono ? 'font-mono text-[13px]' : 'font-sans text-[15px]',
          error ? 'border-error' : 'border-line-strong',
        )}
        {...rest}
      />
      {error ? (
        <span id={`${fid}-error`} className="text-[13px] leading-snug text-error-text">
          <span aria-hidden="true">✕ </span>
          {error}
        </span>
      ) : null}
      {help ? (
        <span id={`${fid}-help`} className="t-small">
          {help}
        </span>
      ) : null}
    </div>
  )
}

export interface RadioChoice {
  value: string
  label: ReactNode
  /** A second line under the choice. */
  note?: ReactNode
}

/**
 * One of a few choices (version 2, v0.3.3): a fieldset whose legend names
 * them, a line per choice with the whole line its target, brass when
 * chosen. `children` follow the choices (the field an "Another…" choice
 * opens).
 */
export function RadioList({
  legend,
  choices,
  value,
  onChange,
  name,
  className,
  children,
}: {
  legend: ReactNode
  choices: RadioChoice[]
  value: string
  onChange: (value: string) => void
  /** The radios' name (one is made up when not given). */
  name?: string
  className?: string
  children?: ReactNode
}) {
  const auto = useId()
  const group = name ?? auto
  return (
    <fieldset className={cx('m-0 flex min-w-0 flex-col border-0 p-0', className)}>
      <legend className="mb-1 p-0 text-[13.5px] font-semibold leading-snug text-text">{legend}</legend>
      {choices.map((c) => (
        <label
          key={c.value}
          className="flex min-h-11 min-w-0 cursor-pointer items-center gap-2.5 rounded-control py-1 phone:min-h-10"
        >
          <input
            type="radio"
            name={group}
            value={c.value}
            checked={value === c.value}
            onChange={() => onChange(c.value)}
            className="h-5 w-5 flex-none accent-brass"
          />
          <span className="flex min-w-0 flex-col">
            <span className="min-w-0 text-[15px] [overflow-wrap:anywhere]">{c.label}</span>
            {c.note ? <span className="t-small">{c.note}</span> : null}
          </span>
        </label>
      ))}
      {children}
    </fieldset>
  )
}
