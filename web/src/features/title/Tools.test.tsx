import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { Decision, FilmDetail } from '@/api/films'
import { FilmReleases, ReleaseSearch } from './Tools'

// A stand-in server that counts how often the indexers were asked.
const server = vi.hoisted(() => ({ searches: 0 }))

vi.mock('@/api/films', async (importOriginal) => {
  const real = await importOriginal<typeof import('@/api/films')>()
  const rq = await import('@tanstack/react-query')
  return {
    ...real,
    releasesQuery: (id: number, enabled: boolean) =>
      rq.queryOptions({
        ...real.releasesQuery(id, enabled),
        queryFn: () => {
          server.searches++
          return Promise.resolve({
            filmId: id,
            searchedAt: '2026-12-02T10:00:00Z',
            decisions: [
              {
                candidate: {
                  guid: `g${server.searches}`,
                  indexerId: 1,
                  title: `Northlight.2024.1080p.WEB-DL-${server.searches}`,
                },
                rejections: [],
                recommended: true,
              } as unknown as Decision,
            ],
            indexers: [{ indexerId: 1, indexer: 'Lantern', tookMs: 40, count: 1 }],
          })
        },
      }),
    profilesQuery: rq.queryOptions({ queryKey: ['profiles-test'], queryFn: () => Promise.resolve([]) }),
    useGrab: () => rq.useMutation({ mutationFn: () => Promise.resolve(null) }),
  }
})
vi.mock('@/features/shell/ShellContext', () => ({
  useShell: () => ({ now: Date.parse('2026-12-02T10:00:00Z') }),
}))
vi.mock('./ReleaseTable', () => ({
  ReleaseTable: ({ decisions, empty }: { decisions: Decision[]; empty?: string }) => (
    <table aria-label="Releases">
      <tbody>
        {decisions.length === 0 ? (
          <tr>
            <td>{empty ?? 'No releases found.'}</td>
          </tr>
        ) : null}
        {decisions.map((d) => (
          <tr key={d.candidate.guid}>
            <td>{d.candidate.title}</td>
          </tr>
        ))}
      </tbody>
    </table>
  ),
}))

const film = {
  id: 7,
  title: 'Northlight',
  year: 2024,
  tmdbId: 812001,
  path: '/films/Northlight (2024)',
  profileId: 1,
} as FilmDetail

describe("a film's Releases tab (138 W2-2)", () => {
  it('opened again draws the last results, and Search again asks the indexers again', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const tab = () => (
      <QueryClientProvider client={qc}>
        <FilmReleases film={film} />
      </QueryClientProvider>
    )
    const first = render(tab())
    await userEvent.click(screen.getByRole('button', { name: 'Search now' }))
    await screen.findByText('Northlight.2024.1080p.WEB-DL-1')
    expect(server.searches).toBe(1)

    // To Overview and back: the tab is drawn again from nothing.
    first.unmount()
    render(tab())
    expect(screen.getByRole('table', { name: 'Releases' })).toBeTruthy()
    expect(screen.getByText('Northlight.2024.1080p.WEB-DL-1')).toBeTruthy()

    await userEvent.click(screen.getByRole('button', { name: 'Search again' }))
    await waitFor(() => expect(server.searches).toBe(2))
    await screen.findByText('Northlight.2024.1080p.WEB-DL-2')
  })
})

describe('Show rejected off (138 W2-4)', () => {
  const d = (guid: string, rejected: boolean, recommended = false) =>
    ({
      candidate: { guid, indexerId: 1, title: guid },
      rejections: rejected ? [{ code: 'min_seeders', message: 'Only 2 seeders' }] : [],
      recommended,
    }) as unknown as Decision
  const search = (decisions: Decision[]) => (
    <ReleaseSearch
      what="Northlight (2024)"
      data={{
        decisions,
        indexers: [{ indexerId: 1, indexer: 'Lantern', tookMs: 40, count: decisions.length }],
      }}
      searching
      fetching={false}
      error={null}
      onSearch={() => {}}
      grabbedGuid={null}
      onGrab={() => {}}
      into="/films"
      idle=""
    />
  )

  it('hides the rejected releases and keeps every acceptable one', async () => {
    render(search([d('best', false, true), d('also-fine', false), d('too-few-seeders', true)]))
    await userEvent.click(screen.getByRole('switch', { name: /Show rejected/ }))
    expect(screen.getByText('best')).toBeTruthy()
    expect(screen.getByText('also-fine')).toBeTruthy()
    expect(screen.queryByText('too-few-seeders')).toBeNull()
  })

  it('says all are rejected, not that none were found', async () => {
    render(search([d('a', true), d('b', true)]))
    await userEvent.click(screen.getByRole('switch', { name: /Show rejected/ }))
    expect(screen.getByText('All 2 releases are rejected. Switch on Show rejected to see why.')).toBeTruthy()
    expect(screen.queryByText(/No releases found/)).toBeNull()
  })
})
