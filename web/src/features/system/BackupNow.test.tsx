import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import { keys } from '@/api/queries'
import type { Job } from '@/api/system'
import { BackupNow } from './SystemPage'

const queued = { id: 7, kind: 'backup', status: 'queued', progress: 0, message: '' } as unknown as Job
const done = { ...queued, status: 'done', progress: 1 } as Job

afterEach(() => vi.restoreAllMocks())

describe('Back up now (137 W1-5)', () => {
  it("doesn't go back to Backing up… when the event stream reconnects", async () => {
    vi.spyOn(api, 'POST').mockResolvedValue({
      data: queued,
      response: new Response(null, { status: 202 }),
    } as never)
    // The server knows the job is done.
    const get = vi
      .spyOn(api, 'GET')
      .mockResolvedValue({ data: done, response: new Response(null, { status: 200 }) } as never)
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <BackupNow />
      </QueryClientProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Back up now' }))
    act(() => qc.setQueryData(keys.job(7), done)) // the live event
    expect(await screen.findByRole('button', { name: 'Back up now' })).toBeTruthy()

    // A reconnect or resync refetches everything (useLiveEvents).
    await act(async () => {
      await qc.invalidateQueries()
    })
    expect(get).toHaveBeenCalled()
    expect(screen.getByRole('button', { name: /Back up now|Backing up…/ }).textContent).toBe('Back up now')
    expect(screen.getByText(/Written/)).toBeTruthy()
  })
})
