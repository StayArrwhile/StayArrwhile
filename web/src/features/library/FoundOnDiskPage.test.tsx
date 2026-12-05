import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { AddFound, FoundItem, FoundList } from '@/api/found'
import { FoundOnDiskPage } from './FoundOnDiskPage'

// A stand-in server: the folders found, MusicBrainz's artists, and every add asked for.
const server = vi.hoisted(() => ({
  adds: [] as unknown[],
  lookups: [] as string[],
}))

const artistFolder: FoundItem = {
  id: 7,
  kind: 'music',
  path: '/media/music/The Northern Arc',
  loose: false,
  name: 'The Northern Arc',
  title: 'The Northern Arc',
  year: 0,
  quality: '',
  size: 900_000_000,
  files: 28,
  status: 'new',
  note: '',
  foundAt: 1,
  matchTmdbId: 0,
  matchTitle: '',
  matchYear: 0,
  matchPoster: '',
  confidence: 0,
  canAdd: true,
}
// Item 155: an album folder put straight into the music folder.
const albumFolder: FoundItem = {
  ...artistFolder,
  id: 8,
  path: '/media/music/2022 - Glass Weather',
  name: '2022 - Glass Weather',
  files: 8,
  note: 'This looks like an album: Glass Weather (2022), The Northern Arc. Add adds the artist and keeps these files where they are.',
}
const list: FoundList = {
  mode: 'ask',
  newCount: 2,
  items: [artistFolder, albumFolder],
} as unknown as FoundList

vi.mock('@/api/found', async () => {
  const rq = await import('@tanstack/react-query')
  return {
    foundQuery: rq.queryOptions({ queryKey: ['found', 'list'], queryFn: () => Promise.resolve(list) }),
    useAddFound: () =>
      rq.useMutation({
        mutationFn: (v: AddFound) => {
          server.adds.push(v)
          return Promise.resolve({
            kind: 'artist',
            id: 41,
            title: 'The Northern Arc',
            path: artistFolder.path,
            linked: 18,
            unlinked: 10,
            moved: false,
            summary: 'Added The Northern Arc from disk · 2 album folders matched (18 files)',
          })
        },
      }),
    useIgnoreFound: () => rq.useMutation({ mutationFn: () => Promise.resolve({}) }),
    useLookNow: () => rq.useMutation({ mutationFn: () => Promise.resolve({}) }),
  }
})

vi.mock('@/api/music', async () => {
  const rq = await import('@tanstack/react-query')
  return {
    lookupArtistsQuery: (term: string) =>
      rq.queryOptions({
        queryKey: ['music', 'lookup', term],
        queryFn: () => {
          server.lookups.push(term)
          return Promise.resolve([
            {
              mbid: 'mb-arc-bristol',
              name: 'The Northern Arc',
              sortName: 'Northern Arc, The',
              type: 'Group',
              country: 'GB',
              disambiguation: 'Bristol band',
              begin: '1998',
              genres: [],
              score: 100,
            },
            {
              mbid: 'mb-arc-oslo',
              name: 'The Northern Arc',
              sortName: 'Northern Arc, The',
              type: 'Person',
              country: 'NO',
              disambiguation: '',
              begin: '',
              genres: [],
              score: 90,
              artistId: 12,
            },
          ])
        },
      }),
  }
})

async function show() {
  server.adds = []
  server.lookups = []
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createRouter({
    routeTree: createRootRoute({ component: FoundOnDiskPage }),
    history: createMemoryHistory({ initialEntries: ['/library/found'] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={qc}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return screen.findByRole('article', { name: 'The Northern Arc' })
}

describe('Found on disk: an artist folder (item 105)', () => {
  it('adds it by its name, following the albums picked, and opens the artist', async () => {
    const row = await show()
    expect(row).not.toHaveTextContent('added from Music')
    expect(row).toHaveTextContent('Matched by name when added')
    await userEvent.selectOptions(within(row).getByLabelText('Follow'), 'all')
    await userEvent.click(within(row).getByRole('button', { name: 'Add The Northern Arc' }))
    await waitFor(() => expect(server.adds).toEqual([{ id: 7, monitor: 'all' }]))
    const done = await screen.findByRole('link', { name: 'Open The Northern Arc' })
    expect(done.getAttribute('href')).toBe('/music/41')
  })

  it('Match to… searches MusicBrainz and adds the artist picked, never one already in the library', async () => {
    const row = await show()
    await userEvent.click(within(row).getByRole('button', { name: 'Match to…' }))
    const sheet = await screen.findByRole('dialog', { name: 'Match The Northern Arc' })
    expect(within(sheet).getByLabelText('Search MusicBrainz for the artist')).toHaveValue('The Northern Arc')
    await within(sheet).findByText('Group · GB · since 1998 · Bristol band')
    expect(server.lookups).toEqual(['The Northern Arc'])
    // The Oslo one is already in the library: no Add for it.
    expect(within(sheet).getAllByRole('button', { name: /Add as this/ })).toHaveLength(1)
    expect(sheet).toHaveTextContent('In the library')
    await userEvent.click(within(sheet).getByRole('button', { name: 'Add as this (The Northern Arc)' }))
    await waitFor(() => expect(server.adds).toEqual([{ id: 7, mbid: 'mb-arc-bristol', monitor: 'existing' }]))
  })
})

describe('Found on disk: an album folder in the music folder (item 155)', () => {
  it('says it looks like an album, and whose', async () => {
    await show()
    const row = screen.getByRole('article', { name: '2022 - Glass Weather' })
    expect(row).toHaveTextContent('This looks like an album: Glass Weather (2022), The Northern Arc.')
    expect(row).not.toHaveTextContent('The artist MusicBrainz has by this name')
    // An artist's folder keeps its own line.
    expect(screen.getByRole('article', { name: 'The Northern Arc' })).toHaveTextContent(
      'The artist MusicBrainz has by this name',
    )
  })
})
