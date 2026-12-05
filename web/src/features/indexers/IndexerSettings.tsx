import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { ApiError } from '@/api/client'
import {
  adviceQuery,
  definitionsQuery,
  feedsQuery,
  flareQuery,
  indexerOptionsQuery,
  useRateFix,
  useReloadDefinitions,
  useSaveOptions,
  useTestFlare,
  type IndexerOptions,
  type RateAdvice,
} from '@/api/indexers'
import { Button, DataTable, TextField, type Column, type Tone } from '@/components/primitives'
import { Pill, SettingsGroup, Skeleton } from '@/components/v2'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { useUrlSort } from '@/features/shell/useUrlSort'
import { formatClock, formatWhen } from '@/lib/format'
import { formatMs, useClock, type Clock, signInWords } from './indexerStatus'

// The settings that were on Settings · Indexers until v0.3.3, now groups on
// the Indexers page (F25 phase 3). Every field keeps its label.

/** How long searches wait, and FlareSolverr: its address, its state and a test. Save and Test. */
export function SearchGroup() {
  const opts = useQuery(indexerOptionsQuery)
  return (
    <SettingsGroup
      id="search-settings"
      title="Search and FlareSolverr"
      help={
        <>
          How long a search waits for each indexer, and FlareSolverr, which opens sites behind a browser
          challenge (Cloudflare's “checking your browser”) in a real browser. Turn it on per indexer. Save
          keeps this group; Test asks FlareSolverr.
        </>
      }
      status={<FlarePill />}
    >
      {opts.error ? (
        <ErrorPanel error={opts.error} onRetry={() => void opts.refetch()} />
      ) : !opts.data ? (
        <Skeleton shape="text" />
      ) : (
        <OptionsForm initial={opts.data} />
      )}
    </SettingsGroup>
  )
}

function flareState(
  d: ReturnType<typeof useFlare>['d'],
  test: ReturnType<typeof useTestFlare>['data'],
): { tone: Tone; text: string } {
  if (!d?.configured) return { tone: 'idle', text: 'FlareSolverr not set up' }
  if (test && !test.ok) return { tone: 'error', text: 'FlareSolverr not answering' }
  const st = d.stats
  const lastAt = st?.lastAt && !st.lastAt.startsWith('0001') ? Date.parse(st.lastAt) : 0
  if (st?.lastError && st.lastErrorAt && Date.parse(st.lastErrorAt) > lastAt)
    return { tone: 'warn', text: 'FlareSolverr: last solve failed' }
  return { tone: 'ok', text: 'FlareSolverr set up' }
}

function useFlare() {
  const fs = useQuery(flareQuery)
  return { d: fs.data }
}

function FlarePill() {
  const { d } = useFlare()
  const test = useTestFlare()
  const s = flareState(d, test.data)
  return <Pill tone={s.tone}>{s.text}</Pill>
}

function OptionsForm({ initial }: { initial: IndexerOptions }) {
  const [f, setF] = useState<IndexerOptions>(initial)
  const save = useSaveOptions()
  const test = useTestFlare()
  const { d } = useFlare()
  const c = useClock()
  const err = save.error instanceof ApiError ? save.error : null
  const fs = f.flaresolverr
  const st = d?.stats
  const lastAt = st?.lastAt && !st.lastAt.startsWith('0001') ? Date.parse(st.lastAt) : 0
  return (
    <>
      <TextField
        label="Each indexer gets (seconds)"
        type="number"
        help="Searches ask every indexer at once; one slower than this is left out of that search."
        value={String(f.searchTimeoutS)}
        onChange={(e) => setF({ ...f, searchTimeoutS: Number(e.target.value) })}
        error={err?.field('searchTimeoutS')}
        fieldClassName="max-w-[260px]"
      />
      <TextField
        label="FlareSolverr address"
        mono
        placeholder="http://flaresolverr:8191"
        help="Leave empty if you don't run FlareSolverr. Turn it on per indexer."
        value={fs.url}
        onChange={(e) => setF({ ...f, flaresolverr: { ...fs, url: e.target.value } })}
        error={err?.field('flaresolverr.url')}
      />
      <div className="grid max-w-[520px] grid-cols-1 gap-3 phone:grid-cols-2">
        <TextField
          label="Challenge timeout (s)"
          type="number"
          value={String(fs.timeoutS)}
          onChange={(e) => setF({ ...f, flaresolverr: { ...fs, timeoutS: Number(e.target.value) } })}
          error={err?.field('flaresolverr.timeoutS')}
        />
        <TextField
          label="Keep a session (min)"
          type="number"
          value={String(fs.sessionMin)}
          onChange={(e) => setF({ ...f, flaresolverr: { ...fs, sessionMin: Number(e.target.value) } })}
          error={err?.field('flaresolverr.sessionMin')}
        />
        <TextField
          label="Challenges at once"
          type="number"
          help="1 unless your FlareSolverr runs several browsers: the rest wait their turn, and the wait isn't counted against the indexer."
          value={String(fs.slots ?? 1)}
          onChange={(e) => setF({ ...f, flaresolverr: { ...fs, slots: Number(e.target.value) } })}
          error={err?.field('flaresolverr.slots')}
        />
      </div>
      {d?.configured ? (
        <p className="t-small m-0">
          {st?.solves
            ? `${st.solves} ${st.solves === 1 ? 'challenge' : 'challenges'} solved, ${st.failures} failed, ${formatMs(st.avgMs)} on average`
            : 'No challenges yet'}
          {lastAt && st ? ` · last ${formatWhen(lastAt, c.now, c.tz, c.clock24)}` : ''}
          {d.usedBy.length ? ` · used by ${d.usedBy.join(', ')}` : ' · no indexer uses it yet'}
          {st && (st.solving || st.queued)
            ? ` · ${st.solving ?? 0} solving, ${st.queued ?? 0} waiting their turn`
            : ''}
          .
        </p>
      ) : null}
      <InlineProblem error={save.error && !err?.problem.fields?.length ? save.error : null} />
      {test.data ? (
        <p role="status" className={test.data.ok ? 't-body m-0 text-ok' : 't-body m-0 text-error-text'}>
          <span aria-hidden="true">{test.data.ok ? '● ' : '✕ '}</span>
          {test.data.ok && test.data.solved
            ? `Test challenge solved in ${formatMs(test.data.ms)}`
            : test.data.message}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center gap-2.5">
        <Button
          variant="primary"
          busy={save.isPending}
          onClick={() => save.mutate(f, { onSuccess: (o) => setF(o) })}
        >
          Save
        </Button>
        <Button
          variant="secondary"
          busy={test.isPending}
          disabled={!initial.flaresolverr.url && !save.data?.flaresolverr.url}
          onClick={() => test.mutate()}
        >
          Test FlareSolverr
        </Button>
        {save.isSuccess ? (
          <span role="status" className="t-small text-ok">
            <span aria-hidden="true">● </span>Saved
          </span>
        ) : null}
      </div>
    </>
  )
}

/** Rate limits: an indexer that ran out of calls, where they went, and the one-click fix. */
export function RateGroup({ advice, clock: c }: { advice: boolean; clock: Clock }) {
  const adv = useQuery({ ...adviceQuery, enabled: advice })
  const a: RateAdvice | undefined = advice ? adv.data?.[0] : undefined
  return (
    <SettingsGroup
      id="rate-limits"
      title="Rate limits"
      help="If an indexer runs out of calls, this says where they went and offers a one-click fix: a slower RSS sync leaves room for searches."
    >
      {a ? (
        <Storm a={a} c={c} />
      ) : (
        <p className="t-body m-0">
          <span aria-hidden="true" className="text-ok">
            ●{' '}
          </span>
          Every indexer is within its limits.
        </p>
      )}
    </SettingsGroup>
  )
}

function Storm({ a, c }: { a: RateAdvice; c: Clock }) {
  const { fix, undo } = useRateFix()
  const at = formatClock(a.retryAt, c.tz, c.clock24)
  const resting = a.retryAt > c.now
  const used = a.queryLimit > 0 ? `limit ${a.queryLimit} an hour` : `${a.calls24h} calls in 24 h`
  const plural = (n: number, w: string) => `${n} ${w}${n === 1 ? '' : 's'}`
  return (
    <section
      aria-labelledby="bw-h"
      className={`flex flex-col gap-2.5 rounded-card border p-4 ${a.fixed ? 'border-line' : 'border-warn-edge bg-warn-wash'}`}
    >
      <Pill tone={a.fixed ? 'ok' : 'warn'}>
        {a.fixed ? `Fix applied${resting ? ` · resumes ${at}` : ''}` : `Storm warning · retry ${at}`}
      </Pill>
      <h3 id="bw-h" className="m-0 text-[17px] font-semibold">
        {a.fixed ? `${a.name} will sync every ${a.suggestedMin} minutes` : `${a.name} ran out of API calls`}
      </h3>
      <p className="t-body m-0">
        {a.fixed
          ? `At ${a.rssPerDayAfter} RSS calls a day there is room for searches. ${resting ? `The limit resets at ${at}; nothing else needs doing.` : 'It is answering again.'}`
          : `It answered “too many requests”. In the last 24 hours it took ${plural(a.calls24h, 'call')}: ${a.rssCalls24h} from RSS sync every ${a.rssEveryMin} minutes and ${a.searches24h} from searches. Searches skip it until ${at}.`}
      </p>
      <p className="t-small m-0">
        {used} · resets {at}
      </p>
      {!a.fixed ? (
        <div className="flex flex-wrap items-center gap-3">
          <Button
            variant="primary"
            busy={fix.isPending}
            onClick={() => fix.mutate({ id: a.indexerId, minutes: a.suggestedMin })}
          >
            Sync every {a.suggestedMin} min
          </Button>
          <Link to="/forecast" className="tap font-semibold">
            See what it affects
          </Link>
        </div>
      ) : (
        <Button
          variant="quiet"
          busy={undo.isPending}
          className="self-start"
          onClick={() => undo.mutate(a.indexerId)}
        >
          Undo · back to {a.beforeMin > 0 ? `${a.beforeMin} min` : 'every sync'}
        </Button>
      )}
      <InlineProblem error={fix.error ?? undo.error} />
    </section>
  )
}

function Copy({ text, label }: { text: string; label: string }) {
  const [done, setDone] = useState(false)
  return (
    <Button
      variant="quiet"
      size="sm"
      aria-label={`Copy ${label}`}
      onClick={() => {
        void navigator.clipboard?.writeText(text).then(() => setDone(true))
      }}
    >
      {done ? '● Copied' : 'Copy'}
    </Button>
  )
}

/** The feeds StayArrwhile offers other apps (Sonarr, Radarr, Lidarr, another Prowlarr). */
export function FeedsGroup() {
  const feeds = useQuery(feedsQuery)
  const d = feeds.data
  return (
    <SettingsGroup
      id="feeds"
      title="Feeds for other apps"
      help={
        <>
          Add StayArrwhile to Sonarr, Radarr, Lidarr or another Prowlarr as a Torznab (torrents) or Newznab
          (usenet) indexer. The API path is <code className="t-readout">/api</code>; the API key is the one on
          General{d?.apiKeyLast4 ? ` (••••${d.apiKeyLast4})` : ''}. Downloads go through StayArrwhile, so your
          indexers' own keys stay here.
        </>
      }
    >
      {feeds.error ? <ErrorPanel error={feeds.error} onRetry={() => void feeds.refetch()} /> : null}
      {d ? (
        <dl className="m-0 flex flex-col gap-3">
          {[
            { k: 'Torrent indexers (Torznab)', v: d.torrents.replace(/\/api$/, '') },
            { k: 'Usenet indexers (Newznab)', v: d.usenet.replace(/\/api$/, '') },
            { k: 'Everything, mixed', v: d.all.replace(/\/api$/, '') },
            { k: 'Prowlarr v1 API (base URL)', v: d.prowlarr },
          ].map((row) => (
            <div key={row.k} className="flex flex-col gap-1">
              <dt className="text-sm font-semibold">{row.k}</dt>
              <dd className="m-0 flex min-w-0 items-center gap-2">
                <span className="t-readout min-w-0 flex-1 break-all">{row.v}</span>
                <Copy text={row.v} label={row.k} />
              </dd>
            </div>
          ))}
          {d.indexers.length ? (
            <div className="flex flex-col gap-1">
              <dt className="text-sm font-semibold">One indexer each</dt>
              <dd className="m-0 flex flex-col gap-1">
                {d.indexers.map((ix) => (
                  <span key={ix.id} className="t-readout break-all">
                    <span className="text-text-2">
                      {ix.name} ({ix.kind}):{' '}
                    </span>
                    {ix.url.replace(/\/api$/, '')}
                  </span>
                ))}
              </dd>
            </div>
          ) : null}
        </dl>
      ) : (
        <Skeleton shape="text" />
      )}
    </SettingsGroup>
  )
}

type DefRow = {
  id: string
  name: string
  type: string
  source: string
  login: string
  captcha: boolean
  file: string
}

/** The Cardigann definitions: how many are loaded, from where, and Reload. */
export function DefinitionsGroup() {
  const defs = useQuery(definitionsQuery)
  const reload = useReloadDefinitions()
  // Its own sort in the address, apart from Your indexers' (137 W1-17).
  const [sort, setSort] = useUrlSort(null, undefined, 'def')
  const d = reload.data ?? defs.data
  const cols: Column<DefRow>[] = [
    {
      key: 'name',
      header: 'Site',
      render: (r) => <span className="font-semibold">{r.name}</span>,
      sort: (r) => r.name,
    },
    { key: 'type', header: 'Type', render: (r) => r.type || 'public', sort: (r) => r.type || 'public' },
    {
      key: 'login',
      header: 'Sign-in',
      sort: (r) => r.login,
      render: (r) => `${signInWords(r.login)}${r.captcha ? ' · captcha, so a cookie' : ''}`,
    },
    {
      key: 'source',
      header: 'From',
      sort: (r) => r.source,
      render: (r) => (
        <Pill tone={r.source === 'user' ? 'brass' : 'idle'}>
          {r.source === 'user' ? 'Your folder' : 'Bundled'}
        </Pill>
      ),
    },
    {
      key: 'file',
      header: 'File',
      sort: (r) => r.file,
      render: (r) => <span className="t-readout text-xs text-text-2">{r.file}</span>,
    },
  ]
  return (
    <SettingsGroup
      id="definitions"
      title="Cardigann definitions"
      help={
        <>
          Definitions describe sites without a Newznab or Torznab API. Copy{' '}
          <code className="t-readout">.yml</code> files into{' '}
          {d ? <code className="t-readout break-all">{d.folder}</code> : 'the definitions folder'} and reload;
          a file with the same id as a bundled one replaces it.
        </>
      }
      actions={
        <Button variant="secondary" busy={reload.isPending} onClick={() => reload.mutate()}>
          Reload definitions
        </Button>
      }
    >
      {defs.error ? <ErrorPanel error={defs.error} onRetry={() => void defs.refetch()} /> : null}
      <p className="t-body m-0">{d ? `${d.definitions.length} sites loaded.` : ' '}</p>
      <DataTable
        caption="Definitions loaded"
        columns={cols}
        rows={d?.definitions ?? []}
        sort={sort}
        onSortChange={setSort}
        rowKey={(r) => r.id}
        minWidth={640}
        loading={defs.isPending}
        className="max-h-[420px] overflow-y-auto"
        empty={
          <span className="text-sm text-text-2">
            No definitions loaded: the bundled snapshot is missing and the folder is empty.
          </span>
        }
      />
      {d?.problems.length ? (
        <ul
          className="m-0 flex list-none flex-col gap-1.5 p-0"
          aria-label="Definition files that couldn't be used"
        >
          {d.problems.map((p) => (
            <li key={p.file} className="t-small text-warn">
              <span aria-hidden="true">▲ </span>
              <span className="t-readout">{p.file}</span>: {p.problem}. Fix the file and reload.
            </li>
          ))}
        </ul>
      ) : null}
    </SettingsGroup>
  )
}
