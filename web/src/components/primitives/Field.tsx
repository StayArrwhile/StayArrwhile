import { useId, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes } from 'react'
import { cx } from './cx'

const control =
  'h-11 w-full rounded-control border bg-dial-face px-3 text-text text-[15px] placeholder:text-muted ' +
  'disabled:text-text-2 disabled:border-line'

interface FieldShellProps {
  id: string
  label: ReactNode
  help?: ReactNode
  error?: string
  children: ReactNode
  className?: string
}

function FieldShell({ id, label, help, error, children, className }: FieldShellProps) {
  return (
    <div className={cx('flex flex-col gap-1.5', className)}>
      <label htmlFor={id} className="text-sm font-semibold text-text">
        {label}
      </label>
      {children}
      {error ? (
        <span id={`${id}-error`} className="text-[13px] text-error-text">
          <span aria-hidden="true">✕ </span>
          {error}
        </span>
      ) : null}
      {help ? (
        <span id={`${id}-help`} className="text-[13px] text-text-2">
          {help}
        </span>
      ) : null}
    </div>
  )
}

export interface TextFieldProps extends Omit<InputHTMLAttributes<HTMLInputElement>, 'id'> {
  label: ReactNode
  help?: ReactNode
  error?: string
  mono?: boolean
  id?: string
  /**
   * Classes for the whole field (label, input, help): its place in a row,
   * e.g. "min-w-[240px] flex-1". `className` styles the input itself.
   */
  fieldClassName?: string
}

/** Labelled input with optional help and a plain-words error. */
export function TextField({
  label,
  help,
  error,
  mono,
  id,
  className,
  fieldClassName,
  ...rest
}: TextFieldProps) {
  const auto = useId()
  const fid = id ?? auto
  const describedBy = [error ? `${fid}-error` : null, help ? `${fid}-help` : null].filter(Boolean).join(' ')
  return (
    <FieldShell id={fid} label={label} help={help} error={error} className={fieldClassName}>
      <input
        id={fid}
        className={cx(
          control,
          mono ? 'font-mono text-[13px]' : 'font-sans',
          error ? 'border-error' : 'border-line-strong',
          className,
        )}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy || undefined}
        {...rest}
      />
    </FieldShell>
  )
}

export interface SelectFieldProps extends Omit<SelectHTMLAttributes<HTMLSelectElement>, 'id'> {
  label: ReactNode
  help?: ReactNode
  error?: string
  options: Array<{ value: string; label: string }>
  id?: string
}

/** Labelled native select (accessible everywhere, phone included). */
export function SelectField({ label, help, error, options, id, className, ...rest }: SelectFieldProps) {
  const auto = useId()
  const fid = id ?? auto
  const describedBy = [error ? `${fid}-error` : null, help ? `${fid}-help` : null].filter(Boolean).join(' ')
  return (
    <FieldShell id={fid} label={label} help={help} error={error}>
      <select
        id={fid}
        className={cx(control, 'font-sans', error ? 'border-error' : 'border-line-strong', className)}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy || undefined}
        {...rest}
      >
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
    </FieldShell>
  )
}
