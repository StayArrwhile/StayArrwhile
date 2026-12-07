import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from './client'
import { useReplaceGrab, type ReplaceTarget } from './fit'

afterEach(() => vi.restoreAllMocks())

// The server keeps a replace search for each title, lower choice and, for a
// series, episode: the grab names the one its copy was picked from.
describe('the Replace dialog’s grab', () => {
  it('names the search it was picked from', async () => {
    const post = vi.spyOn(api, 'POST').mockResolvedValue({
      data: {},
      response: new Response(null, { status: 201 }),
    } as never)
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>
    )
    const grab = async (t: ReplaceTarget) => {
      const { result } = renderHook(() => useReplaceGrab(t), { wrapper })
      await act(async () => {
        await result.current.mutateAsync({ guid: 'g-1', indexerId: 1, lower: true })
      })
    }
    await grab({ kind: 'film', id: 6 })
    await grab({ kind: 'series', id: 2, episodeId: 33 })
    const calls = post.mock.calls as unknown as Array<[string, { body: unknown }]>
    expect(calls.map(([path, init]) => [path, init.body])).toEqual([
      ['/films/{id}/releases/grab', { guid: 'g-1', indexerId: 1, lower: true, replace: true }],
      [
        '/series/{id}/releases/grab',
        { guid: 'g-1', indexerId: 1, lower: true, replace: true, episodeId: 33 },
      ],
    ])
  })
})
