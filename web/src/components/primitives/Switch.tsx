import { Switch as RadixSwitch } from 'radix-ui'
import { useId, type ReactNode } from 'react'
import { cx } from './cx'

export interface SwitchProps {
  checked: boolean
  onCheckedChange: (v: boolean) => void
  /** Accessible name when there is no visible label pointing at it. */
  label?: string
  labelledBy?: string
  describedBy?: string
  disabled?: boolean
  /**
   * Its own save is running: it says so (aria-disabled) and ignores presses
   * until it's done, but keeps keyboard focus, which a disabled control
   * loses to the page (137 W1-11).
   */
  pending?: boolean
  /** Show "on"/"off" beside the track (the reference does). */
  showText?: boolean
  /** Warn tone and word when on (e.g. "held": routed to a channel that can't send yet). */
  warnText?: string
}

/** Square switch: 2 px radius, brass when on, with an on/off word. */
export function Switch({
  checked,
  onCheckedChange,
  label,
  labelledBy,
  describedBy,
  disabled,
  pending,
  showText = true,
  warnText,
}: SwitchProps) {
  return (
    <RadixSwitch.Root
      checked={checked}
      onCheckedChange={(v) => {
        if (!pending) onCheckedChange(v)
      }}
      disabled={disabled}
      aria-disabled={pending || undefined}
      aria-label={labelledBy ? undefined : label}
      aria-labelledby={labelledBy}
      aria-describedby={describedBy}
      className="group inline-flex flex-none min-h-11 min-w-11 items-center gap-2 border-0 bg-transparent px-1 font-sans text-xs font-semibold text-text-2 disabled:opacity-60 aria-disabled:opacity-60 phone:min-h-10 phone:min-w-10"
    >
      <span
        aria-hidden="true"
        className={cx(
          'relative box-border inline-block h-5 w-9 rounded-sm border transition-colors',
          checked
            ? warnText
              ? 'border-warn bg-warn'
              : 'border-brass bg-brass'
            : 'border-line-strong bg-dial-face',
        )}
      >
        <RadixSwitch.Thumb
          className={cx(
            'absolute top-[2px] block h-3.5 w-3.5 rounded-[1px] transition-[left] duration-200',
            checked ? 'left-[18px] bg-brass-ink' : 'left-[2px] bg-text',
          )}
        />
      </span>
      {showText ? (
        <span aria-hidden="true" className={checked && warnText ? 'text-warn' : undefined}>
          {checked ? (warnText ?? 'on') : 'off'}
        </span>
      ) : null}
    </RadixSwitch.Root>
  )
}

export interface SwitchRowProps extends Omit<SwitchProps, 'label' | 'labelledBy' | 'describedBy'> {
  title: ReactNode
  help?: ReactNode
  className?: string
}

/** A settings row: title + help on the left, switch on the right. */
export function SwitchRow({ title, help, className, ...sw }: SwitchRowProps) {
  const id = useId()
  return (
    <div className={cx('flex items-center gap-3.5 border-t border-line py-2.5', className)}>
      <span className="flex flex-1 flex-col gap-0.5">
        <span id={`${id}-t`} className="text-[15px] font-semibold">
          {title}
        </span>
        {help ? (
          <span id={`${id}-h`} className="text-[13px] text-text-2">
            {help}
          </span>
        ) : null}
      </span>
      <Switch {...sw} labelledBy={`${id}-t`} describedBy={help ? `${id}-h` : undefined} />
    </div>
  )
}
