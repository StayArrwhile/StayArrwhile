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
  // Add all: what was asked for, the stops, and its job as it stands.
  addAlls: [] as unknown[],
  stops: [] as number[],
  adding: [] as unknown[],
  job: {
    id: 90,
    kind: 'found_add_all',
    label: 'Add all sure matches from disk',
    status: 'running',
    progress: 0,
    message: 'Adding 1 of 1 · The Northern Arc',
    trigger: 'manual',
    attempts: 1,
    createdAt: 1,
    startedAt: 1,
    finishedAt: 0,
  },
}))

vi.mock('@/api/queries', async (orig) => {
  const rq = await import('@tanstack/react-query')
  return {
    ...(await orig<typeof import('@/api/queries')>()),
    jobQuery: (id: number) =>
      rq.queryOptions({
        queryKey: ['job', id],
        enabled: id > 0,
        queryFn: () => Promise.resolve(server.job),
      }),
  }
})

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
  addAll: true,
}
// Item 155: an album folder put straight into the music folder.
const albumFolder: FoundItem = {
  ...artistFolder,
  id: 8,
  path: '/media/music/2022 - Glass Weather',
  name: '2022 - Glass Weather',
  files: 8,
  note: 'This looks like an album: Glass Weather (2022), The Northern Arc. Add adds the artist and keeps these files where they are.',
  addAll: false,
}
// Add all looked this one up, and MusicBrainz couldn't settle it.
const unsureFolder: FoundItem = {
  ...artistFolder,
  id: 9,
  path: '/media/music/Saltmarsh',
  name: 'Saltmarsh',
  title: 'Saltmarsh',
  note: 'Not added: MusicBrainz has 2 artists called "Saltmarsh". Use Match to… and pick the artist from MusicBrainz.',
  addAll: false,
}
const list: FoundList = {
  mode: 'ask',
  newCount: 3,
  items: [artistFolder, albumFolder, unsureFolder],
  adding: [],
} as unknown as FoundList

vi.mock('@/api/found', async () => {
  const rq = await import('@tanstack/react-query')
  return {
    foundQuery: rq.queryOptions({
      queryKey: ['found', 'list'],
      queryFn: () => Promise.resolve({ ...list, adding: server.adding }),
    }),
    useAddAllFound: () =>
      rq.useMutation({
        mutationFn: (v: unknown) => {
          server.addAlls.push(v)
          return Promise.resolve({ kind: 'music', job: server.job })
        },
      }),
    useStopAddAll: () =>
      rq.useMutation({
        mutationFn: (id: number) => {
          server.stops.push(id)
          return Promise.resolve(undefined)
        },
      }),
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
  server.addAlls = []
  server.stops = []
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

describe('Found on disk: Add all sure matches', () => {
  it('says how many it adds and leaves, follows the choice, and can be stopped', async () => {
    server.adding = []
    await show()
    const music = screen.getByRole('region', { name: 'Music' })
    await userEvent.click(within(music).getByRole('button', { name: 'Add all sure matches (1)' }))
    const sheet = await screen.findByRole('dialog', { name: 'Add the sure artist folders?' })
    expect(sheet).toHaveTextContent(
      'looks this artist folder up on MusicBrainz, one a second (about a minute)',
    )
    expect(sheet).toHaveTextContent('2 others stay listed as they are: album folders, Various Artists')
    // Not now has the focus: nothing starts by a stray Enter.
    expect(within(sheet).getByRole('button', { name: 'Not now' })).toHaveFocus()
    await userEvent.selectOptions(within(sheet).getByLabelText('Follow'), 'all')
    await userEvent.click(within(sheet).getByRole('button', { name: 'Look up and add 1' }))
    await waitFor(() => expect(server.addAlls).toEqual([{ kind: 'music', monitor: 'all' }]))
    expect(await within(music).findByText('◐ Adding 1 of 1 · The Northern Arc')).toBeInTheDocument()
    await userEvent.click(within(music).getByRole('button', { name: 'Stop' }))
    await waitFor(() => expect(server.stops).toEqual([90]))
    expect(within(music).getByRole('button', { name: 'Stopping after this one…' })).toBeDisabled()
  })

  it('shows an Add all already under way after a reload, with its Stop', async () => {
    server.adding = [{ kind: 'music', job: server.job }]
    await show()
    const music = screen.getByRole('region', { name: 'Music' })
    expect(await within(music).findByText('◐ Adding 1 of 1 · The Northern Arc')).toBeInTheDocument()
    expect(within(music).getByRole('button', { name: 'Stop' })).toBeInTheDocument()
    expect(within(music).queryByRole('button', { name: /Add all sure matches/ })).toBeNull()
    server.adding = []
  })

  it('marks a folder MusicBrainz couldn’t settle as not sure, in words', async () => {
    server.adding = []
    await show()
    const row = screen.getByRole('article', { name: 'Saltmarsh' })
    expect(row).toHaveTextContent('Not sure')
    expect(row).toHaveTextContent('Not added: MusicBrainz has 2 artists called "Saltmarsh".')
  })
})
