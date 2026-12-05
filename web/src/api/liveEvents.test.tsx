import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { render, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { useLiveEvents } from './events'
import { filmKeys } from './films'
import { albumReleasesQuery, lookupArtistsQuery, musicKeys } from './music'
import { seriesKeys, seriesReleasesQuery } from './series'

// A fake EventSource: the test sends the server's events by hand.
const listeners = new Map<string, (e: MessageEvent<string>) => void>()
let opened: (() => void) | null = null
class FakeSource {
  set onopen(fn: (() => void) | null) {
    opened = fn
  }
  onerror: (() => void) | null = null
  addEventListener(t: string, fn: (e: MessageEvent<string>) => void) {
    listeners.set(t, fn)
  }
  close() {}
}
const real = globalThis.EventSource
beforeEach(() => {
  listeners.clear()
  opened = null
  globalThis.EventSource = FakeSource as unknown as typeof EventSource
})
afterEach(() => {
  globalThis.EventSource = real
})
const send = (type: string, data: object) =>
  listeners.get(type)!(new MessageEvent(type, { data: JSON.stringify({ type, data }) }))
const settle = () => new Promise((r) => setTimeout(r, 50))

describe('live updates', () => {
  // 160 W-1: any grab, import or music change re-ran an open album's
  // interactive search on every indexer, and open MusicBrainz lookups.
  it("leave the owner's open searches and lookups alone, and refresh the rest", async () => {
    const calls = { album: 0, lookup: 0, series: 0, artist: 0 }
    function Open() {
      useLiveEvents(true)
      useQuery({ ...albumReleasesQuery(5), queryFn: () => Promise.resolve({ n: ++calls.album }) as never })
      useQuery({
        ...lookupArtistsQuery('Northern Arc'),
        queryFn: () => Promise.resolve({ n: ++calls.lookup }) as never,
      })
      useQuery({
        ...seriesReleasesQuery(7, { season: 1 }),
        queryFn: () => Promise.resolve({ n: ++calls.series }) as never,
      })
      useQuery({ queryKey: musicKeys.artist(2), queryFn: () => Promise.resolve({ n: ++calls.artist }) })
      return null
    }
    render(
      <QueryClientProvider client={new QueryClient()}>
        <Open />
      </QueryClientProvider>,
    )
    await waitFor(() => expect(calls).toEqual({ album: 1, lookup: 1, series: 1, artist: 1 }))
    send('release.grabbed', {
      downloadId: 1,
      itemKind: 'film',
      itemId: 3,
      itemName: 'Northlight',
      title: 'x',
    })
    send('music.changed', { artistId: 2 })
    await settle()
    // A reconnect, and a resync, refresh what's shown, but not a search.
    opened?.()
    send('resync', {})
    await settle()
    expect({ album: calls.album, lookup: calls.lookup, series: calls.series }).toEqual({
      album: 1,
      lookup: 1,
      series: 1,
    })
    expect(calls.artist).toBeGreaterThan(1)
  })

  // The stream's first open refetches what's on screen, since events sent
  // before it listened aren't replayed. A page's first fetch still under
  // way then was left alone (TanStack hands back the running fetch for a
  // query with no data yet), so it showed what the server had before the
  // event: phase4's Forecast missed a storm warning raised between its
  // fetch and the stream opening.
  it('fetch again a page whose first fetch was under way when the stream opened', async () => {
    let calls = 0
    const answers: Array<(v: unknown) => void> = []
    function Open() {
      useLiveEvents(true)
      useQuery({
        queryKey: ['forecast', 'today'],
        queryFn: () => {
          calls++
          return new Promise((r) => answers.push(r))
        },
      })
      return null
    }
    render(
      <QueryClientProvider client={new QueryClient()}>
        <Open />
      </QueryClientProvider>,
    )
    await waitFor(() => expect(calls).toBe(1))
    opened?.()
    answers[0]?.({ warnings: [] })
    await waitFor(() => expect(calls).toBe(2))
    answers[1]?.({ warnings: ['4K unlikely day one'] })
  })

  // 160 W-2: a finished move's event named no title, so an open film page
  // kept "Moving to …" until it was opened again.
  it("refresh a film's page when a film event names no title", () => {
    const qc = new QueryClient()
    function Hook() {
      useLiveEvents(true)
      return null
    }
    render(
      <QueryClientProvider client={qc}>
        <Hook />
      </QueryClientProvider>,
    )
    qc.setQueryData(filmKeys.detail(9), {
      id: 9,
      path: '/media/films/Northlight (2024)',
      movingTo: '/mnt/films2',
    })
    qc.setQueryData(seriesKeys.detail(4), { id: 4 })
    send('item.updated', { kind: 'film', id: 0, title: '' })
    expect(qc.getQueryState(filmKeys.detail(9))?.isInvalidated).toBe(true)
  })
})
