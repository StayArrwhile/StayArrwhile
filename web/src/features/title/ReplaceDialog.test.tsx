import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { ReplaceTarget } from '@/api/fit'
import { ReplaceDialog } from './ReplaceDialog'

// A stand-in server: the replace search (a 1080p BluRay fits only when one
// step down is allowed), and the grabs. The file's resolution and how far
// one step down goes are what the server says (resolution 0: not known);
// decisions, when set, are what every search answers; grabError fails the
// next grab.
const server = vi.hoisted(() => ({
  searches: [] as boolean[],
  grabs: [] as Array<{ guid: string; indexerId?: number; lower: boolean }>,
  resolution: 2160,
  lowerTo: 1080,
  recycleDays: 7,
  decisions: undefined as unknown[] | undefined,
  grabError: false,
  // failLower fails every search with the switch on (a network or server
  // error).
  failLower: false,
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
  replace: true,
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
          if (lower && server.failLower) return Promise.reject(new Error('The indexers didn’t answer'))
          const held = {
            ...bluray,
            recommended: false,
            rejections: [{ code: 'lower_than_file', message: "1080p is lower than your file's 2160p" }],
          }
          return {
            label: '',
            lower,
            decisions: server.decisions ?? [lower ? bluray : held],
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
        mutationFn: (b: { guid: string; indexerId?: number; lower: boolean }) => {
          server.grabs.push(b)
          if (server.grabError) {
            server.grabError = false
            return Promise.reject(
              new Error('This release is no longer in the search results. Run the search again.'),
            )
          }
          return Promise.resolve({})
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
      queryFn: () =>
        Promise.resolve([
          { id: 18, name: 'WEBDL-2160p', resolution: 2160 },
          { id: 0, name: 'Unknown', resolution: 0 },
        ]),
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
    // The grab says which answer the copy was picked from (the switch on).
    expect(server.grabs).toEqual([{ guid: 'g-bluray', indexerId: 1, lower: true }])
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

describe('Replace with a copy that fits: what it offers', () => {
  it('measures lower against this file’s own quality, whatever the search says of others', async () => {
    // An episode of a series whose other file that doesn't fit is 720p.
    server.resolution = 720
    server.lowerTo = 480
    server.decisions = [{ ...bluray, candidate: { ...bluray.candidate, guid: 'g-1080' } }]
    render(
      wrap(
        <ReplaceDialog
          target={{ kind: 'series', id: 1, episodeId: 3 }}
          name="Undertow S01E03"
          file={{ ...file, fit: null }}
          onClose={() => {}}
        />,
      ),
    )
    expect(await screen.findByText('A lower quality: 1080p instead of 2160p')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Replace with this lower-quality copy' })).toBeTruthy()
    server.resolution = 2160
    server.lowerTo = 1080
    server.decisions = undefined
  })

  it('never picks a release the search didn’t take as a copy that fits', async () => {
    server.decisions = [{ ...bluray, replace: false }]
    render(
      wrap(
        <ReplaceDialog
          target={{ kind: 'film', id: 3 }}
          name="Northlight (2024)"
          file={file}
          onClose={() => {}}
        />,
      ),
    )
    expect(await screen.findByText(/Nothing that fits was found/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Nothing to grab' })).toHaveProperty('disabled', true)
    server.decisions = undefined
  })

  it('says it is searching, and offers Search again when the grab is refused', async () => {
    server.decisions = [bluray]
    server.grabError = true
    render(
      wrap(
        <ReplaceDialog
          target={{ kind: 'film', id: 4 }}
          name="Northlight (2024)"
          file={file}
          onClose={() => {}}
        />,
      ),
    )
    expect(screen.getByRole('button', { name: 'Searching…' })).toHaveProperty('disabled', true)
    await userEvent.click(await screen.findByRole('button', { name: 'Replace with this lower-quality copy' }))
    expect(await screen.findByText(/Run the search again/)).toBeTruthy()
    const before = server.searches.length
    await userEvent.click(screen.getByRole('button', { name: 'Search again' }))
    await waitFor(() => expect(server.searches.length).toBeGreaterThan(before))
    expect(screen.queryByText(/Run the search again/)).toBeNull()
    server.decisions = undefined
  })

  it('searches again once, as the switch stands, and grabs from the answer it shows', async () => {
    // With the switch on, a search with it off as well would race the shown
    // one for the server's replace search (both used to run).
    server.searches = []
    server.grabs = []
    const onClose = vi.fn()
    render(
      wrap(
        <ReplaceDialog
          target={{ kind: 'film', id: 6 }}
          name="Northlight (2024)"
          file={file}
          onClose={onClose}
        />,
      ),
    )
    expect(await screen.findByText(/Nothing that fits was found/)).toBeTruthy()
    await userEvent.click(screen.getByRole('switch', { name: /Allow one step down, to 1080p/ }))
    server.grabError = true
    await userEvent.click(await screen.findByRole('button', { name: 'Replace with this lower-quality copy' }))
    expect(await screen.findByText(/Run the search again/)).toBeTruthy()
    expect(server.searches).toEqual([false, true])
    await userEvent.click(screen.getByRole('button', { name: 'Search again' }))
    await waitFor(() => expect(server.searches).toEqual([false, true, true]))
    await userEvent.click(await screen.findByRole('button', { name: 'Replace with this lower-quality copy' }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(server.grabs).toEqual([
      { guid: 'g-bluray', indexerId: 1, lower: true },
      { guid: 'g-bluray', indexerId: 1, lower: true },
    ])
    // A while later, nothing else was searched.
    await new Promise((r) => setTimeout(r, 50))
    expect(server.searches).toEqual([false, true, true])
  })

  it('keeps the switch, and how far it goes, when the search it started fails', async () => {
    // The file's quality isn't in the list, so its resolution is the server's.
    server.failLower = true
    render(
      wrap(
        <ReplaceDialog
          target={{ kind: 'film', id: 7 }}
          name="Northlight (2024)"
          file={{ ...file, quality: 'Remux-2160p' }}
          onClose={() => {}}
        />,
      ),
    )
    await userEvent.click(await screen.findByRole('switch', { name: /Allow one step down, to 1080p/ }))
    expect(await screen.findByText(/The indexers didn’t answer/)).toBeTruthy()
    const sw = screen.getByRole('switch', { name: /Allow one step down, to 1080p/ })
    expect(sw.getAttribute('aria-checked')).toBe('true')
    expect(screen.getByText(/a copy may be 1080p instead of 2160p, never lower/)).toBeTruthy()
    // Off again, the search at the file's own resolution answers.
    server.failLower = false
    await userEvent.click(sw)
    expect(await screen.findByText(/Nothing that fits was found/)).toBeTruthy()
  })

  it('gives a next step when nothing fits and there is no step down', async () => {
    server.lowerTo = 0
    server.decisions = []
    render(
      wrap(
        <ReplaceDialog
          target={{ kind: 'film', id: 5 }}
          name="Northlight (2024)"
          file={file}
          onClose={() => {}}
        />,
      ),
    )
    expect(
      await screen.findByText(
        /keep this file as it is \(Keep this file\), or move the title to a profile it fits/,
      ),
    ).toBeTruthy()
    server.lowerTo = 1080
    server.decisions = undefined
  })
})
