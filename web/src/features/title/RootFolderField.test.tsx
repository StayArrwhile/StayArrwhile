import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { BulkRequest, BulkResult } from '@/api/bulk'
import { RootFolderField } from './RootFolderField'

// A stand-in server: every dry run asked for.
const server = vi.hoisted(() => ({ plans: [] as BulkRequest[] }))

vi.mock('@/api/bulk', async () => {
  const rq = await import('@tanstack/react-query')
  return {
    useBulkPlan: () =>
      rq.useMutation({
        mutationFn: (r: BulkRequest) => {
          server.plans.push(r)
          return Promise.resolve({
            changes: 1,
            question: 'Move Northlight (2024) to /mnt/films2?',
            cost: 'Copies 8.4 GB to another disk: about 1.4 minutes at 100 MB/s.',
            detail: 'Its files are copied, then deleted here.',
            skipped: [],
            sample: [],
            more: 0,
          } as unknown as BulkResult)
        },
      }),
  }
})

vi.mock('@/api/films', async () => {
  const rq = await import('@tanstack/react-query')
  const folder = (id: number, path: string, kind: string) => ({
    id,
    path,
    kind,
    exists: true,
    freeBytes: 2e12,
  })
  return {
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

function Field({ movingTo }: { movingTo?: string }) {
  const [v, setV] = useState(1)
  return <RootFolderField kind="film" id={9} current={1} movingTo={movingTo} value={v} onChange={setV} />
}

const show = (movingTo?: string) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Field movingTo={movingTo} />
    </QueryClientProvider>,
  )

describe("a title's root folder in Edit (item 104)", () => {
  it('says what moving it takes before Save, from the server', async () => {
    server.plans = []
    show()
    const box = await screen.findByRole('combobox', { name: /Root folder/ })
    expect(box).toHaveValue('1')
    expect(server.plans).toHaveLength(0)
    await userEvent.selectOptions(box, '2')
    await screen.findByText('Copies 8.4 GB to another disk: about 1.4 minutes at 100 MB/s.')
    expect(server.plans).toEqual([
      { kind: 'film', ids: [9], change: { action: 'rootFolder', rootFolderId: 2 } },
    ])
    expect(screen.getByText(/Saving starts the move; it can't be undone/)).toBeTruthy()
    // Back to its own folder: nothing to say.
    await userEvent.selectOptions(box, '1')
    expect(screen.queryByText(/Copies 8.4 GB/)).toBeNull()
  })

  it('while it moves, says where to and offers no other folder', () => {
    show('/mnt/films2')
    expect(screen.getByRole('status')).toHaveTextContent('Moving to /mnt/films2')
    expect(screen.queryByRole('combobox')).toBeNull()
  })
})
