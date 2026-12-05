import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { PeekSheet, PreviewProvider } from '@/components/v2'
import { useTapToPeek } from '@/features/shell/useIsPhone'

/** What a peek sheet shows for one title. */
export interface Peek {
  title: string
  image?: string
  square?: boolean
  /** Chips and the status, beside the poster. */
  facts: ReactNode
  /** A sentence about it. */
  body?: ReactNode
  /** The buttons; `close` shuts the sheet (before Details opens the title). */
  actions: (close: () => void) => ReactNode
}

interface PeekApi {
  openKey: string | null
  show: (key: string, get: () => Peek) => void
  /** The open poster has drawn again: draw its sheet again too. */
  touch: () => void
}

const PeekCtx = createContext<PeekApi | null>(null)

/**
 * The open sheet. Its contents are the poster's to draw, and the poster
 * draws again when its title changes while the sheet is open (Ask became
 * Asked, item 138's W2-1): the sheet follows, as the preview card does.
 */
function LivePeek({
  get,
  listen,
  open,
  onOpenChange,
}: {
  get: () => Peek
  listen: (fn: () => void) => () => void
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const [, again] = useState(0)
  useEffect(() => listen(() => again((n) => n + 1)), [listen])
  const peek = get()
  return (
    <PeekSheet
      open={open}
      onOpenChange={onOpenChange}
      title={peek.title}
      image={peek.image}
      square={peek.square}
      facts={peek.facts}
      actions={peek.actions(() => onOpenChange(false))}
    >
      {peek.body}
    </PeekSheet>
  )
}

/**
 * Put round a browse page's rows (v0.3.0). It holds the page's one preview
 * card (a resting pointer or keyboard focus, on a computer) and its one
 * peek sheet (a tap, on a phone or any touch screen); each poster asks for
 * whichever applies.
 */
export function BrowseProvider({ children }: { children: ReactNode }) {
  const tap = useTapToPeek()
  const [current, setCurrent] = useState<{ key: string; get: () => Peek } | null>(null)
  const [open, setOpen] = useState(false)
  const listeners = useRef(new Set<() => void>())
  const listen = useCallback((fn: () => void) => {
    listeners.current.add(fn)
    return () => {
      listeners.current.delete(fn)
    }
  }, [])
  const touch = useCallback(() => listeners.current.forEach((fn) => fn()), [])
  const show = useCallback((key: string, get: () => Peek) => {
    setCurrent({ key, get })
    setOpen(true)
  }, [])
  const openKey = open && current ? current.key : null
  const api = useMemo<PeekApi | null>(
    () => (tap ? { openKey, show, touch } : null),
    [tap, openKey, show, touch],
  )
  return (
    <PeekCtx.Provider value={api}>
      <PreviewProvider off={tap}>{children}</PreviewProvider>
      {current ? <LivePeek get={current.get} listen={listen} open={open} onOpenChange={setOpen} /> : null}
    </PeekCtx.Provider>
  )
}

/**
 * A poster's side of its peek sheet: how a tap opens it, or null where a
 * tap should simply open the title (a computer with a mouse: the preview
 * card does the job). The sheet is drawn from the poster's newest render,
 * so it follows the title while it is open.
 */
export function usePeek(key: string, build: () => Peek): (() => void) | null {
  const api = useContext(PeekCtx)
  const latest = useRef(build)
  const live = !!api && api.openKey === key
  const touch = api?.touch
  useLayoutEffect(() => {
    latest.current = build
    if (live) touch?.()
  })
  if (!api) return null
  return () => api.show(key, () => latest.current())
}
