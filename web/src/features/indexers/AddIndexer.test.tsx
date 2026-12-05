import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Definition, FlareSolverrPing, Indexer, IndexerInput } from '@/api/indexers'
import { AddIndexer } from './AddIndexer'

// A stand-in server: the definitions, FlareSolverr's ping, and what the
// add call answers (an error problem, or the saved indexer).
const server = vi.hoisted(() => ({
  defs: [] as unknown[],
  ping: null as unknown,
  answer: null as null | { status: number; problem: Record<string, unknown> },
  saved: [] as unknown[],
  deleted: [] as number[],
}))

vi.mock('@/api/indexers', async () => {
  const rq = await import('@tanstack/react-query')
  const { ApiError } = await import('@/api/client')
  return {
    definitionsQuery: rq.queryOptions({
      queryKey: ['indexers', 'definitions'],
      queryFn: () =>
        Promise.resolve({ folder: '/config/definitions', definitions: server.defs, problems: [] }),
    }),
    flarePingQuery: rq.queryOptions({
      queryKey: ['indexers', 'flaresolverr', 'ping'],
      queryFn: () => Promise.resolve(server.ping),
    }),
    useSaveIndexer: () =>
      rq.useMutation({
        mutationFn: (body: unknown) => {
          server.saved.push(body)
          const a = server.answer
          return a ? Promise.reject(new ApiError(a.status, a.problem)) : Promise.resolve({ id: 9 })
        },
      }),
    useDeleteIndexer: () =>
      rq.useMutation({
        mutationFn: (id: number) => {
          server.deleted.push(id)
          return Promise.resolve(null)
        },
      }),
  }
})

function site(p: Partial<Definition> & { id: string }): Definition {
  return {
    name: p.id,
    description: '',
    language: 'en-US',
    type: 'public',
    links: [`https://${p.id}.example/`],
    source: 'bundled',
    file: `${p.id}.yml`,
    modes: ['search'],
    login: 'none',
    captcha: false,
    flaresolverr: false,
    settings: [],
    categories: [2000, 5000],
    ...p,
  }
}

const setting = (name: string, label: string, type = 'text', def = '') => ({
  name,
  type,
  label,
  default: def,
  secret: name === 'cookie' || type === 'password',
  options: [],
})

const defs = [
  site({
    id: 'ext-to',
    name: 'EXT',
    links: ['https://ext.to/'],
    flaresolverr: true,
    categories: [2000, 5000, 3000],
    description: 'A public torrent index.',
  }),
  site({ id: '1337x', name: '1337x', links: ['https://1337x.to/', 'https://1337x.st/'], flaresolverr: true }),
  site({
    id: 'pier',
    name: 'Pier',
    type: 'private',
    login: 'cookie',
    links: ['https://pier.example/'],
    settings: [
      setting('cookie', 'Cookie'),
      setting('info', 'How to get the cookie', 'info', 'Sign in to Pier in your browser.'),
    ],
  }),
  site({
    id: 'lockkeeper',
    name: 'Lockkeeper',
    type: 'private',
    login: 'post',
    captcha: true,
    settings: [setting('username', 'Username'), setting('password', 'Password', 'password')],
  }),
]

function show(onDone = () => undefined, replacing?: Indexer) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const root = createRootRoute({ component: () => <AddIndexer onDone={onDone} replacing={replacing} /> })
  const router = createRouter({
    routeTree: root,
    history: createMemoryHistory({ initialEntries: ['/indexers'] }),
  })
  return render(
    <QueryClientProvider client={qc}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

async function pick(name: string) {
  const box = await screen.findByRole('combobox', { name: 'Find a site' })
  await userEvent.type(box, `${name}{Enter}`)
  return screen.findByRole('heading', { name, level: 3 })
}

const lastBody = () => server.saved[server.saved.length - 1] as IndexerInput

beforeEach(() => {
  server.defs = defs
  server.ping = {
    state: 'answering',
    url: 'http://flaresolverr:8191',
    checkedAt: 1,
  } satisfies FlareSolverrPing
  server.answer = null
  server.saved = []
  server.deleted = []
})

describe('AddIndexer', () => {
  it('EXT: what it needs in words, FlareSolverr answering and ticked, its address chosen', async () => {
    show()
    expect(await pick('EXT')).toHaveFocus()
    const needs = screen.getByRole('list', { name: 'What EXT needs' })
    expect(
      within(needs)
        .getAllByRole('listitem')
        .map((li) => li.textContent),
    ).toEqual(['● No account needed', '▲ Behind a browser challenge: needs FlareSolverr'])
    expect(await screen.findByText('FlareSolverr is answering')).toBeInTheDocument()
    expect(
      screen.getByLabelText('Route through FlareSolverr (sites behind a browser challenge)'),
    ).toBeChecked()
    expect(screen.getByRole('radio', { name: 'ext.to' })).toBeChecked()
    expect(screen.getByRole('radio', { name: 'Another address' })).not.toBeChecked()
  })

  it('a cookie site: says so, takes another address and its cookie, and saves switched on', async () => {
    show()
    await pick('Pier')
    expect(screen.getByText('Needs a browser cookie')).toBeInTheDocument()
    expect(screen.queryByText(/FlareSolverr is/)).toBeNull()
    expect(screen.getByText('Sign in to Pier in your browser.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('radio', { name: 'Another address' }))
    await userEvent.type(screen.getByLabelText('Site address'), 'http://127.0.0.1:7717')
    await userEvent.type(screen.getByLabelText('Cookie'), 'uid=7; pass=abc123')
    await userEvent.click(screen.getByRole('button', { name: 'Test and save' }))
    expect(lastBody()).toMatchObject({
      name: 'Pier',
      kind: 'cardigann',
      definitionId: 'pier',
      url: 'http://127.0.0.1:7717',
      settings: { cookie: 'uid=7; pass=abc123' },
      enabled: true,
      flaresolverr: false,
    })
    expect(lastBody().skipTest).toBeUndefined()
  })

  it("couldn't reach the site: the step and fix, the other mirrors, and saving it switched off", async () => {
    show()
    await pick('1337x')
    server.answer = {
      status: 422,
      problem: {
        title: "Couldn't reach the site",
        detail: "1337x didn't answer at 1337x.to (connection refused).",
        fix: 'Try another of its addresses, or check your VPN: some internet providers block these sites.',
        step: 'unreachable',
      },
    }
    await userEvent.click(screen.getByRole('button', { name: 'Test and save' }))
    const alert = await screen.findByRole('alert')
    expect(within(alert).getByRole('heading', { name: "Couldn't reach the site" })).toBeInTheDocument()
    expect(alert).toHaveTextContent('check your VPN')
    await userEvent.click(within(alert).getByRole('button', { name: 'Try 1337x.st' }))
    expect(lastBody().url).toBe('https://1337x.st/')
    expect(screen.getByRole('radio', { name: '1337x.st' })).toBeChecked()
    server.answer = null
    await userEvent.click(
      within(await screen.findByRole('alert')).getByRole('button', { name: 'Save it switched off' }),
    )
    expect(lastBody()).toMatchObject({ enabled: false, skipTest: true, url: 'https://1337x.st/' })
  })

  it('a challenge with FlareSolverr off: turn it on and test again', async () => {
    show()
    await pick('EXT')
    await userEvent.click(screen.getByLabelText(/Route through FlareSolverr/))
    server.answer = {
      status: 422,
      problem: {
        title: "Stopped at the site's browser check",
        detail: 'x',
        fix: 'Tick Route through FlareSolverr.',
        step: 'challenge',
      },
    }
    await userEvent.click(screen.getByRole('button', { name: 'Test and save' }))
    const alert = await screen.findByRole('alert')
    expect(within(alert).getByRole('button', { name: 'Save it switched off' })).toBeInTheDocument()
    await userEvent.click(
      within(alert).getByRole('button', { name: 'Route through FlareSolverr and test again' }),
    )
    expect(lastBody().flaresolverr).toBe(true)
    expect(screen.getByLabelText(/Route through FlareSolverr/)).toBeChecked()
  })

  it('FlareSolverr not set up or not answering: says which, with the way to its settings', async () => {
    server.ping = { state: 'not_set_up', url: '', checkedAt: 1 } satisfies FlareSolverrPing
    show()
    await pick('EXT')
    expect(await screen.findByText("You haven't set up FlareSolverr")).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open Search and FlareSolverr' })).toHaveAttribute(
      'href',
      '/indexers#search-settings',
    )
  })

  it('sign-in refused names the step, with no saving switched off', async () => {
    show()
    await pick('Pier')
    server.answer = {
      status: 422,
      problem: {
        title: 'Sign-in refused',
        detail: "Pier's login cookie no longer works.",
        fix: 'Sign in to Pier in your browser and paste a fresh cookie, then test again.',
        step: 'signin',
      },
    }
    await userEvent.click(screen.getByRole('button', { name: 'Test and save' }))
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('Sign-in refused')
    expect(alert).toHaveTextContent('paste a fresh cookie')
    expect(within(alert).queryByRole('button')).toBeNull()
  })

  it('a captcha site takes the cookie from your browser', async () => {
    show()
    await pick('Lockkeeper')
    expect(screen.getByText('Needs a browser cookie (captcha at sign-in)')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Username'), 'owner')
    await userEvent.type(screen.getByLabelText('Cookie'), 'lk=1')
    await userEvent.click(screen.getByRole('button', { name: 'Test and save' }))
    expect(lastBody()).toMatchObject({
      definitionId: 'lockkeeper',
      cookie: 'lk=1',
      settings: { username: 'owner' },
    })
  })

  it('connect by address: Type, Name, API URL, API key, as before', async () => {
    show()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Or connect by address (Newznab / Torznab)' }),
    )
    expect(screen.getByLabelText('Type')).toHaveFocus()
    await userEvent.selectOptions(screen.getByLabelText('Type'), 'torznab')
    await userEvent.type(screen.getByLabelText('Name'), 'Lighthouse')
    await userEvent.type(screen.getByLabelText('API URL'), 'http://127.0.0.1:7703')
    await userEvent.type(screen.getByLabelText('API key'), 'fake-torznab-key')
    await userEvent.click(screen.getByRole('button', { name: 'Test and save' }))
    expect(lastBody()).toMatchObject({
      name: 'Lighthouse',
      kind: 'torznab',
      url: 'http://127.0.0.1:7703',
      apiKey: 'fake-torznab-key',
    })
    await userEvent.click(screen.getByRole('button', { name: 'Pick a site instead' }))
    expect(await screen.findByRole('combobox', { name: 'Find a site' })).toHaveFocus()
  })

  it('Change site goes back to the list with the search kept', async () => {
    show()
    await pick('EXT')
    await userEvent.click(screen.getByRole('button', { name: 'Change site' }))
    expect(await screen.findByRole('combobox', { name: 'Find a site' })).toHaveValue('EXT')
  })
})

describe('Replace with a direct connection (137 W1-4)', () => {
  it("keeps the old indexer's tags, order, minimum seeders, limits and categories", async () => {
    const old = {
      id: 4,
      name: 'Lantern',
      kind: 'newznab',
      url: 'http://prowlarr:9696/4/',
      apiPath: '/api',
      auth: 'apikey',
      settings: {},
      categories: [2000, 2040],
      tvCategories: [5000, 5040],
      priority: 5,
      enabled: true,
      enableRss: true,
      enableSearch: true,
      minSeeders: 5,
      tags: [3],
      flaresolverr: false,
      searchTimeoutS: 60,
      queryLimit: 100,
      grabLimit: 10,
      resultLimit: 0,
      rssIntervalMin: 30,
      throughProwlarr: { replace: { kind: 'newznab', url: 'https://lantern.example', apiPath: '/api' } },
    } as unknown as Indexer
    show(undefined, old)
    await userEvent.type(await screen.findByLabelText('API key'), 'directkey123')
    await userEvent.click(screen.getByRole('button', { name: 'Test and save' }))
    await waitFor(() => expect(server.deleted).toEqual([4]))
    expect(lastBody()).toMatchObject({
      url: 'https://lantern.example',
      apiKey: 'directkey123',
      priority: 5,
      tags: [3],
      minSeeders: 5,
      searchTimeoutS: 60,
      queryLimit: 100,
      grabLimit: 10,
      rssIntervalMin: 30,
      categories: [2000, 2040],
      tvCategories: [5000, 5040],
    })
  })
})
