import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { BulkFilter, BulkRequest, BulkResult } from '@/api/bulk'
import { BulkDialog } from './BulkSelect'
import type { Selection } from './selection'

// A stand-in server: each plan asked for, and a way to hold one back.
const server = vi.hoisted(() => ({
  plans: [] as BulkRequest[],
  hold: null as null | Promise<void>,
}))

vi.mock('@/api/bulk', async () => {
  const rq = await import('@tanstack/react-query')
  const plan = (r: BulkRequest) =>
    ({
      changes: 12,
      question: 'Remove 12 films and their files?',
      detail: 'Their files go to the recycle bin.',
      sample: ['Northlight'],
      more: 11,
      skipped: [],
      confirmLabel: r.change.action === 'rootFolder' ? 'Move 12 films' : 'Remove 12 films',
      cost:
        r.change.action === 'rootFolder' ? 'Copies 1.2 TB to another disk: about 3.4 hours at 100 MB/s.' : '',
      typeToConfirm: r.change.deleteFiles || r.change.action === 'rootFolder' ? '12' : '',
    }) as unknown as BulkResult
  return {
    useBulkPlan: () =>
      rq.useMutation({
        mutationFn: async (r: BulkRequest) => {
          server.plans.push(r)
          if (server.hold) await server.hold
          return plan(r)
        },
      }),
    useBulkRun: () => rq.useMutation({ mutationFn: () => Promise.resolve({} as BulkResult) }),
    useBulkUndo: () => rq.useMutation({ mutationFn: () => Promise.resolve({} as BulkResult) }),
  }
})

// Item 104: the root folders to move to (a film's two, a series' one).
vi.mock('@/api/films', async (importOriginal) => {
  const rq = await import('@tanstack/react-query')
  const real = await importOriginal<typeof import('@/api/films')>()
  const folder = (id: number, path: string, kind: string) => ({
    id,
    path,
    kind,
    exists: true,
    writable: true,
    freeBytes: 2e12,
    totalBytes: 4e12,
    problem: '',
    itemCount: 0,
    usedBytes: 0,
  })
  return {
    ...real,
    rootFoldersQuery: rq.queryOptions({
      queryKey: ['test', 'roots'],
      queryFn: () =>
        Promise.resolve([
          folder(1, '/media/films', 'film'),
          folder(2, '/mnt/films2', 'film'),
          folder(3, '/media/series', 'tv'),
        ]),
    }),
  }
})

const sel = { all: true, count: 12, ids: () => [] } as unknown as Selection

describe('the bulk confirm (138 W2-3)', () => {
  it('keeps its plan and the "Type 12" box while the page draws again', async () => {
    const qc = new QueryClient()
    const dialog = (filter: BulkFilter) => (
      <QueryClientProvider client={qc}>
        <BulkDialog
          kind="film"
          sel={sel}
          filter={filter}
          action="delete"
          onClose={() => {}}
          onDone={() => {}}
        />
      </QueryClientProvider>
    )
    const { rerender } = render(dialog({ search: '' }))
    await userEvent.click(screen.getByRole('switch', { name: /recycle bin/i }))
    const box = await screen.findByRole('textbox', { name: 'Type 12 to remove them and their files' })
    await userEvent.type(box, '1')
    const asked = server.plans.length

    // The shell's clock ticks: the page draws again with an equal, new filter object.
    rerender(dialog({ search: '' }))
    expect(server.plans.length).toBe(asked)
    expect(screen.getByRole('textbox', { name: /Type 12/ })).toBe(box)

    // A real change of filter asks again, and the last plan stays while it is worked out.
    let release = () => {}
    server.hold = new Promise<void>((r) => (release = r))
    rerender(dialog({ search: 'north' }))
    await act(async () => {})
    expect(server.plans.length).toBe(asked + 1)
    expect(screen.getByRole('textbox', { name: /Type 12/ })).toBe(box)
    expect(screen.getByRole('button', { name: 'Remove 12 films' })).toHaveProperty('disabled', true)
    await act(async () => release())
    server.hold = null
  })
})

describe('moving titles to another root folder (item 104)', () => {
  it("lists the kind's root folders, says what the move costs, and asks for the count typed", async () => {
    server.plans = []
    const qc = new QueryClient()
    render(
      <QueryClientProvider client={qc}>
        <BulkDialog
          kind="film"
          sel={sel}
          filter={{ search: '' }}
          action="rootFolder"
          onClose={() => {}}
          onDone={() => {}}
        />
      </QueryClientProvider>,
    )
    expect(screen.getByText('Pick a root folder to see what moving them takes.')).toBeTruthy()
    const to = await screen.findByRole('combobox', { name: 'Move them to' })
    await screen.findByRole('option', { name: /^\/mnt\/films2 · .* free$/ })
    expect(screen.queryByRole('option', { name: /\/media\/series/ })).toBeNull()
    expect(server.plans).toHaveLength(0)

    await userEvent.selectOptions(to, '2')
    await screen.findByText('Copies 1.2 TB to another disk: about 3.4 hours at 100 MB/s.')
    expect(server.plans.at(-1)?.change).toEqual({ action: 'rootFolder', rootFolderId: 2 })
    const move = screen.getByRole('button', { name: 'Move 12 films' })
    expect(move).toHaveProperty('disabled', true)
    await userEvent.type(screen.getByRole('textbox', { name: 'Type 12 to move them and their files' }), '12')
    expect(move).toHaveProperty('disabled', false)
  })
})
