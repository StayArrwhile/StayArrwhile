import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import { LoginPage } from './LoginPage'

// Plex: each Continue with Plex is a new flow, approved at once on plex.tv.
vi.mock('@/api/household', async () => {
  const rq = await import('@tanstack/react-query')
  let n = 0
  return {
    signInMethodsQuery: rq.queryOptions({
      queryKey: ['signin-methods-test'],
      queryFn: () => Promise.resolve({ plex: true, jellyfin: false }),
    }),
    usePlexPin: () => {
      const [flow, setFlow] = useState<{ id: string; done: boolean } | null>(null)
      return {
        flow,
        busy: false,
        error: null,
        start: () => {
          n++
          setFlow({ id: `flow-${n}`, done: true })
          return Promise.resolve()
        },
      }
    },
  }
})

afterEach(() => vi.restoreAllMocks())

// The page is drawn whole before the test looks: the router has matched
// /login and the sign-in methods are in the cache, so the first render has
// the Plex button. Nothing then races testing-library's 1 s default while
// CI's busy workers set the page up (CI's first run took over 1 s here).
async function show() {
  const root = createRootRoute()
  const login = createRoute({ getParentRoute: () => root, path: '/login', component: LoginPage })
  const home = createRoute({ getParentRoute: () => root, path: '/', component: () => <p>Home</p> })
  const router = createRouter({
    routeTree: root.addChildren([login, home]),
    history: createMemoryHistory({ initialEntries: ['/login'] }),
  })
  await router.load()
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  qc.setQueryData(['signin-methods-test'], { plex: true, jellyfin: false })
  return render(
    <QueryClientProvider client={qc}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

describe('Continue with Plex (137 W1-6)', () => {
  it('finishes a second try after a failed one', async () => {
    const finishes: string[] = []
    vi.spyOn(api, 'POST').mockImplementation(((
      path: string,
      init: { params: { path: { flow: string } } },
    ) => {
      if (path !== '/auth/plex/pin/{flow}/finish') throw new Error(`unexpected ${path}`)
      finishes.push(init.params.path.flow)
      return Promise.resolve(
        finishes.length === 1
          ? {
              error: { status: 403, title: 'Not allowed yet' },
              response: new Response(null, { status: 403 }),
            }
          : { data: { id: 2, name: 'Sam' }, response: new Response(null, { status: 200 }) },
      )
    }) as never)
    await show()
    await userEvent.click(screen.getByRole('button', { name: 'Continue with Plex' }))
    expect(await screen.findByRole('alert')).toHaveProperty(
      'textContent',
      expect.stringContaining('Not allowed yet'),
    )

    await userEvent.click(screen.getByRole('button', { name: 'Continue with Plex' }))
    await waitFor(() => expect(finishes).toEqual(['flow-1', 'flow-2']))
    expect(await screen.findByText('Home')).toBeTruthy()
  })
})
