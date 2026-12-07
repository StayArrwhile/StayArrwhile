import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { FileFit } from '@/api/fit'
import type { FilmDetail } from '@/api/films'
import type { Episode } from '@/api/series'
import { EpisodeFit, FilmFitSection } from './FitSection'

vi.mock('@/features/shell/ShellContext', () => ({
  useShell: () => ({ now: Date.parse('2026-12-07T10:00:00Z') }),
}))

const fit = (kept: boolean): FileFit => ({
  reasons: [{ code: 'cf_score_below_min', text: 'Scores -10000, under HD-1080p’s minimum of 0' }],
  checkedAt: Date.parse('2026-12-07T09:00:00Z'),
  kept,
  searchedAt: 0,
  searchNote: '',
})

const file = (kept: boolean) => ({ quality: 'Bluray-1080p', size: 42.4e9, fit: fit(kept) })

function wrap(node: ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}>{node}</QueryClientProvider>)
}

// A file a person keeps as it is isn't offered for a replace, and the server
// refuses one: its section offers only Stop keeping it (the release review
// found Replace drawn under "it isn't offered for a replace").
describe('a file that doesn’t fit, on its title’s page', () => {
  for (const kept of [false, true]) {
    it(`a film’s ${kept ? 'kept' : 'flagged'} file ${kept ? 'offers no' : 'offers a'} Replace`, () => {
      const film = { id: 7, profileName: 'HD-1080p', file: file(kept) } as unknown as FilmDetail
      wrap(<FilmFitSection film={film} name="Northlight (2024)" />)
      expect(!!screen.queryByRole('button', { name: /Replace with a copy that fits/ })).toBe(!kept)
      expect(screen.getByRole('button', { name: kept ? 'Stop keeping it' : 'Keep this file' })).toBeTruthy()
    })

    it(`an episode’s ${kept ? 'kept' : 'flagged'} file ${kept ? 'offers no' : 'offers a'} Replace`, () => {
      const e = { id: 703, seriesId: 3, label: 'S01E03', file: file(kept) } as unknown as Episode
      wrap(<EpisodeFit e={e} series="Undertow" />)
      expect(!!screen.queryByRole('button', { name: /Replace with a copy that fits/ })).toBe(!kept)
      expect(screen.getByRole('button', { name: kept ? 'Stop keeping it' : 'Keep this file' })).toBeTruthy()
    })
  }
})
