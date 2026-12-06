import { useQueryClient, type Query, type QueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { urlBase, type Schemas } from './client'
import { filmKeys } from './films'
import { musicKeys } from './music'
import { titleKeys } from './titles'
import { keys } from './queries'
import { subKeys } from './subtitles'
import { notOwnerAsked, stateOf } from './ownerAsked'

export type LiveState = 'connecting' | 'live' | 'offline'

/**
 * A download.progress event's items over the queue we know. Events carry
 * the download only, so what the queue answer adds about its title is kept:
 * the name, the episodes or album label, its page, poster and TMDB id
 * (v0.4.0, item 74: a held-up import's Needs you card lost its poster
 * within seconds while anything was at sea). Everything the event does
 * carry is the event's, gone fields included (a block that is cleared).
 */
export function mergeProgress(
  known: Schemas['QueueItem'][],
  items: Schemas['QueueItem'][],
): Schemas['QueueItem'][] {
  return items.map((it) => {
    const k = known.find((o) => o.id === it.id)
    return {
      ...it,
      itemTitle: it.itemTitle ?? k?.itemTitle,
      label: it.label ?? k?.label,
      href: it.href ?? k?.href,
      posterPath: it.posterPath ?? k?.posterPath,
      tmdbId: it.tmdbId ?? k?.tmdbId,
    }
  })
}

/**
 * Refreshes what the page shows after events may have been missed (the
 * stream opening, or a resync). A query whose first fetch is still under
 * way can't be refetched then (TanStack hands back the running fetch while
 * it has no data), and that fetch may have read the server before the
 * event that changed it: it's fetched again once it ends. The phase4
 * Forecast missed a storm warning that way. Searches and lookups the owner
 * asked for are left alone (160 W-1).
 */
export function refreshShown(qc: QueryClient) {
  const cache = qc.getQueryCache()
  const running = new Set<Query>(
    cache.findAll({
      predicate: (q) => notOwnerAsked(q) && q.state.fetchStatus === 'fetching' && q.state.data === undefined,
    }),
  )
  void qc.invalidateQueries({ predicate: notOwnerAsked })
  if (running.size === 0) return
  const stop = cache.subscribe((e) => {
    const q = e.query as Query
    if (!running.has(q) || (e.type !== 'removed' && q.state.fetchStatus !== 'idle')) return
    running.delete(q)
    if (running.size === 0) stop()
    if (e.type !== 'removed' && q.state.status === 'success')
      void qc.invalidateQueries({ queryKey: q.queryKey, exact: true })
  })
}

/**
 * Subscribes to /api/v1/events (Server-Sent Events) and folds events into
 * the TanStack Query cache, so any component reading a job, schedule or
 * setting updates live. EventSource reconnects on its own; whenever the
 * stream opens we refetch, since events sent before it opened (while
 * offline, or while the page was still connecting) are not replayed.
 */
export function useLiveEvents(enabled: boolean): LiveState {
  const qc = useQueryClient()
  const [state, setState] = useState<LiveState>('connecting')

  useEffect(() => {
    if (!enabled || typeof EventSource === 'undefined') return
    const es = new EventSource(`${urlBase()}/api/v1/events`, { withCredentials: true })

    es.onopen = () => {
      setState('live')
      // Refetch after a reconnect, and (v0.2.4) after the first open too:
      // data fetched while the stream was still connecting may already be
      // out of date, and the events that changed it were sent before we
      // listened, so the page would stay out of date until the next change.
      // Only what's on screen refetches; the rest is marked stale. The
      // owner's own searches and lookups aren't sent again (160 W-1).
      refreshShown(qc)
    }
    es.onerror = () => setState('offline')

    // The server dropped events this stream was too slow to take: refetch,
    // as after a reconnect (v0.2.3).
    es.addEventListener('resync', () => refreshShown(qc))

    const parse = (e: MessageEvent<string>) => (JSON.parse(e.data) as Schemas['Event']).data

    es.addEventListener('job.progress', (e) => {
      const job = parse(e as MessageEvent<string>) as Schemas['Job']
      qc.setQueryData(keys.job(job.id), job)
      // Phase 9: System's "Running now" list follows every job.
      qc.setQueryData<Schemas['Job'][]>(['system', 'jobs', 'running'], (old) => {
        if (!old) return old
        const rest = old.filter((j) => j.id !== job.id)
        return job.status === 'running' ? [job, ...rest] : rest
      })
      if (job.kind === 'backup' && job.status !== 'running') {
        void qc.invalidateQueries({ queryKey: ['system', 'backups'] })
      }
      if (job.status !== 'running') {
        void qc.invalidateQueries({ queryKey: keys.schedules })
        void qc.invalidateQueries({ queryKey: keys.summary })
      }
      // Phase 7: the Subtitles stage follows its jobs.
      if (job.kind.startsWith('subtitle_')) {
        void qc.invalidateQueries({ queryKey: subKeys.activity })
        if (job.status !== 'running') void qc.invalidateQueries({ queryKey: subKeys.all })
      }
    })
    es.addEventListener('schedule.changed', () => void qc.invalidateQueries({ queryKey: keys.schedules }))
    es.addEventListener('settings.changed', () => {
      void qc.invalidateQueries({ queryKey: keys.general })
      void qc.invalidateQueries({ queryKey: keys.summary })
    })
    es.addEventListener('setup.changed', () => void qc.invalidateQueries({ queryKey: keys.setup }))

    // Phase 2: films, the queue and imports.
    es.addEventListener('download.progress', (e) => {
      const p = parse(e as MessageEvent<string>) as { items: Schemas['QueueItem'][]; speedBps: number }
      qc.setQueryData<Schemas['Queue']>(filmKeys.queue, (old) =>
        old ? { ...old, items: mergeProgress(old.items, p.items), speedBps: p.speedBps } : old,
      )
      for (const it of p.items) {
        if (it.itemKind !== 'film') continue
        qc.setQueryData<Schemas['FilmDetail']>(filmKeys.detail(it.itemId), (old) =>
          old ? { ...old, download: { ...it, itemTitle: old.title } } : old,
        )
      }
    })
    const refreshFilms = (e: Event) => {
      const d = parse(e as MessageEvent<string>) as {
        itemId?: number
        id?: number
        itemKind?: string
        kind?: string
      }
      const id = d.itemId ?? d.id
      void qc.invalidateQueries({ queryKey: filmKeys.queue })
      void qc.invalidateQueries({ queryKey: ['films', 'page'] })
      void qc.invalidateQueries({ queryKey: filmKeys.history_all })
      void qc.invalidateQueries({ queryKey: keys.summary })
      void qc.invalidateQueries(stateOf(['series']))
      void qc.invalidateQueries({ queryKey: ['forecast'] })
      void qc.invalidateQueries({ queryKey: ['overview'] })
      // A title's page (v0.3.2): where it stands, and its copy.
      void qc.invalidateQueries({ queryKey: titleKeys.all })
      // Music too: an album grabbed, imported or upgraded (137 W1-13: the
      // music pages followed none of these).
      // Their searches and lookups stay as they are (160 W-1).
      void qc.invalidateQueries(stateOf(musicKeys.all))
      if (id) {
        void qc.invalidateQueries({ queryKey: filmKeys.detail(id) })
        void qc.invalidateQueries({ queryKey: filmKeys.history(id) })
      } else if ((d.kind ?? d.itemKind) === 'film') {
        // A film event that names no title: every film page (160 W-2).
        void qc.invalidateQueries({ queryKey: ['films', 'detail'] })
      }
    }
    for (const t of [
      'release.grabbed',
      'import.done',
      'upgrade.done',
      'download.failed',
      'download.completed',
      'item.added',
      'item.updated',
      'item.deleted',
    ]) {
      es.addEventListener(t, refreshFilms)
    }
    // An artist's albums, tracks or files changed (a refresh, an import).
    es.addEventListener('music.changed', () => void qc.invalidateQueries(stateOf(musicKeys.all)))
    es.addEventListener('storm.warning', () => void qc.invalidateQueries({ queryKey: ['forecast'] }))
    // v0.4.5: whether titles' files fit their profile changed (a profile edit, a check, a replace).
    es.addEventListener('fit.changed', () => {
      void qc.invalidateQueries(stateOf(['films']))
      void qc.invalidateQueries(stateOf(['series']))
    })
    es.addEventListener('import.blocked', () => void qc.invalidateQueries({ queryKey: filmKeys.queue }))
    // v0.4.0: the autopilot's log and cards (stalled rescue, healing, VPN).
    es.addEventListener('autopilot.changed', () => {
      void qc.invalidateQueries({ queryKey: ['autopilot'] })
      void qc.invalidateQueries({ queryKey: ['overview'] })
      void qc.invalidateQueries({ queryKey: keys.summary })
    })
    // v0.4.1 (item 97): Found on disk changed (a scan, an add, an ignore).
    es.addEventListener('found.changed', () => {
      void qc.invalidateQueries({ queryKey: ['found'] })
      void qc.invalidateQueries({ queryKey: ['overview'] })
      void qc.invalidateQueries({ queryKey: keys.summary })
    })
    // The music inbox: a look, a filing, an undo.
    es.addEventListener('inbox.changed', () => {
      void qc.invalidateQueries({ queryKey: ['inbox'] })
      void qc.invalidateQueries({ queryKey: ['overview'] })
    })
    es.addEventListener('indexer.status', () => {
      void qc.invalidateQueries({ queryKey: ['indexers'] })
      void qc.invalidateQueries({ queryKey: ['system', 'health'] })
      void qc.invalidateQueries({ queryKey: keys.summary })
    })
    es.addEventListener('client.status', () => void qc.invalidateQueries({ queryKey: filmKeys.clients }))
    es.addEventListener('health.changed', () => {
      void qc.invalidateQueries({ queryKey: ['system', 'health'] })
      void qc.invalidateQueries({ queryKey: keys.summary })
    })

    // Phase 6: requests, media servers.
    const refreshRequests = () => {
      void qc.invalidateQueries({ queryKey: ['requests'] })
      void qc.invalidateQueries({ queryKey: ['ask'] })
      void qc.invalidateQueries({ queryKey: ['household'] })
      void qc.invalidateQueries({ queryKey: ['overview'] })
      void qc.invalidateQueries({ queryKey: keys.summary })
    }
    for (const t of ['request.created', 'request.decided', 'request.available', 'request.changed']) {
      es.addEventListener(t, refreshRequests)
    }
    es.addEventListener(
      'mediaserver.changed',
      () => void qc.invalidateQueries({ queryKey: ['mediaservers'] }),
    )
    es.addEventListener(
      'mediaserver.refreshed',
      () => void qc.invalidateQueries({ queryKey: ['mediaservers'] }),
    )

    // Phase 7: subtitles.
    const refreshSubtitles = () => {
      void qc.invalidateQueries({ queryKey: subKeys.all })
      void qc.invalidateQueries({ queryKey: ['system', 'health'] })
    }
    for (const t of ['subtitle.done', 'subtitle.failed', 'subtitle.resolved', 'subtitle.assigned']) {
      es.addEventListener(t, refreshSubtitles)
    }
    es.addEventListener('health.changed', () => {
      void qc.invalidateQueries({ queryKey: ['system', 'health'] })
      void qc.invalidateQueries({ queryKey: subKeys.providers })
    })

    return () => es.close()
  }, [enabled, qc])

  return enabled ? state : 'offline'
}
