import { describe, expect, it } from 'vitest'
import type { Schemas } from './client'
import { mergeProgress } from './events'

const base: Schemas['QueueItem'] = {
  id: 7,
  itemKind: 'film',
  itemId: 3,
  title: 'Godzilla.Minus.One.2023.1080p.WEB-DL-SAMPLE',
  quality: 'WEBDL-1080p',
  score: 0,
  indexer: 'Example indexer',
  client: 'qBittorrent',
  protocol: 'torrent',
  status: 'blocked',
  state: 'delayed',
  progress: 1,
  size: 10,
  sizeLeft: 0,
  etaS: 0,
  speedBps: 0,
  seeders: 0,
  error: '',
  grabbedAt: 1,
  updatedAt: 1,
  finishedAt: 0,
}

describe('mergeProgress (item 74)', () => {
  it("keeps a held-up import's poster, page and TMDB id when a progress event replaces it", () => {
    const known = [
      {
        ...base,
        itemTitle: 'Godzilla Minus One',
        posterPath: '/gmo.jpg',
        href: '/title/film/940721',
        tmdbId: 940721,
        blocked: {
          code: 'sample_only',
          title: 'Import blocked: sample only',
          detail: '',
          choices: [],
          at: 1,
        },
      },
    ] as Schemas['QueueItem'][]
    // download.progress carries the download only (no poster, page or id).
    const event = [{ ...base, updatedAt: 2, blocked: known[0]!.blocked }] as Schemas['QueueItem'][]
    const got = mergeProgress(known, event)[0]!
    expect(got.posterPath).toBe('/gmo.jpg')
    expect(got.href).toBe('/title/film/940721')
    expect(got.tmdbId).toBe(940721)
    expect(got.itemTitle).toBe('Godzilla Minus One')
    expect(got.updatedAt).toBe(2)
  })

  it('takes what the event carries, a cleared block included', () => {
    const known = [
      { ...base, blocked: { code: 'sample_only', title: 'x', detail: '', choices: [], at: 1 } },
    ] as Schemas['QueueItem'][]
    const got = mergeProgress(known, [{ ...base, status: 'importing' }])[0]!
    expect(got.blocked).toBeUndefined()
    expect(got.status).toBe('importing')
  })

  it('leaves a download it has never seen as the event says', () => {
    const got = mergeProgress([], [{ ...base, id: 99 }])[0]!
    expect(got.id).toBe(99)
    expect(got.posterPath).toBeUndefined()
  })
})

// 137 W1-13: the music pages followed no live event.
describe('useLiveEvents and music', () => {
  it('refreshes the music pages on music.changed and on an import', async () => {
    const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
    const { renderHook } = await import('@testing-library/react')
    const React = await import('react')
    const { useLiveEvents } = await import('./events')
    const listeners = new Map<string, (e: MessageEvent<string>) => void>()
    class FakeSource {
      onopen: (() => void) | null = null
      onerror: (() => void) | null = null
      addEventListener(t: string, fn: (e: MessageEvent<string>) => void) {
        listeners.set(t, fn)
      }
      close() {}
    }
    const real = globalThis.EventSource
    globalThis.EventSource = FakeSource as unknown as typeof EventSource
    try {
      const qc = new QueryClient()
      const wrapper = ({ children }: { children: React.ReactNode }) =>
        React.createElement(QueryClientProvider, { client: qc }, children)
      renderHook(() => useLiveEvents(true), { wrapper })
      const send = (type: string, data: object) =>
        listeners.get(type)!(new MessageEvent(type, { data: JSON.stringify({ type, data }) }))
      for (const type of ['music.changed', 'import.done']) {
        qc.setQueryData(['music', 'artist', 7], { name: 'The Northern Arc' })
        qc.setQueryData(['music', 'album', 31], { title: 'Glass Weather' })
        expect(listeners.has(type), type).toBe(true)
        send(type, { artistId: 7 })
        expect(qc.getQueryState(['music', 'artist', 7])?.isInvalidated, type).toBe(true)
        expect(qc.getQueryState(['music', 'album', 31])?.isInvalidated, type).toBe(true)
      }
    } finally {
      globalThis.EventSource = real
    }
  })
})
