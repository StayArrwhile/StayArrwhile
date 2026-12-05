import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import { inViewTransition } from '@/lib/viewTransition'
import { useLibraryView } from './useLibraryView'

describe('useLibraryView', () => {
  beforeEach(() => window.localStorage.clear())

  it('opens in Rows, even in a browser that remembered the old grid', () => {
    window.localStorage.setItem('stayarr.films.view', 'table') // v0.2's key
    const { result } = renderHook(() => useLibraryView('films', false))
    expect(result.current.shown).toBe('rows')
  })

  it('remembers what the switch chose', () => {
    const { result, unmount } = renderHook(() => useLibraryView('films', false))
    act(() => result.current.choose('table'))
    expect(result.current.shown).toBe('table')
    unmount()
    expect(renderHook(() => useLibraryView('films', false)).result.current.shown).toBe('table')
    // Each kind keeps its own.
    expect(renderHook(() => useLibraryView('series', false)).result.current.shown).toBe('rows')
  })

  it('shows the list while filtering, without overwriting a remembered Rows', () => {
    const { result, rerender } = renderHook(({ f }) => useLibraryView('films', f), {
      initialProps: { f: false },
    })
    rerender({ f: true })
    expect(result.current.shown).toBe('grid')
    expect(result.current.remembered).toBe('rows')
    rerender({ f: false })
    expect(result.current.shown).toBe('rows')
    expect(window.localStorage.getItem('stayarr.library.films.view')).toBeNull()
  })

  it('shows the table while filtering if that was the list used last', () => {
    const { result, rerender } = renderHook(({ f }) => useLibraryView('films', f), {
      initialProps: { f: false },
    })
    act(() => result.current.choose('table'))
    act(() => result.current.choose('rows'))
    rerender({ f: true })
    expect(result.current.shown).toBe('table')
    expect(result.current.remembered).toBe('rows')
  })
})

describe('inViewTransition', () => {
  // The DOM's own type wants a whole ViewTransition back; the helper only calls it.
  type Doc = { startViewTransition?: (update: () => void) => unknown }
  const doc = document as unknown as Doc

  it('runs the change inside a view transition when one is wanted and the browser has them', () => {
    const calls: string[] = []
    doc.startViewTransition = (update) => {
      calls.push('transition')
      update()
      return {}
    }
    inViewTransition(true, () => void calls.push('update'))
    expect(calls).toEqual(['transition', 'update'])
    delete doc.startViewTransition
  })

  it('cuts when motion is off, and when the browser has no View Transitions', () => {
    const calls: string[] = []
    doc.startViewTransition = () => void calls.push('transition')
    inViewTransition(false, () => void calls.push('update'))
    expect(calls).toEqual(['update'])
    delete doc.startViewTransition
    inViewTransition(true, () => void calls.push('update again'))
    expect(calls).toEqual(['update', 'update again'])
  })
})
