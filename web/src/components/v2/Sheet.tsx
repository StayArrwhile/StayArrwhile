import { Dialog } from 'radix-ui'
import { useLayoutEffect, useRef, type ReactNode, type RefObject } from 'react'
import { CloseIcon, cx } from '@/components/primitives'

export interface SheetProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** The sheet's name: its heading, or spoken only with `hideTitle`. */
  title: string
  hideTitle?: boolean
  /**
   * Where it comes from. `bottom`: up from the bottom edge, full width (a
   * phone's More, Filters and peek). `side`: a panel down the right edge
   * (Filters and The bridge on a computer). `center`: a wide panel in the
   * middle (a title opened over a row); full screen on a phone.
   */
  from?: 'bottom' | 'side' | 'center'
  /** `center` only: a dialog's width (660 px) instead of a page's (960 px). */
  narrow?: boolean
  /** A bar that stays at the bottom while the content scrolls. */
  footer?: ReactNode
  /** Classes for the scrolling content. */
  className?: string
  /** No padding and no heading row: the content draws its own (a title's backdrop). */
  bare?: boolean
  /** Where focus goes when it closes, when that isn't where it came from. */
  onCloseAutoFocus?: (e: Event) => void
  /** What has the focus when it opens (a confirm's Cancel), in place of the first control. */
  initialFocus?: RefObject<HTMLElement | null>
  children: ReactNode
}

const frame: Record<NonNullable<SheetProps['from']>, string> = {
  bottom:
    'inset-x-0 bottom-0 max-h-[88dvh] rounded-t-sheet border-t pb-[env(safe-area-inset-bottom)] shadow-sheet rise',
  side: 'inset-y-0 right-0 w-[min(400px,92vw)] border-l pt-[var(--safe-top)] pb-[var(--safe-bottom)] pr-[var(--safe-right)] shadow-lift arrive',
  center:
    'inset-0 pt-[var(--safe-top)] pb-[var(--safe-bottom)] phone:pt-0 phone:pb-0 phone:inset-auto phone:left-1/2 phone:top-[max(4vh,calc(var(--safe-top)+12px))] phone:max-h-[92vh] phone:-translate-x-1/2 phone:rounded-sheet phone:border shadow-lift',
}

/**
 * A sheet (version 2): a Radix dialog on the raised surface, so focus moves
 * in and back, and Escape closes it. One primitive for the phone's More,
 * Filters, the peek sheet, The bridge's list on a narrow screen, and a
 * title opened over a row.
 */
export function Sheet({
  open,
  onOpenChange,
  title,
  hideTitle,
  from = 'bottom',
  narrow,
  footer,
  className,
  bare,
  onCloseAutoFocus,
  initialFocus,
  children,
}: SheetProps) {
  // Focus goes back to whatever had it when the sheet opened (the button
  // that opened it, or the poster a title was opened from). Radix only
  // does this for its own Trigger, and a sheet is opened by many things.
  const opener = useRef<HTMLElement | null>(null)
  useLayoutEffect(() => {
    if (open) opener.current = document.activeElement as HTMLElement | null
  }, [open])
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="arrive fixed inset-0 z-40 bg-overlay" />
        <Dialog.Content
          aria-describedby={undefined}
          data-sheet={from}
          onOpenAutoFocus={(e) => {
            if (initialFocus?.current) {
              e.preventDefault()
              initialFocus.current.focus()
            }
          }}
          onCloseAutoFocus={(e) => {
            onCloseAutoFocus?.(e)
            if (e.defaultPrevented) return
            e.preventDefault()
            if (opener.current?.isConnected) opener.current.focus()
          }}
          className={cx(
            'fixed z-50 flex flex-col border-line-strong bg-raised text-text outline-none',
            frame[from],
            from === 'center' && (narrow ? 'phone:w-[min(660px,94vw)]' : 'phone:w-[min(960px,94vw)]'),
          )}
        >
          {from === 'bottom' ? (
            <span
              aria-hidden="true"
              className="mx-auto mt-2.5 block h-1 w-10 flex-none rounded-full bg-line-strong"
            />
          ) : null}
          {bare ? (
            <>
              <Dialog.Title className="sr-only">{title}</Dialog.Title>
              <Dialog.Close
                aria-label="Close"
                className="absolute right-3 top-3 z-10 flex h-11 w-11 items-center justify-center rounded-control border border-line-on-hero bg-scrim-strong text-text hover:text-text"
              >
                <CloseIcon size={18} />
              </Dialog.Close>
            </>
          ) : (
            <div className="flex flex-none items-center justify-between gap-3 px-4 pb-1 pt-2">
              <Dialog.Title className={cx('t-section m-0', hideTitle && 'sr-only')}>{title}</Dialog.Title>
              <Dialog.Close
                aria-label="Close"
                className="ml-auto flex h-11 w-11 items-center justify-center rounded-control border-0 bg-transparent text-text-2 hover:text-text"
              >
                <CloseIcon />
              </Dialog.Close>
            </div>
          )}
          <div className={cx('min-h-0 flex-1 overflow-y-auto', !bare && 'px-4 pb-4', className)}>
            {children}
          </div>
          {footer ? (
            <div className="flex flex-none gap-3 border-t border-line-strong px-4 py-3">{footer}</div>
          ) : null}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
