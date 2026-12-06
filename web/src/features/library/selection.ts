import { useCallback, useEffect, useRef, useState } from 'react'
import type { BulkKind } from '@/api/bulk'
import type { BulkAction } from './bulkWords'

// F29 (v0.4.1): select mode's state and keys, apart from its components.

/** What is picked: some ids, or every title the list's filters match. */
export interface Selection {
  on: boolean
  start: () => void
  stop: () => void
  /** Every match of the current filters (Select all N), not only those loaded. */
  all: boolean
  count: number
  has: (id: number) => boolean
  /** Picks or unpicks one; with shift, the run from the last one picked. */
  toggle: (id: number, index: number, shift: boolean) => void
  selectAll: () => void
  clear: () => void
  ids: () => number[]
}

/**
 * Select mode for a list of `total` titles, read by index (`idAt`). A new
 * `resetKey` (the filters changed) clears what was picked.
 */
export function useSelection(
  total: number,
  idAt: (i: number) => number | undefined,
  resetKey: string,
  /** A list loaded in full (series, artists): Select all sends these ids. */
  everyId?: () => number[],
): Selection {
  const [on, setOn] = useState(false)
  const [picked, setPicked] = useState<Set<number>>(() => new Set())
  const [all, setAll] = useState(false)
  const [anchor, setAnchor] = useState<number | null>(null)
  const [seenKey, setSeenKey] = useState(resetKey)
  if (seenKey !== resetKey) {
    setSeenKey(resetKey)
    setPicked(new Set())
    setAll(false)
    setAnchor(null)
  }
  const clear = useCallback(() => {
    setPicked(new Set())
    setAll(false)
    setAnchor(null)
  }, [])
  const stop = useCallback(() => {
    setOn(false)
    clear()
  }, [clear])
  const selectAll = useCallback(() => {
    setAll(true)
    setPicked(new Set())
  }, [])
  const toggle = useCallback(
    (id: number, index: number, shift: boolean) => {
      if (all) {
        // Leaving "all": what's loaded, less this one.
        const next = new Set<number>()
        for (let i = 0; i < total; i++) {
          const x = idAt(i)
          if (x !== undefined && x !== id) next.add(x)
        }
        setAll(false)
        setPicked(next)
        setAnchor(index)
        return
      }
      setPicked((prev) => {
        const next = new Set(prev)
        if (shift && anchor !== null) {
          const [a, b] = anchor < index ? [anchor, index] : [index, anchor]
          for (let i = a; i <= b; i++) {
            const x = idAt(i)
            if (x !== undefined) next.add(x)
          }
        } else if (next.has(id)) {
          next.delete(id)
        } else {
          next.add(id)
        }
        return next
      })
      setAnchor(index)
    },
    [all, anchor, idAt, total],
  )
  return {
    on,
    start: () => setOn(true),
    stop,
    all,
    count: all ? total : picked.size,
    has: (id) => all || picked.has(id),
    toggle,
    selectAll,
    clear,
    ids: () => (all && everyId ? everyId() : [...picked]),
  }
}

/** Escape leaves select mode; Ctrl+A (⌘A) picks every match. Not while typing or in a dialog. */
export function useSelectKeys(sel: Selection, paused: boolean) {
  useEffect(() => {
    if (!sel.on || paused) return
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null
      if (t && t.tagName === 'INPUT' && (t as HTMLInputElement).type !== 'checkbox') return
      if (t && (t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable)) return
      if (e.key === 'Escape') {
        e.preventDefault()
        sel.stop()
      } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'a') {
        e.preventDefault()
        sel.selectAll()
      }
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [sel, paused])
}

/**
 * Long-press (a phone) starts select mode with that title picked; the tap
 * that follows is swallowed so the title doesn't open.
 */
export function useLongPress(onLong: () => void) {
  const timer = useRef<number | null>(null)
  const fired = useRef(false)
  const start = useRef<{ x: number; y: number } | null>(null)
  const cancel = () => {
    if (timer.current) window.clearTimeout(timer.current)
    timer.current = null
  }
  return {
    onPointerDown: (e: React.PointerEvent) => {
      if (e.pointerType !== 'touch') return
      fired.current = false
      start.current = { x: e.clientX, y: e.clientY }
      cancel()
      timer.current = window.setTimeout(() => {
        fired.current = true
        onLong()
      }, 550)
    },
    onPointerMove: (e: React.PointerEvent) => {
      const s = start.current
      if (s && Math.hypot(e.clientX - s.x, e.clientY - s.y) > 10) cancel()
    },
    onPointerUp: cancel,
    onPointerCancel: cancel,
    onClickCapture: (e: React.MouseEvent) => {
      if (fired.current) {
        e.preventDefault()
        e.stopPropagation()
        fired.current = false
      }
    },
    onContextMenu: (e: React.MouseEvent) => {
      if (timer.current || fired.current) e.preventDefault()
    },
  }
}

/** What Select mode's bar offers: a bulk change, or Replace (v0.4.5: copies that fit, ReplaceMany). */
export type SelectAction = BulkAction | 'replace'

/** The actions a kind of title offers in bulk. */
export function bulkActions(kind: BulkKind): Array<{ action: SelectAction; label: string }> {
  const out: Array<{ action: SelectAction; label: string }> = [
    { action: 'profile', label: 'Quality profile…' },
    { action: 'monitored', label: 'Monitoring…' },
  ]
  if (kind !== 'artist') out.push({ action: 'subtitleProfile', label: 'Subtitles…' })
  out.push(
    // Item 104: moves their folders and files, in a job with progress.
    { action: 'rootFolder', label: 'Root folder…' },
    { action: 'search', label: 'Search…' },
    { action: 'refresh', label: 'Refresh…' },
    ...(kind === 'artist' ? [] : [{ action: 'replace' as const, label: 'Replace what doesn’t fit…' }]),
    { action: 'delete', label: 'Remove…' },
  )
  return out
}
