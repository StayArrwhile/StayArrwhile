import { DropdownMenu, Switch as RadixSwitch } from 'radix-ui'
import { useId, type ButtonHTMLAttributes, type ReactNode, type SelectHTMLAttributes } from 'react'
import {
  buttonClass,
  ChevronDown,
  cx,
  MoreIcon,
  Spinner,
  type ButtonSize,
  type ButtonVariant,
} from '@/components/primitives'

export interface SplitButtonProps {
  /** The one-click half: "Add", "Ask", "Approve". */
  children: ReactNode
  onClick: () => void
  /** The arrow's name: "Add Fathom with…". */
  moreLabel: string
  onMore: () => void
  /** The one-click half's name, when its words alone don't say what ("Add Fathom"). */
  label?: string
  variant?: Extract<ButtonVariant, 'primary' | 'secondary' | 'onart'>
  size?: ButtonSize
  busy?: boolean
  /** Fill the width it is given. */
  fill?: boolean
  className?: string
}

/**
 * A split button (version 2, field notes item 56): one click does the
 * usual thing with the defaults; the arrow beside it opens the choices.
 * Two real buttons, each with its own name and its own 44 px target.
 */
export function SplitButton({
  children,
  onClick,
  moreLabel,
  onMore,
  label,
  variant = 'primary',
  size = 'md',
  busy,
  fill,
  className,
}: SplitButtonProps) {
  return (
    <span data-split="" className={cx('inline-flex', fill && 'flex w-full', className)}>
      <button
        type="button"
        aria-label={label}
        aria-busy={busy || undefined}
        disabled={busy}
        onClick={onClick}
        className={buttonClass(variant, size, cx('rounded-l-control rounded-r-none', fill && 'flex-1'))}
      >
        {busy ? <Spinner /> : null}
        {children}
      </button>
      <button
        type="button"
        aria-label={moreLabel}
        aria-haspopup="dialog"
        disabled={busy}
        onClick={onMore}
        className={buttonClass(
          variant,
          size,
          cx(
            '-ml-px w-11 flex-none rounded-l-none rounded-r-control !px-0 phone:w-10',
            variant === 'primary' && 'border-l-brass-ink/35',
          ),
        )}
      >
        <ChevronDown size={14} />
      </button>
    </span>
  )
}

export interface MenuItem {
  label: string
  onSelect: () => void
  /** Set apart at the end, in the error tone: something that removes. */
  danger?: boolean
  disabled?: boolean
  /** A second line under the label, when the item can't do anything and says why. */
  note?: string
}

/**
 * A menu behind one button (version 2): "More" on a title's page. A Radix
 * dropdown on the raised surface: arrow keys move, Enter chooses, Escape
 * closes and focus returns to the button. Items that remove come last,
 * after a hairline.
 */
export function Menu({
  label,
  items,
  variant = 'secondary',
  size = 'lg',
  icon,
  className,
}: {
  /** The button's name: "More for Northlight". */
  label: string
  items: MenuItem[]
  variant?: ButtonVariant
  size?: ButtonSize
  /** Instead of the three dots. */
  icon?: ReactNode
  className?: string
}) {
  const usual = items.filter((i) => !i.danger)
  const danger = items.filter((i) => i.danger)
  if (items.length === 0) return null
  const item =
    'flex min-h-11 cursor-default select-none flex-col justify-center rounded-control px-3 py-1.5 text-sm font-semibold outline-none data-[highlighted]:bg-panel-active data-[disabled]:opacity-60'
  return (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger asChild>
        <button
          type="button"
          aria-label={label}
          className={buttonClass(variant, size, cx('rounded-control !px-0 aspect-square', className))}
        >
          {icon ?? <MoreIcon size={20} />}
        </button>
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          align="start"
          sideOffset={6}
          collisionPadding={12}
          className="settle z-50 flex min-w-[220px] max-w-[min(320px,calc(100vw-24px))] flex-col gap-0.5 rounded-card border border-line-strong bg-raised p-1.5 text-text shadow-lift"
        >
          {usual.map((i) => (
            <DropdownMenu.Item key={i.label} disabled={i.disabled} onSelect={i.onSelect} className={item}>
              {i.label}
              {i.note ? <span className="text-xs font-normal text-text-2">{i.note}</span> : null}
            </DropdownMenu.Item>
          ))}
          {danger.length > 0 && usual.length > 0 ? (
            <DropdownMenu.Separator className="my-1 h-px bg-line-strong" />
          ) : null}
          {danger.map((i) => (
            <DropdownMenu.Item
              key={i.label}
              disabled={i.disabled}
              onSelect={i.onSelect}
              className={cx(item, 'text-error-text')}
            >
              {i.label}
            </DropdownMenu.Item>
          ))}
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  )
}

/**
 * A labelled choice (version 2): a native select with its label in
 * sentence case above it and a line of help under it.
 */
export function SelectBox({
  label,
  help,
  options,
  className,
  id,
  ...rest
}: Omit<SelectHTMLAttributes<HTMLSelectElement>, 'id'> & {
  label: string
  help?: ReactNode
  options: Array<{ value: string; label: string }>
  id?: string
}) {
  const auto = useId()
  const fid = id ?? auto
  return (
    <div className={cx('flex min-w-0 flex-col gap-1.5', className)}>
      <label htmlFor={fid} className="text-[13.5px] font-semibold leading-snug text-text">
        {label}
      </label>
      <span className="relative flex items-center">
        <select
          id={fid}
          aria-describedby={help ? `${fid}-help` : undefined}
          className="h-11 w-full min-w-0 appearance-none rounded-control border border-line-strong bg-panel pl-3 pr-9 font-sans text-[15px] font-medium text-text phone:h-11"
          {...rest}
        >
          {options.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>
        <ChevronDown size={14} className="pointer-events-none absolute right-3 text-text-2" />
      </span>
      {help ? (
        <span id={`${fid}-help`} className="t-small">
          {help}
        </span>
      ) : null}
    </div>
  )
}

/**
 * A switch with its words beside it (version 2): the whole line is the
 * target. Brass when on; "On" or "Off" is said in words too, and a locked
 * one says why in its note.
 */
export function SwitchLine({
  checked,
  onCheckedChange,
  title,
  note,
  status,
  disabled,
  className,
  ...rest
}: {
  checked: boolean
  onCheckedChange: (on: boolean) => void
  title: ReactNode
  /** A second line: what it means, or why it is locked. */
  note?: ReactNode
  /** At the right: where it stands (a Pill). */
  status?: ReactNode
  disabled?: boolean
  className?: string
} & Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'title' | 'onChange' | 'type' | 'value'>) {
  const id = useId()
  return (
    <div className={cx('flex min-h-12 items-center gap-3 py-1', disabled && 'text-text-2', className)}>
      <RadixSwitch.Root
        {...rest}
        checked={checked}
        onCheckedChange={onCheckedChange}
        disabled={disabled}
        aria-labelledby={`${id}-t`}
        aria-describedby={note ? `${id}-n` : undefined}
        className="group flex min-h-11 min-w-11 flex-none items-center border-0 bg-transparent p-0 disabled:opacity-50"
      >
        <span
          aria-hidden="true"
          className={cx(
            'relative block h-[22px] w-[38px] rounded-chip transition-colors duration-[var(--dur-quick)]',
            checked ? 'bg-brass' : 'bg-line-strong',
          )}
        >
          <RadixSwitch.Thumb
            className={cx(
              'absolute top-[3px] block h-4 w-4 rounded-[2px] transition-[left] duration-[var(--dur-quick)]',
              checked ? 'left-[19px] bg-brass-ink' : 'left-[3px] bg-text-2',
            )}
          />
        </span>
      </RadixSwitch.Root>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span id={`${id}-t`} className="text-[15px] font-semibold leading-snug">
          {title}
        </span>
        {note ? (
          <span id={`${id}-n`} className="t-small">
            {note}
          </span>
        ) : null}
      </span>
      {status ? <span className="flex-none">{status}</span> : null}
    </div>
  )
}
