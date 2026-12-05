import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { CommandPalette } from './CommandPalette'
import { emptyWords, searchPending } from './paletteWords'

// A stand-in search: each question waits until the test answers it.
const server = vi.hoisted(() => ({ asked: [] as string[], answer: null as null | ((v: unknown) => void) }))

vi.mock('@/api/films', async (orig) => {
  const actual = await orig<typeof import('@/api/films')>()
  const rq = await import('@tanstack/react-query')
  return {
    ...actual,
    commandSearchQuery: (q: string) =>
      rq.queryOptions({
        queryKey: ['palette-search', q],
        queryFn: () =>
          new Promise((resolve) => {
            server.asked.push(q)
            server.answer = resolve
          }),
        enabled: q.trim().length >= 2,
        placeholderData: rq.keepPreviousData,
      }),
  }
})

vi.mock('./ShellContext', () => ({
  useShell: () => ({ admin: true, canSee: () => true, landing: 'overview' }),
}))

const nothing = { library: [], tmdb: [], series: [], tmdbSeries: [], artists: [] }

function show() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const root = createRootRoute({ component: () => <CommandPalette open onOpenChange={() => {}} /> })
  const router = createRouter({ routeTree: root, history: createMemoryHistory({ initialEntries: ['/'] }) })
  render(
    <QueryClientProvider client={qc}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

const command = () => screen.queryByRole('option', { name: 'Run RSS sync now' })

describe('Ctrl K while a search is on its way', () => {
  beforeEach(() => {
    server.asked = []
    server.answer = null
    // jsdom has neither; cmdk uses both.
    Element.prototype.scrollIntoView = vi.fn()
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    )
  })

  // Typing "dune" listed the palette's own commands (Run RSS sync now, …
  // Sign out) for the moment before the search ran and answered.
  it('says "Searching…" instead of listing its commands, then shows them with the answer', async () => {
    show()
    const box = await screen.findByRole('combobox')
    expect(command()).toBeInTheDocument() // an empty box lists the commands
    const user = userEvent.setup()
    await user.type(box, 'dune')
    // Before the search is asked (the 200 ms wait), and while it's out.
    expect(command()).not.toBeInTheDocument()
    expect(screen.getByText('Searching…')).toBeInTheDocument()
    await waitFor(() => expect(server.asked).toContain('dune'))
    expect(command()).not.toBeInTheDocument()
    expect(screen.getByText('Searching…')).toBeInTheDocument()
    // The answer: the list is the search's, with the commands after it.
    act(() => server.answer!(nothing))
    expect(await screen.findByRole('option', { name: 'Run RSS sync now' })).toBeInTheDocument()
    expect(screen.queryByText('Searching…')).not.toBeInTheDocument()
  })

  it('lists the commands at once for ">"', async () => {
    show()
    const box = await screen.findByRole('combobox')
    await userEvent.setup().type(box, '>rss')
    expect(command()).toBeInTheDocument()
    expect(server.asked).toEqual([])
  })
})

describe('paletteWords', () => {
  it('a search is on its way only for two letters or more, not for commands', () => {
    expect(searchPending('dune', '', false, false)).toBe(true) // not asked yet
    expect(searchPending('dune', 'dune', false, true)).toBe(true) // asked, no answer yet
    expect(searchPending('dune', 'dune', false, false)).toBe(false) // answered
    expect(searchPending(' dune ', 'dune', false, false)).toBe(false)
    expect(searchPending('d', '', false, false)).toBe(false)
    expect(searchPending('>rss', '', true, false)).toBe(false)
  })

  it('says why the list is empty', () => {
    expect(emptyWords(true, '', 'dune')).toBe('Searching…')
    expect(emptyWords(false, 'd', 'd')).toBe('Type at least two letters.')
    expect(emptyWords(false, 'dune', 'dune')).toBe('Nothing matches “dune”.')
  })
})
