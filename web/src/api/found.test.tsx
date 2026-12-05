import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from './client'
import { useAddFound } from './found'

afterEach(() => vi.restoreAllMocks())

describe('Add from disk (138 W2-7)', () => {
  it("marks the title's page stale, so it shows the title here and not Add", async () => {
    vi.spyOn(api, 'POST').mockResolvedValue({
      data: { kind: 'film', id: 12 },
      response: new Response(null, { status: 200 }),
    } as never)
    const qc = new QueryClient()
    const page = ['discover', 'title-page', 'film', 812001]
    const film = ['films', 'detail', 12]
    const rows = ['library', 'rows', 'film']
    for (const key of [page, film, rows]) qc.setQueryData(key, { stale: false })
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    )
    const { result } = renderHook(() => useAddFound(), { wrapper })
    await act(async () => {
      await result.current.mutateAsync({ id: 3, tmdbId: 812001 })
    })
    await waitFor(() => {
      for (const key of [page, film, rows])
        expect(qc.getQueryState(key)?.isInvalidated, String(key)).toBe(true)
    })
  })
})
