import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { ReplaceTarget } from '@/api/fit'
import { ReplaceDialog } from './ReplaceDialog'

// A stand-in server: the replace search (a 1080p BluRay fits only when one
// step down is allowed), and the grabs. The file's resolution and how far
// one step down goes are what the server says (resolution 0: not known).
const server = vi.hoisted(() => ({
  searches: [] as boolean[],
  grabs: [] as Array<{ guid: string }>,
  resolution: 2160,
  lowerTo: 1080,
  recycleDays: 7,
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
            replace: {
              lower,
              resolution: server.resolution,
              lowerTo: server.lowerTo,
              recycleBin: '/media/_recycle',
              recycleDays: server.recycleDays,
            },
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

    await userEvent.click(screen.getByRole('switch', { name: /Allow one step down, to 1080p/ }))
    expect(screen.getByText(/a copy may be 1080p instead of 2160p, never lower/)).toBeTruthy()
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

describe('Replace with a copy that fits: no step down to offer', () => {
  it('offers no lower quality when the file’s resolution isn’t known, and says to check the copy', async () => {
    server.resolution = 0
    server.lowerTo = 0
    server.recycleDays = 0
    render(
      wrap(
        <ReplaceDialog
          target={{ kind: 'film', id: 2 }}
          name="Northlight (2024)"
          file={{ ...file, quality: 'Unknown' }}
          onClose={() => {}}
        />,
      ),
    )
    expect(await screen.findByText(/resolution isn't known/)).toBeTruthy()
    expect(screen.queryByRole('switch')).toBeNull()
    server.resolution = 2160
    server.lowerTo = 1080
    server.recycleDays = 7
  })
})
