import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { BulkResult } from '@/api/bulk'
import { ShellContext, type ShellState } from '@/features/shell/ShellContext'
import { UndoToast } from './BulkSelect'

// F29: the undo window is in the server's time. A browser clock a day ahead
// of the server's must not close the toast at once.
describe('UndoToast', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(Date.UTC(2026, 10, 29, 12, 0))
  })
  afterEach(() => vi.useRealTimers())

  const server = Date.UTC(2026, 10, 28, 12, 0)
  const result = {
    kind: 'film',
    action: 'monitored',
    done: true,
    summary: 'Stopped monitoring 2 films',
    undoToken: 'u1',
    undoUntil: server + 5 * 60_000,
    jobId: 7,
  } as unknown as BulkResult

  const show = (onClose: () => void) =>
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ShellContext.Provider value={{ now: server } as ShellState}>
          <UndoToast result={result} onClose={onClose} />
        </ShellContext.Provider>
      </QueryClientProvider>,
    )

  it('stays for the undo window by the server clock, then closes', () => {
    const onClose = vi.fn()
    show(onClose)
    expect(screen.getByRole('button', { name: 'Undo' })).toBeVisible()
    act(() => vi.advanceTimersByTime(4 * 60_000))
    expect(onClose).not.toHaveBeenCalled()
    act(() => vi.advanceTimersByTime(60_000 + 1))
    expect(onClose).toHaveBeenCalledOnce()
  })
})
