export interface StepperProps<T> {
  /** Allowed values in order (the stepper never offers anything else). */
  options: T[]
  value: T
  onChange: (v: T) => void
  format: (v: T) => string
  /** e.g. "Run RSS sync more often". */
  decreaseLabel: string
  increaseLabel: string
  /** Accessible name of the group, e.g. "RSS sync interval". */
  label: string
  disabled?: boolean
}

/** Number stepper over a fixed list of options: [−] value [+]. 40 px targets. */
export function Stepper<T>({
  options,
  value,
  onChange,
  format,
  decreaseLabel,
  increaseLabel,
  label,
  disabled,
}: StepperProps<T>) {
  const i = Math.max(0, options.indexOf(value))
  const atStart = i <= 0
  const atEnd = i >= options.length - 1
  const btn =
    'h-11 w-11 flex-none rounded-md border phone:h-10 phone:w-10 border-line-strong bg-dial-face font-mono text-base text-text ' +
    'aria-disabled:border-line aria-disabled:text-muted'
  const step = (d: number) => {
    const next = options[i + d]
    if (next !== undefined) onChange(next)
  }
  return (
    <span role="group" aria-label={label} className="inline-flex items-center gap-2 phone:gap-1">
      <button
        type="button"
        className={btn}
        aria-label={decreaseLabel}
        aria-disabled={disabled || atStart}
        onClick={() => !disabled && step(-1)}
      >
        −
      </button>
      <output aria-live="polite" className="min-w-[72px] text-center font-mono text-sm text-teal">
        {format(value)}
      </output>
      <button
        type="button"
        className={btn}
        aria-label={increaseLabel}
        aria-disabled={disabled || atEnd}
        onClick={() => !disabled && step(1)}
      >
        +
      </button>
    </span>
  )
}
