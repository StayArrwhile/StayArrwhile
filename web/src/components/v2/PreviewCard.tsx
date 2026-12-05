import { Popover } from 'radix-ui'
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type FocusEvent,
  type HTMLAttributes,
  type KeyboardEvent,
  type PointerEvent,
  type ReactNode,
} from 'react'
import { cx } from '@/components/primitives'

/**
 * How long the pointer rests on a poster before its preview opens
 * (the --rest-preview token), so sweeping along a row sets nothing off.
 */
export const REST_PREVIEW_MS = 350
/** Long enough for the pointer to cross from the poster into its preview. */
const CROSS_MS = 120

export interface PreviewCardProps {
  title: string
  /** A backdrop (16:8). Without one the card starts at the title. */
  image?: string
  children: ReactNode
  className?: string
}

/**
 * Preview card (version 2): what a title is and where it stands, with the
 * one thing you can do about it, before you commit to opening it. It opens
 * under a poster the pointer rests on, or that has keyboard focus. Nothing
 * is only here: every fact and action is also on the title's own page.
 */
export function PreviewCard({ title, image, children, className }: PreviewCardProps) {
  return (
    <div
      className={cx(
        'settle w-[min(344px,calc(100vw-24px))] overflow-hidden rounded-sheet border border-line-strong bg-raised text-text shadow-lift',
        className,
      )}
    >
      {image ? (
        <div className="relative aspect-[16/8] bg-hero-deeper">
          <img src={image} alt="" className="absolute inset-0 h-full w-full object-cover" />
        </div>
      ) : null}
      <div className="flex flex-col gap-2.5 px-4 pb-4 pt-3.5">
        <p className="m-0 text-lg font-bold leading-tight">{title}</p>
        {children}
      </div>
    </div>
  )
}

interface Open {
  key: string
  el: HTMLElement
  label: string
  render: () => ReactNode
}

interface PreviewApi {
  openKey: string | null
  rest: (o: Open) => void
  show: (o: Open) => void
  leave: (key: string) => void
  close: () => void
  contains: (node: Node | null) => boolean
  focusInside: () => boolean
  /** The open poster has drawn again: draw its card again too. */
  touch: () => void
}

const Ctx = createContext<PreviewApi | null>(null)

const CONTROLS = 'a[href], button:not([disabled])'

/**
 * The open card's contents. They are the poster's to draw, and the poster
 * may draw again while the card is open (Ask became Asked): the card
 * follows, without the whole page drawing again.
 */
function Live({ render, listen }: { render: () => ReactNode; listen: (fn: () => void) => () => void }) {
  const [, again] = useState(0)
  useEffect(() => listen(() => again((n) => n + 1)), [listen])
  return <>{render()}</>
}

/**
 * Holds the one preview a page shows at a time. Put it round the rows;
 * each poster takes its handlers from usePreview. With `off` (a touch
 * screen, a phone) nothing opens: a tap opens the peek sheet instead.
 */
export function PreviewProvider({ children, off }: { children: ReactNode; off?: boolean }) {
  const [open, setOpen] = useState<Open | null>(null)
  const timer = useRef<number | undefined>(undefined)
  const content = useRef<HTMLDivElement>(null)
  const anchor = useRef<HTMLElement | null>(null)
  const listeners = useRef(new Set<() => void>())
  const listen = useCallback((fn: () => void) => {
    listeners.current.add(fn)
    return () => {
      listeners.current.delete(fn)
    }
  }, [])
  const touch = useCallback(() => listeners.current.forEach((fn) => fn()), [])
  const clear = () => {
    window.clearTimeout(timer.current)
    timer.current = undefined
  }
  useEffect(() => clear, [])
  const close = useCallback(() => {
    clear()
    setOpen(null)
  }, [])
  // Focus going back to the poster from its card (Escape, Tab) isn't a
  // reason to open the card again.
  const returning = useRef(false)
  // A dialog opened from the card ("Add with…") is drawn outside it and
  // takes focus. The card stays while that dialog is open: it is the
  // dialog's owner, and where focus comes back to.
  const dialog = useRef<Element | null>(null)
  const held = () => !!dialog.current?.isConnected
  const show = useCallback(
    (o: Open) => {
      if (off || returning.current) return
      clear()
      anchor.current = o.el
      setOpen(o)
    },
    [off],
  )
  const api = useMemo<PreviewApi>(
    () => ({
      openKey: open?.key ?? null,
      rest: (o) => {
        if (off) return
        clear()
        timer.current = window.setTimeout(() => show(o), REST_PREVIEW_MS)
      },
      show,
      // Leaving closes it at once, bar the moment it takes to cross into it.
      leave: (key) => {
        clear()
        timer.current = window.setTimeout(() => {
          if (held()) return
          setOpen((cur) => (cur?.key === key ? null : cur))
        }, CROSS_MS)
      },
      close,
      contains: (node) => !!node && !!content.current?.contains(node),
      focusInside: () => {
        const first = content.current?.querySelector<HTMLElement>(CONTROLS)
        first?.focus()
        return !!first
      },
      touch,
    }),
    [open, off, show, close, touch],
  )
  const backToPoster = () => {
    const el = anchor.current
    close()
    returning.current = true
    el?.focus()
    returning.current = false
  }
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === 'Escape' || e.key === 'ArrowUp') {
      e.preventDefault()
      e.stopPropagation()
      backToPoster()
      return
    }
    if (e.key !== 'Tab') return
    // The card is drawn at the end of the page: Tab from its last control
    // (or Shift+Tab from its first) goes back to the poster it belongs to.
    const all = Array.from(content.current?.querySelectorAll<HTMLElement>(CONTROLS) ?? [])
    const edge = e.shiftKey ? all[0] : all.at(-1)
    if (document.activeElement === edge) {
      e.preventDefault()
      backToPoster()
    }
  }
  return (
    <Ctx.Provider value={api}>
      {children}
      <Popover.Root open={!!open} onOpenChange={(o) => !o && close()}>
        <Popover.Anchor virtualRef={anchor as React.RefObject<HTMLElement>} />
        {open ? (
          <Popover.Portal>
            <Popover.Content
              ref={content}
              side="bottom"
              align="start"
              sideOffset={6}
              collisionPadding={12}
              role="group"
              aria-label={`About ${open.label}`}
              data-preview={open.key}
              onOpenAutoFocus={(e) => e.preventDefault()}
              onCloseAutoFocus={(e) => e.preventDefault()}
              // The poster that opened it has focus, outside the card: that
              // is not a reason to close. The poster's blur and the card's
              // own (below) decide.
              onFocusOutside={(e) => e.preventDefault()}
              // Escape is heard on the document before the card's own keys
              // are: left to close the card there, the control with focus
              // would go with it and focus would be lost. Send it back to
              // the poster first.
              onEscapeKeyDown={(e) => {
                e.preventDefault()
                backToPoster()
              }}
              onPointerEnter={clear}
              onPointerLeave={() => api.leave(open.key)}
              onKeyDown={onKeyDown}
              onBlur={(e: FocusEvent<HTMLDivElement>) => {
                const to = e.relatedTarget as Node | null
                if (to && (content.current?.contains(to) || anchor.current?.contains(to))) return
                if (document.activeElement && content.current?.contains(document.activeElement)) return
                const into = to instanceof Element ? to.closest('[role="dialog"]') : null
                if (into) {
                  dialog.current = into
                  return
                }
                if (!to) {
                  // Focus went nowhere: the control that had it was replaced
                  // (Ask became Asked) or the window lost focus. The card
                  // stays; if the page still has focus, the card takes it back.
                  requestAnimationFrame(() => {
                    if (document.hasFocus() && document.activeElement === document.body) {
                      content.current?.querySelector<HTMLElement>(CONTROLS)?.focus()
                    }
                  })
                  return
                }
                close()
              }}
              className="z-30 outline-none"
            >
              <Live render={open.render} listen={listen} />
            </Popover.Content>
          </Popover.Portal>
        ) : null}
      </Popover.Root>
    </Ctx.Provider>
  )
}

/**
 * A poster's side of its preview: spread `handlers` on the poster's link.
 *
 * - The pointer resting for 350 ms opens it (a mouse only: never on touch);
 *   leaving closes it at once.
 * - Keyboard focus opens it straight away; Down moves into it, Escape
 *   closes it, and focus returns to the poster.
 * - Pressing the poster closes it (the title is opening).
 */
export function usePreview(
  key: string,
  label: string,
  render: () => ReactNode,
): { handlers: HTMLAttributes<HTMLElement>; lifted: boolean } {
  const api = useContext(Ctx)
  // The card is drawn from the poster's newest render (its state may change while it is open).
  const latest = useRef(render)
  const lifted = !!api && api.openKey === key
  const touch = api?.touch
  useLayoutEffect(() => {
    latest.current = render
    if (lifted) touch?.()
  })
  if (!api) return { handlers: {}, lifted: false }
  const open = (el: HTMLElement): Open => ({ key, el, label, render: () => latest.current() })
  return {
    lifted,
    handlers: {
      onPointerEnter: (e: PointerEvent<HTMLElement>) => {
        if (e.pointerType === 'mouse') api.rest(open(e.currentTarget))
      },
      onPointerLeave: () => api.leave(key),
      onPointerDown: () => api.close(),
      onFocus: (e: FocusEvent<HTMLElement>) => {
        // Only focus that came from the keyboard (a click focuses too).
        let viaKeys = true
        try {
          viaKeys = e.currentTarget.matches(':focus-visible')
        } catch {
          // No :focus-visible (an old browser, a test DOM): treat focus as the keyboard's.
        }
        if (viaKeys) api.show(open(e.currentTarget))
      },
      onBlur: (e: FocusEvent<HTMLElement>) => {
        if (!api.contains(e.relatedTarget as Node | null)) api.leave(key)
      },
      onKeyDown: (e: KeyboardEvent<HTMLElement>) => {
        if (!lifted) return
        if (e.key === 'Escape') {
          e.preventDefault()
          e.stopPropagation()
          api.close()
        } else if (e.key === 'ArrowDown' && api.focusInside()) {
          e.preventDefault()
        }
      },
      'aria-keyshortcuts': 'ArrowDown',
    },
  }
}
