import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { InboxItem, InboxList } from '@/api/inbox'
import { MusicInboxPage } from './MusicInboxPage'

// A stand-in server: the inbox as it stands, and what was asked of it.
const server = vi.hoisted(() => ({
  list: { mode: 'ask', items: [] } as unknown,
  files: [] as unknown[],
  ignores: [] as unknown[],
  undos: [] as number[],
  sure: 0,
}))

const base: InboxItem = {
  id: 1,
  rootFolderId: 4,
  path: '/media/music/_inbox/Glass Weather',
  name: 'Glass Weather',
  loose: false,
  files: 8,
  size: 412_000_000,
  state: 'sure',
  note: '8 of 8 tracks match Glass Weather (2022) by The Northern Arc, 100% sure.',
  artist: 'The Northern Arc',
  album: 'Glass Weather',
  year: 2022,
  from: 'tags',
  guesses: [],
  plan: {
    artistMbid: 'a1',
    artist: 'The Northern Arc',
    artistFolder: '/media/music/The Northern Arc',
    newArtist: true,
    groupMbid: 'g1',
    album: 'Glass Weather',
    year: 2022,
    releaseMbid: 'r1',
    release: '2022 · GB · CD',
    moves: [
      {
        from: '/media/music/_inbox/Glass Weather/01 Barometer.flac',
        to: '/media/music/The Northern Arc/Glass Weather (2022)/01 - Barometer Falling.flac',
        disc: 1,
        track: 1,
        title: 'Barometer Falling',
      },
    ],
    left: [],
    tracks: 1,
    complete: true,
    problems: [],
  },
  foundAt: 1,
  lookedAt: 2,
}
const unsure: InboxItem = {
  ...base,
  id: 2,
  name: 'Saltmarsh - Salt Songs',
  path: '/media/music/_inbox/Saltmarsh - Salt Songs',
  state: 'unsure',
  note: '2 albums fit about as well.',
  plan: undefined,
  guesses: [
    {
      artistMbid: 'a301',
      artist: 'Saltmarsh',
      groupMbid: 'g301',
      album: 'Salt Songs',
      year: 2019,
      releaseMbid: 'r301',
      release: 'GB',
      confidence: 100,
      matched: 4,
      tracks: 4,
      clears: false,
      compilation: false,
      why: '4 of 4 tracks match Salt Songs (2019) by Saltmarsh (Group, GB)',
    },
    {
      artistMbid: 'a302',
      artist: 'Saltmarsh',
      groupMbid: 'g302',
      album: 'Salt Songs',
      year: 2019,
      releaseMbid: 'r302',
      release: 'NZ',
      confidence: 100,
      matched: 4,
      tracks: 4,
      clears: false,
      compilation: false,
      why: '4 of 4 tracks match Salt Songs (2019) by Saltmarsh (Person, NZ)',
    },
  ],
}
const filed: InboxItem = {
  ...base,
  id: 3,
  name: 'Tidewater',
  state: 'filed',
  note: 'Filed The Northern Arc · Tidewater (8 tracks) from the inbox',
}

vi.mock('@/api/inbox', async () => {
  const rq = await import('@tanstack/react-query')
  const job = {
    id: 77,
    kind: 'music_inbox_file',
    label: '',
    status: 'queued',
    progress: 0,
    message: '',
    trigger: 'manual',
    attempts: 0,
    createdAt: 1,
    startedAt: 0,
    finishedAt: 0,
  }
  return {
    inboxQuery: rq.queryOptions({
      queryKey: ['inbox', 'list'],
      queryFn: () => Promise.resolve(server.list as InboxList),
    }),
    useInboxLook: () => rq.useMutation({ mutationFn: () => Promise.resolve(job) }),
    useFileSureFromInbox: () =>
      rq.useMutation({
        mutationFn: () => {
          server.sure++
          return Promise.resolve(job)
        },
      }),
    useFileFromInbox: () =>
      rq.useMutation({
        mutationFn: (v: unknown) => {
          server.files.push(v)
          return Promise.resolve(job)
        },
      }),
    useIgnoreInInbox: () =>
      rq.useMutation({
        mutationFn: (v: unknown) => {
          server.ignores.push(v)
          return Promise.resolve(base)
        },
      }),
    useUndoInboxFiling: () =>
      rq.useMutation({
        mutationFn: (id: number) => {
          server.undos.push(id)
          return Promise.resolve({ summary: 'Undone: its 8 files are back in the inbox.' })
        },
      }),
  }
})

async function show(list: unknown) {
  server.list = list
  server.files = []
  server.ignores = []
  server.undos = []
  server.sure = 0
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createRouter({
    routeTree: createRootRoute({ component: MusicInboxPage }),
    history: createMemoryHistory({ initialEntries: ['/music/inbox'] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={qc}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return screen.findByRole('heading', { name: 'Music inbox', level: 1 })
}

describe('Music inbox', () => {
  it('says it is off, and offers no Look now', async () => {
    await show({ mode: 'off', items: [] })
    expect(await screen.findByText(/The music inbox is off/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Look now' })).toBeDisabled()
  })

  it('in Ask me, files a sure album, or all of them, and shows where its files go', async () => {
    await show({ mode: 'ask', items: [base, unsure, filed] })
    const needs = await screen.findByRole('region', { name: 'Needs you' })
    const row = within(needs).getByRole('article', { name: 'Glass Weather' })
    expect(row).toHaveTextContent('Sure')
    expect(within(row).getByText(/Where the files go \(1\)/)).toBeInTheDocument()
    expect(row).toHaveTextContent('Glass Weather (2022)/01 - Barometer Falling.flac')
    await userEvent.click(within(row).getByRole('button', { name: 'File it (Glass Weather)' }))
    await waitFor(() => expect(server.files).toEqual([{ id: 1 }]))
    await userEvent.click(screen.getByRole('button', { name: 'File all sure (1)' }))
    await waitFor(() => expect(server.sure).toBe(1))
  })

  it('offers each guess of an unsure album, and files the one picked', async () => {
    await show({ mode: 'ask', items: [unsure] })
    const row = await screen.findByRole('article', { name: 'Saltmarsh - Salt Songs' })
    expect(row).toHaveTextContent('Not sure')
    const guesses = within(row).getByRole('list', { name: 'What Saltmarsh - Salt Songs may be' })
    expect(within(guesses).getAllByRole('listitem')).toHaveLength(2)
    await userEvent.click(within(row).getAllByRole('button', { name: /^File as this/ })[1]!)
    await waitFor(() => expect(server.files).toEqual([{ id: 2, pick: 1 }]))
    await userEvent.click(within(row).getByRole('button', { name: 'Ignore Saltmarsh - Salt Songs' }))
    await waitFor(() => expect(server.ignores).toEqual([{ id: 2, ignore: true }]))
  })

  it('undoes a filed album, and says so', async () => {
    await show({ mode: 'automatic', items: [filed] })
    const section = await screen.findByRole('region', { name: 'Filed' })
    await userEvent.click(within(section).getByRole('button', { name: 'Undo (Tidewater)' }))
    await waitFor(() => expect(server.undos).toEqual([3]))
    expect(await within(section).findByText(/back in the inbox/)).toBeInTheDocument()
  })
})
