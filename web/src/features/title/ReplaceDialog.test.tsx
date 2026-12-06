import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { FitReplaceInput, ReplaceTarget } from '@/api/fit'
import { ReplaceManyDialog } from '@/features/library/ReplaceMany'
import { ReplaceDialog } from './ReplaceDialog'

// A stand-in server: the replace search (a 1080p BluRay fits only when a
// lower quality is allowed), the grabs and the plans asked for.
const server = vi.hoisted(() => ({
  searches: [] as boolean[],
  grabs: [] as Array<{ guid: string }>,
  plans: [] as FitReplaceInput[],
}))

const bluray = {
  candidate: {
    guid: 'g-bluray',
    title: 'Northlight.2024.1080p.BluRay.x264-SPARKS',
    size: 7.5e9,
    indexer: 'Lighthouse',
    indexerId: 1,
  },
  quality: { id: 7, name: 'Bluray-1080p', source: 'bluray', resolution: 1080, modifier: '' },
  recommended: true,
  rejections: [] as Array<{ code: string; message: string }>,
}

vi.mock('@/api/fit', async () => {
  const rq = await import('@tanstack/react-query')
  return {
    replaceSearchQuery: (_t: ReplaceTarget, lower: boolean) =>
      rq.queryOptions({
        queryKey: ['fit', 'replace', lower],
        queryFn: () => {
          server.searches.push(lower)
          const held = {
            ...bluray,
            recommended: false,
            rejections: [{ code: 'lower_than_file', message: "1080p is lower than your file's 2160p" }],
          }
          return {
            label: '',
            decisions: [lower ? bluray : held],
            replace: { lower, recycleBin: '/media/_recycle', recycleDays: 7 },
          }
        },
      }),
    useReplaceGrab: () =>
      rq.useMutation({
        mutationFn: (b: { guid: string }) => {
          server.grabs.push(b)
          return Promise.resolve({})
        },
      }),
    useReplaceMisfits: () =>
      rq.useMutation({
        mutationFn: (b: FitReplaceInput) => {
          server.plans.push(b)
          return Promise.resolve({
            files: 2,
            titles: 2,
            size: 84.8e9,
            skipped: { kept: 1 },
            recycleBin: '/media/_recycle',
            recycleDays: 7,
            asked: b.dryRun ? 0 : 2,
            summary: b.lower
              ? 'Looks for the best copy that fits for 2 files. With a lower quality allowed, up to 2 may go lower: 2 from 2160p to 1080p.'
              : 'Looks for the best copy that fits for 2 files (84.8 GB now), at each file’s own resolution.',
          })
        },
      }),
  }
})

vi.mock('@/api/films', async (importOriginal) => {
  const rq = await import('@tanstack/react-query')
  const real = await importOriginal<typeof import('@/api/films')>()
  return {
    ...real,
    qualitiesQuery: rq.queryOptions({
      queryKey: ['qualities'],
      queryFn: () => Promise.resolve([{ id: 18, name: 'WEBDL-2160p', resolution: 2160 }]),
    }),
  }
})

function wrap(children: ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>
}

const file = {
  quality: 'WEBDL-2160p',
  size: 42.39e9,
  fit: {
    reasons: [{ code: 'cf_score_below_min' as const, text: 'Your “Upscaled” format scores it -10000' }],
    checkedAt: 1,
    kept: false,
    searchedAt: 0,
    searchNote: '',
  },
}

describe('Replace with a copy that fits (the title page)', () => {
  it('stays at the file’s resolution until a lower quality is allowed, then says it is lower', async () => {
    const onClose = vi.fn()
    render(
      wrap(
        <ReplaceDialog
          target={{ kind: 'film', id: 1 }}
          name="Northlight (2024)"
          file={file}
          onClose={onClose}
        />,
      ),
    )
    expect(await screen.findByText(/Nothing that fits was found/)).toBeTruthy()
    expect(screen.getByText(/1080p is lower than your file's 2160p/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Nothing to grab' })).toHaveProperty('disabled', true)
    // Cancel has the focus.
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Cancel' }))

    await userEvent.click(screen.getByRole('switch', { name: /Allow a lower quality/ }))
    expect(await screen.findByText('Northlight.2024.1080p.BluRay.x264-SPARKS')).toBeTruthy()
    expect(screen.getByText(/34.9 GB smaller than your file/)).toBeTruthy()
    expect(screen.getByText('A lower quality: 1080p instead of 2160p')).toBeTruthy()
    expect(screen.getByText(/recycle bin \(\/media\/_recycle\) for 7 days/)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Replace with this lower-quality copy' }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(server.grabs).toEqual([{ guid: 'g-bluray', indexerId: 1 }])
    expect(server.searches).toEqual([false, true])
  })
})

describe('Replace with copies that fit (many)', () => {
  it('plans first, says how far a lower quality goes, then asks', async () => {
    render(wrap(<ReplaceManyDialog target={{ kind: 'film', ids: [1, 2] }} onClose={() => {}} />))
    expect(await screen.findByText(/at each file’s own resolution/)).toBeTruthy()
    expect(server.plans.at(-1)).toMatchObject({ kind: 'film', ids: [1, 2], dryRun: true, lower: false })
    await userEvent.click(screen.getByRole('switch', { name: /Allow a lower quality/ }))
    expect(await screen.findByText(/up to 2 may go lower: 2 from 2160p to 1080p/)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Replace 2' }))
    expect(await screen.findByText(/Looking for a copy that fits for 2 files/)).toBeTruthy()
    expect(server.plans.at(-1)).toMatchObject({ kind: 'film', ids: [1, 2], lower: true })
    expect(server.plans.at(-1)?.dryRun).toBeUndefined()
  })
})
