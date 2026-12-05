import {
  forwardRef,
  useEffect,
  type AnchorHTMLAttributes,
  type ButtonHTMLAttributes,
  type ReactNode,
} from 'react'
import { announce } from '@/lib/announce'
import { useMotionAllowed } from '@/lib/useMotionAllowed'
import { buttonClass, type ButtonSize, type ButtonVariant } from './buttonClass'
import { cx } from './cx'

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant
  size?: ButtonSize
  /**
   * Shows a busy state and blocks clicks without removing focus: a small
   * spinner (still under reduced motion), and busyLabel when given.
   */
  busy?: boolean
  /** The label while busy, e.g. "Adding…"; it is also announced politely. */
  busyLabel?: string
}

/** The busy mark: a ring with a gap, turning unless motion is reduced. */
export function Spinner({ className }: { className?: string }) {
  const moving = useMotionAllowed()
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 16 16"
      width="14"
      height="14"
      className={cx('shrink-0', moving && 'animate-spin', className)}
      data-spinning={moving || undefined}
    >
      <circle cx="8" cy="8" r="6" fill="none" stroke="currentColor" strokeOpacity="0.3" strokeWidth="2" />
      <path d="M8 2a6 6 0 0 1 6 6" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
    </svg>
  )
}

/**
 * A real <button>. Targets are at least 40 px (sm), 44 px (md) or 48 px (lg).
 * While busy it shows a spinner (field notes item 6: busy used to change
 * nothing you could see) and, with busyLabel, says what it is doing.
 */
export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  {
    variant = 'secondary',
    size = 'md',
    busy,
    busyLabel,
    className,
    type = 'button',
    children,
    onClick,
    ...rest
  },
  ref,
) {
  useEffect(() => {
    if (busy && busyLabel) announce(busyLabel)
  }, [busy, busyLabel])
  const label: ReactNode = busy && busyLabel ? busyLabel : children
  return (
    <button
      ref={ref}
      type={type}
      className={buttonClass(variant, size, className)}
      aria-busy={busy || undefined}
      onClick={busy ? (e) => e.preventDefault() : onClick}
      {...rest}
    >
      {busy ? <Spinner /> : null}
      {label}
    </button>
  )
})

export interface LinkButtonProps extends AnchorHTMLAttributes<HTMLAnchorElement> {
  variant?: ButtonVariant
  size?: ButtonSize
}

/** An <a> styled as a button, for navigation. */
export function LinkButton({
  variant = 'secondary',
  size = 'md',
  className,
  children,
  ...rest
}: LinkButtonProps) {
  return (
    <a className={buttonClass(variant, size, className)} {...rest}>
      {children}
    </a>
  )
}
