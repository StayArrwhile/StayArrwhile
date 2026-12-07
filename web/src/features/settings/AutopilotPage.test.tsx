import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { AutopilotSettings } from '@/api/autopilot'
import { AutopilotPage } from './AutopilotPage'

// A stand-in server holding the settings, and every body PUT to it.
const server = vi.hoisted(() => ({
  settings: null as unknown as AutopilotSettings,
  puts: [] as AutopilotSettings[],
}))

vi.mock('@/api/autopilot', async () => {
  const rq = await import('@tanstack/react-query')
  const key = ['autopilot', 'settings'] as const
  return {
    autopilotSettingsQuery: rq.queryOptions({
      queryKey: key,
      queryFn: () => Promise.resolve(structuredClone(server.settings)),
    }),
    vpnQuery: rq.queryOptions({ queryKey: ['autopilot', 'vpn'], queryFn: () => Promise.resolve(null) }),
    diskStagesQuery: rq.queryOptions({ queryKey: ['autopilot', 'disk'], queryFn: () => Promise.resolve([]) }),
    useCheckVPN: () => rq.useMutation({ mutationFn: () => Promise.resolve(null) }),
    useSaveAutopilot: () => {
      const qc = rq.useQueryClient()
      return rq.useMutation({
        mutationFn: (s: AutopilotSettings) => {
          server.puts.push(s)
          server.settings = structuredClone(s)
          return Promise.resolve(structuredClone(s))
        },
        onSuccess: (s: AutopilotSettings) => qc.setQueryData(key, s),
      })
    },
  }
})
vi.mock('@/features/shell/usePageTitle', () => ({ usePageTitle: () => undefined }))

const start: AutopilotSettings = {
  stalled: {
    mode: 'ask',
    noSeedersMin: 30,
    metadataMin: 10,
    slowKBps: 0,
    slowMin: 0,
    graceMin: 10,
    skipPrivate: true,
    maxTries: 3,
  },
  imports: { mode: 'ask', maxTries: 3 },
  vpn: { mode: 'off', interface: '', clientInterface: false, ipCheckUrl: '', homeIp: '', checkS: 60 },
  leftovers: { mode: 'auto' },
  fallback: { mode: 'auto' },
  disk: { mode: 'auto', smallerBelowGb: 0, upgradesBelowGb: 0, pauseUpgrades: false },
  size: { mode: 'auto' },
  fit: { mode: 'ask' },
}

describe('Autopilot settings (137 W1-14)', () => {
  it("saving one group keeps another device's change to another group", async () => {
    server.settings = structuredClone(start)
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const root = createRootRoute({ component: AutopilotPage })
    const router = createRouter({
      routeTree: root,
      history: createMemoryHistory({ initialEntries: ['/settings/autopilot'] }),
    })
    // Drawn whole before the test looks (router matched, data cached), so no
    // first lookup races testing-library's 1 s default on a busy CI worker.
    await router.load()
    qc.setQueryData(['autopilot', 'settings'], structuredClone(start))
    render(
      <QueryClientProvider client={qc}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    )
    const saveOf = async (heading: string) => {
      const group = screen.getByRole('heading', { name: heading }).closest('section') as HTMLElement
      await userEvent.click(within(group).getByRole('button', { name: 'Save' }))
    }

    // This tab saves Stuck downloads.
    await saveOf('Stuck downloads')
    await waitFor(() => expect(server.puts).toHaveLength(1))

    // On the phone, the VPN guard is set to Pause automatically; its event refetches here.
    server.settings = { ...server.settings, vpn: { ...server.settings.vpn, mode: 'auto' } }
    await act(async () => {
      await qc.invalidateQueries({ queryKey: ['autopilot'] })
    })

    // Back here, Held-up imports is saved.
    await saveOf('Held-up imports')
    await waitFor(() => expect(server.puts).toHaveLength(2))
    expect(server.puts[1]!.vpn.mode).toBe('auto')
  })
})

describe('Autopilot settings: how many groups are on', () => {
  // The count ran over eight groups but said "of 7": a fresh install (every
  // group on but the VPN guard) read "7 of 7 on", as if all were.
  it('counts every group, out of every group', async () => {
    const all = (vpn: 'off' | 'auto'): AutopilotSettings => ({
      ...structuredClone(start),
      vpn: { ...start.vpn, mode: vpn },
    })
    for (const [settings, words] of [
      [all('auto'), '8 of 8 on'],
      [all('off'), '7 of 8 on'],
    ] as const) {
      server.settings = structuredClone(settings)
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
      const router = createRouter({
        routeTree: createRootRoute({ component: AutopilotPage }),
        history: createMemoryHistory({ initialEntries: ['/settings/autopilot'] }),
      })
      await router.load()
      qc.setQueryData(['autopilot', 'settings'], structuredClone(settings))
      const { unmount } = render(
        <QueryClientProvider client={qc}>
          <RouterProvider router={router} />
        </QueryClientProvider>,
      )
      expect(await screen.findByText(words)).toBeTruthy()
      unmount()
    }
  })
})
