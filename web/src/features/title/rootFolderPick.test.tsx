import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { FilmDetail } from '@/api/films'
import type { SeriesDetail } from '@/api/series'
import { EditSeries } from '@/features/series/EditSeries'
import { EditFilm } from './EditFilm'

// 160 W-3: an Edit dialog left open while the title's move finished kept
// the folder it started with, so the old folder showed as picked and a Save
// for another setting moved the files back.

const server = vi.hoisted(() => ({ puts: [] as unknown[], plans: [] as unknown[] }))
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => () => {} }))
vi.mock('@/features/subtitles/SubtitleProfileSelect', () => ({ SubtitleProfileSelect: () => null }))
vi.mock('@/api/series', async () => {
  const rq = await import('@tanstack/react-query')
  const noop = () => rq.useMutation({ mutationFn: () => Promise.resolve(null) })
  return {
    seriesKeys: { all: ['series'] },
    useDeleteSeries: noop,
    useMonitorSeries: noop,
    useUpdateSeries: () =>
      rq.useMutation({
        mutationFn: (body: unknown) => {
          server.puts.push(body)
          return Promise.resolve(null)
        },
      }),
  }
})
vi.mock('@/api/bulk', async () => {
  const rq = await import('@tanstack/react-query')
  return {
    useBulkPlan: () =>
      rq.useMutation({
        mutationFn: (r: unknown) => {
          server.plans.push(r)
          return Promise.resolve({
            changes: 1,
            question: 'Move it?',
            cost: '',
            detail: '',
            skipped: [],
            sample: [],
            more: 0,
          })
        },
      }),
  }
})
vi.mock('@/api/films', async () => {
  const rq = await import('@tanstack/react-query')
  return {
    useDeleteFilm: () => rq.useMutation({ mutationFn: () => Promise.resolve(null) }),
    useUpdateFilm: () =>
      rq.useMutation({
        mutationFn: (body: unknown) => {
          server.puts.push(body)
          return Promise.resolve(null)
        },
      }),
    rootFoldersQuery: rq.queryOptions({
      queryKey: ['test', 'roots'],
      queryFn: () =>
        Promise.resolve([
          { id: 1, path: '/media/one', kind: 'tv', exists: true, freeBytes: 2e12 },
          { id: 2, path: '/mnt/two', kind: 'tv', exists: true, freeBytes: 2e12 },
          { id: 3, path: '/media/films', kind: 'film', exists: true, freeBytes: 2e12 },
          { id: 4, path: '/mnt/films2', kind: 'film', exists: true, freeBytes: 2e12 },
        ]),
    }),
  }
})

beforeEach(() => {
  server.puts.length = 0
  server.plans.length = 0
})

const series = {
  id: 7,
  title: 'Harbour Lights',
  monitored: true,
  profileId: 1,
  seriesType: 'standard',
  monitorNew: 'all',
  seasonFolder: true,
  airTime: '',
  timezone: '',
  seasonPack: 'auto',
  includeSpecials: false,
  seasons: [],
} as unknown as SeriesDetail
const film = {
  id: 9,
  title: 'Northlight',
  monitored: true,
  profileId: 1,
  minimumAvailability: 'released',
  wantedEdition: '',
} as unknown as FilmDetail
const profiles = [{ id: 1, name: 'HD-1080p' }]

async function moveFinishesThenSave(
  wrap: (moved: boolean) => ReactNode,
  newFolder: RegExp,
): Promise<{ rootFolderId?: number }> {
  const qc = new QueryClient()
  const ui = (moved: boolean) => <QueryClientProvider client={qc}>{wrap(moved)}</QueryClientProvider>
  const { rerender } = render(ui(false))
  expect(await screen.findByText(/Moving to/)).toBeTruthy()
  // The move's live update refetches the title: it's in its new folder.
  rerender(ui(true))
  const box = await screen.findByRole('combobox', { name: /Root folder/ })
  await waitFor(() => expect(screen.getByRole('option', { name: newFolder })).toBeTruthy())
  expect(screen.getByRole('option', { name: newFolder })).toHaveProperty('selected', true)
  expect(box).toBeTruthy()
  await userEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(server.puts).toHaveLength(1))
  expect(server.plans).toEqual([])
  return server.puts[0] as { rootFolderId?: number }
}

describe('a move that finishes with Edit open', () => {
  it('leaves a series where it went', async () => {
    const put = await moveFinishesThenSave(
      (moved) => (
        <EditSeries
          series={
            (moved
              ? { ...series, rootFolderId: 2 }
              : { ...series, rootFolderId: 1, movingTo: '/mnt/two' }) as SeriesDetail
          }
          open
          onOpenChange={() => {}}
          profiles={profiles}
        />
      ),
      /\/mnt\/two/,
    )
    expect(put.rootFolderId).toBeUndefined()
  })

  it('leaves a film where it went', async () => {
    const put = await moveFinishesThenSave(
      (moved) => (
        <EditFilm
          film={
            (moved
              ? { ...film, rootFolderId: 4 }
              : { ...film, rootFolderId: 3, movingTo: '/mnt/films2' }) as FilmDetail
          }
          open
          onOpenChange={() => {}}
          profiles={profiles}
        />
      ),
      /\/mnt\/films2/,
    )
    expect(put.rootFolderId).toBeUndefined()
  })
})
