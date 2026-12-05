import { QueryClient, QueryClientProvider, useQueryClient } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { ImportPage } from './ImportPage'

const planned = { id: 1, status: 'planned', plan: { apps: [] }, startedAt: 0 }
const scanning = { id: 2, status: 'scanning', startedAt: 0 }

vi.mock('@/api/migrate', async () => {
  const rq = await import('@tanstack/react-query')
  return {
    latestMigrateQuery: rq.queryOptions({
      queryKey: ['migrate', 'latest'],
      queryFn: () => Promise.resolve(planned),
    }),
    useScan: () => rq.useMutation({ mutationFn: () => Promise.resolve(scanning) }),
  }
})
vi.mock('@/api/queries', async () => {
  const rq = await import('@tanstack/react-query')
  return {
    setupStatusQuery: rq.queryOptions({
      queryKey: ['setup'],
      queryFn: () => Promise.resolve({ completed: true }),
    }),
  }
})
// The views themselves: only which one is on screen matters here.
vi.mock('./Review', () => ({
  Review: ({ onChangeSources }: { onChangeSources: () => void }) => (
    <button type="button" onClick={onChangeSources}>
      Change apps or keys
    </button>
  ),
}))
vi.mock('./RunViews', () => ({
  Scanning: () => <p>Scanning the apps</p>,
  Running: () => null,
  Report: () => null,
}))
vi.mock('./SourcesForm', () => ({
  // Scan and plan a dry run: the server answers with a new run, scanning.
  SourcesForm: () => {
    const qc = useQueryClient()
    return (
      <button type="button" onClick={() => qc.setQueryData(['migrate', 'latest'], scanning)}>
        Scan and plan a dry run
      </button>
    )
  },
}))

describe('Import review (137 W1-7)', () => {
  it('moves on to the scan started from "Change apps or keys"', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const root = createRootRoute({ component: ImportPage })
    const router = createRouter({
      routeTree: root,
      history: createMemoryHistory({ initialEntries: ['/import'] }),
    })
    // Drawn whole before the test looks (router matched, data cached), so no
    // first lookup races testing-library's 1 s default on a busy CI worker.
    await router.load()
    qc.setQueryData(['migrate', 'latest'], planned)
    qc.setQueryData(['setup'], { completed: true })
    render(
      <QueryClientProvider client={qc}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Change apps or keys' }))
    await userEvent.click(screen.getByRole('button', { name: 'Scan and plan a dry run' }))
    expect(await screen.findByText('Scanning the apps')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Scan and plan a dry run' })).toBeNull()
  })
})
