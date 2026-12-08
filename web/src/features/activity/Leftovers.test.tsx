import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { Leftovers as Found } from '@/api/leftovers'
import { Leftovers } from './Leftovers'

// A stand-in server: what the look found, and every removal asked for.
const server = vi.hoisted(() => ({
  found: null as unknown as Found,
  removes: [] as unknown[],
  looks: 0,
  answer: { removed: [] as unknown[], kept: [] as unknown[], freed: 3_000_000_000 },
}))

vi.mock('@/api/leftovers', async () => {
  const rq = await import('@tanstack/react-query')
  return {
    leftoversQuery: rq.queryOptions({
      queryKey: ['leftovers'],
      queryFn: () => Promise.resolve(structuredClone(server.found)),
    }),
    // As the real hook: the fresh look's answer becomes the list.
    useLookAgain: () => {
      const qc = rq.useQueryClient()
      return rq.useMutation({
        mutationFn: () => {
          server.looks++
          return Promise.resolve({ ...structuredClone(server.found), checkedAt: Date.now() })
        },
        onSuccess: (d: Found) => qc.setQueryData(['leftovers'], d),
      })
    },
    useRemoveLeftovers: () =>
      rq.useMutation({
        mutationFn: (v: unknown) => {
          server.removes.push(v)
          return Promise.resolve(structuredClone(server.answer))
        },
      }),
  }
})

const found: Found = {
  mode: 'ask',
  total: 3_400_000_000,
  imported: 3_000_000_000,
  skipped: [],
  checkedAt: 1,
  items: [
    {
      path: '/media/Downloads/stayarr-films/Northlight.2024.1080p.BluRay',
      name: 'Northlight.2024.1080p.BluRay',
      kind: 'imported',
      size: 3_000_000_000,
      client: 'qBittorrent',
      downloadId: 1,
      note: 'Imported; the library has its own copy.',
      modifiedAt: 1,
    },
    {
      path: '/media/Downloads/stayarr-films/Holiday Videos',
      name: 'Holiday Videos',
      kind: 'unknown',
      size: 400_000_000,
      client: 'qBittorrent',
      note: 'No download StayArrwhile knows of was here.',
      modifiedAt: 1,
    },
  ],
}

async function show(f: Found) {
  server.found = structuredClone(f)
  server.removes = []
  server.looks = 0
  server.answer = { removed: [], kept: [], freed: 3_000_000_000 }
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  qc.setQueryData(['leftovers'], structuredClone(f))
  const router = createRouter({
    routeTree: createRootRoute({ component: Leftovers }),
    history: createMemoryHistory({ initialEntries: ['/activity'] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={qc}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

describe('Left in the download folder (item 124)', () => {
  it('says what each one is in words, and removes one only after a confirm', async () => {
    await show(found)
    const list = screen.getByRole('list', { name: 'Left in the download folder' })
    const rows = within(list).getAllByRole('listitem')
    expect(rows[0]).toHaveTextContent('Imported')
    expect(rows[0]).toHaveTextContent('●')
    expect(rows[1]).toHaveTextContent('Unknown')
    expect(rows[1]).toHaveTextContent('○')

    await userEvent.click(screen.getByRole('button', { name: 'Remove Holiday Videos' }))
    expect(server.removes).toHaveLength(0)
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('for good')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove' }))
    await waitFor(() =>
      expect(server.removes).toEqual([{ path: '/media/Downloads/stayarr-films/Holiday Videos' }]),
    )
  })

  // A download's folder with a name of its own is unknown: only a person
  // removes it, after a confirm that says what is in it.
  it("an unknown folder's confirm says what is in it", async () => {
    const note =
      "Its name isn't the download's (Cormorant.Tally.2025.1080p.WEB-DL), so it may hold more than that download's files: it's never removed by itself. Imported; the library has its own copy. It holds Cormorant.Tally.mkv and holiday-2019.mp4."
    const folder = {
      ...found.items[1]!,
      path: '/media/Downloads/stayarr-films/Cormorant Tally (2025) [1080p] [WEBRip]',
      name: 'Cormorant Tally (2025) [1080p] [WEBRip]',
      downloadId: 2,
      note,
    }
    await show({ ...found, items: [folder] })
    expect(screen.queryByRole('button', { name: /Remove all imported/ })).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: `Remove ${folder.name}` }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('It holds Cormorant.Tally.mkv and holiday-2019.mp4.')
    expect(server.removes).toHaveLength(0)
  })

  it('Remove all imported asks for the imported ones only', async () => {
    await show(found)
    await userEvent.click(screen.getByRole('button', { name: /Remove all imported/ }))
    await waitFor(() => expect(server.removes).toEqual([{ imported: true }]))
    expect(await screen.findByText(/Freed 3.0 GB/)).toBeInTheDocument()
  })

  // Item 154: everything waited, and the page said only "Freed 0 B".
  it('says what waits, why and until when, instead of "Freed 0 B"', async () => {
    const wait = 'changed 4 minutes ago; it goes once it has been quiet for 30 minutes'
    const waiting = { ...found, items: [{ ...found.items[0]!, wait, waitUntil: Date.now() + 26 * 60_000 }] }
    await show(waiting)
    const row = within(screen.getByRole('list', { name: 'Left in the download folder' })).getAllByRole(
      'listitem',
    )[0]!
    expect(row).toHaveTextContent(`Waits ${wait}`)
    server.answer = { removed: [], kept: [waiting.items[0]], freed: 0 }
    await userEvent.click(screen.getByRole('button', { name: /Remove all imported/ }))
    const said = await screen.findByText(/Nothing removed yet/)
    expect(said.closest('[role="status"]')).toHaveTextContent(`Northlight.2024.1080p.BluRay: ${wait}.`)
    expect(screen.queryByText(/Freed 0 B/)).toBeNull()
  })

  it('says when it last looked, so Look again shows it did', async () => {
    await show({ ...found, checkedAt: Date.now() - 3 * 3_600_000 })
    expect(screen.getByText('Looked 3 h ago')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Look again' }))
    await waitFor(() => expect(server.looks).toBe(1))
    expect(await screen.findByText('Looked just now')).toBeInTheDocument()
  })

  it('shows nothing when the part is Off', async () => {
    await show({ ...found, mode: 'off' })
    expect(screen.queryByRole('heading', { name: 'Left in the download folder' })).toBeNull()
  })
})
