import { useQuery } from '@tanstack/react-query'
import { Dialog } from 'radix-ui'
import { useState } from 'react'
import { api, ApiError, unwrap, type Schemas } from '@/api/client'
import { mediaServersQuery, usePlexPin, useServerMutation, type MediaServer } from '@/api/household'
import {
  Button,
  CloseIcon,
  cx,
  SelectField,
  StatusPill,
  Switch,
  TextField,
  type Tone,
} from '@/components/primitives'
import { SettingsGroup, DividedGrid } from '@/components/v2'
import { formatWhen } from '@/lib/format'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { useShell } from '@/features/shell/ShellContext'
import { OpenSubtitlesForm } from './SubtitleProviders'
import { useReturnFocus } from '@/lib/useReturnFocus'

type Root = Schemas['MediaServerList']['rootFolders'][number]
const PRODUCT: Record<string, string> = { jellyfin: 'Jellyfin', plex: 'Plex', emby: 'Emby' }

function statusOf(s: MediaServer): { tone: Tone; text: string } {
  if (!s.enabled) return { tone: 'idle', text: 'Off' }
  if (s.status.state === 'error') return { tone: 'error', text: 'Not reachable' }
  return { tone: 'ok', text: 'Connected' }
}

/** One connected server (D2Connections · Media servers). */
export function ServerCard({ s, roots, compact }: { s: MediaServer; roots: Root[]; compact?: boolean }) {
  const { now, summary } = useShell()
  const tz = summary?.timeZone ?? 'UTC'
  const [editing, setEditing] = useState(false)
  const [result, setResult] = useState<Schemas['MediaServerTest'] | null>(null)
  const test = useServerMutation(() =>
    unwrap(api.POST('/mediaservers/{id}/test', { params: { path: { id: s.id } } })),
  )
  const patch = useServerMutation((b: Schemas['MediaServerPatch']) =>
    unwrap(api.PATCH('/mediaservers/{id}', { params: { path: { id: s.id } }, body: b })),
  )
  const map = useServerMutation((v: { key: string; rootFolderId: number | null }) =>
    unwrap(
      api.PUT('/mediaservers/{id}/libraries/{key}', {
        params: { path: { id: s.id, key: v.key } },
        body: { rootFolderId: v.rootFolderId },
      }),
    ),
  )
  const product = PRODUCT[s.kind] ?? s.kind
  const st = statusOf(s)
  const mapped = s.libraries.filter((l) => l.rootFolderId != null).length
  const facts: Array<[string, string]> = [
    [
      'auth',
      s.auth === 'plextv'
        ? 'signed in via plex.tv'
        : s.auth === 'user'
          ? 'admin sign-in'
          : `API key ••••${s.tokenLast4}`,
    ],
    s.kind === 'plex'
      ? ['watchlist', s.watchlistSync ? 'syncing' : 'off']
      : ['sign-in', s.signIn ? 'household uses it' : 'off'],
    [
      'last refresh',
      s.lastRefreshAt ? `${formatWhen(s.lastRefreshAt, now, tz)} · ${s.lastRefreshNote}` : 'none yet',
    ],
  ]
  const testLine = result
    ? result.ok
      ? `✓ Reached in ${result.latencyMs} ms just now · ${result.libraries} libraries found`
      : `✕ ${result.message}`
    : s.status.checkedAt
      ? `Last checked ${formatWhen(s.status.checkedAt, now, tz)} · ${s.status.state === 'ok' ? 'reachable' : s.status.error}`
      : 'Not tested yet'
  return (
    <article aria-label={`${product} · ${s.name}`} className="flex flex-col gap-4 bg-panel p-5">
      <div className="flex flex-wrap items-center gap-3">
        <span
          aria-hidden="true"
          className={cx(
            'flex h-11 w-11 flex-none items-center justify-center rounded-full border',
            s.kind === 'plex' ? 'border-brass' : 'border-teal',
          )}
        >
          <span className={cx('h-3.5 w-3.5 rounded-full', s.kind === 'plex' ? 'bg-brass' : 'bg-teal')} />
        </span>
        <div className="flex min-w-0 flex-1 flex-col">
          <span className="t-label">{product}</span>
          <h3 className="t-section m-0 truncate" style={{ fontStretch: '118%' }}>
            {s.name}
          </h3>
          <span className="truncate font-mono text-xs text-text-2">{s.url}</span>
        </div>
        <StatusPill tone={st.tone}>{st.text}</StatusPill>
      </div>
      {compact ? null : (
        <dl className="m-0 grid gap-x-6 gap-y-2 sm:grid-cols-3">
          {facts.map(([k, v]) => (
            <div key={k} className="flex min-w-0 flex-col gap-0.5">
              <dt className="t-label first-letter:uppercase">{k}</dt>
              <dd className="m-0 truncate text-sm">{v}</dd>
            </div>
          ))}
        </dl>
      )}
      <LibraryTable
        s={s}
        roots={roots}
        onMap={(key, rootFolderId) => map.mutate({ key, rootFolderId })}
        busy={map.isPending}
        caption={`Library mapping · ${mapped} of ${s.libraries.length}`}
      />
      <InlineProblem error={map.error} />
      {compact ? null : (
        <ul className="m-0 flex list-none flex-col gap-px p-0">
          <li className="flex items-center justify-between gap-3">
            <span className="flex flex-col">
              <span className="text-[15px]">Refresh library on import</span>
              <span className="text-[13px] text-text-2">{product} rescans only the folder that changed.</span>
            </span>
            <Switch
              checked={s.refreshOnImport}
              onCheckedChange={(v) => patch.mutate({ refreshOnImport: v })}
              label={`Refresh library on import (${product})`}
            />
          </li>
          <li className="flex items-center justify-between gap-3">
            <span className="flex flex-col">
              <span className="text-[15px]">Sign in with {product}</span>
              <span className="text-[13px] text-text-2">
                The household signs in here with their {product} accounts.
              </span>
            </span>
            <Switch
              checked={s.signIn}
              onCheckedChange={(v) => patch.mutate({ signIn: v })}
              label={`Sign in with ${product}`}
            />
          </li>
          {s.kind === 'plex' ? (
            <li className="flex items-center justify-between gap-3">
              <span className="flex flex-col">
                <span className="text-[15px]">Watchlist sync</span>
                <span className="text-[13px] text-text-2">
                  Titles added to a linked Plex watchlist arrive here as requests.
                </span>
              </span>
              <Switch
                checked={s.watchlistSync}
                onCheckedChange={(v) => patch.mutate({ watchlistSync: v })}
                label="Watchlist sync (Plex)"
              />
            </li>
          ) : null}
        </ul>
      )}
      <InlineProblem error={patch.error ?? test.error} />
      <div className="flex flex-wrap items-center gap-2.5">
        <span
          role="status"
          className={cx('flex-1 font-mono text-xs', result && !result.ok ? 'text-error-text' : 'text-text-2')}
        >
          {testLine}
        </span>
        <Button
          variant="secondary"
          size="sm"
          aria-label={`${result ? 'Test again' : 'Test'} ${product} connection`}
          busy={test.isPending}
          onClick={() => test.mutate(undefined, { onSuccess: setResult })}
        >
          {result ? 'Test again' : 'Test'}
        </Button>
        <Button
          variant="quiet"
          size="sm"
          aria-label={`Edit ${product} connection`}
          onClick={() => setEditing(true)}
        >
          Edit
        </Button>
      </div>
      {editing ? <EditServer s={s} onClose={() => setEditing(false)} /> : null}
    </article>
  )
}

/** Library ↔ root folder table, with a select per library. */
export function LibraryTable({
  s,
  roots,
  onMap,
  busy,
  caption,
}: {
  s: MediaServer
  roots: Root[]
  onMap: (key: string, rootFolderId: number | null) => void
  busy?: boolean
  caption: string
}) {
  const product = PRODUCT[s.kind] ?? s.kind
  return (
    <div
      role="region"
      aria-label={`${s.name} libraries`}
      tabIndex={0}
      className="relative overflow-x-auto rounded-md border border-line"
    >
      <table className="w-full min-w-[460px] border-collapse text-sm">
        <caption className="t-label px-3 pt-2.5 text-left">{caption}</caption>
        <thead>
          <tr>
            {[`${product} library`, 'Root folder', 'Matched'].map((h) => (
              <th
                key={h}
                scope="col"
                className="border-b border-line px-3 py-2 text-left font-sans text-xs font-semibold text-text-2"
              >
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {s.libraries.length === 0 ? (
            <tr>
              <td colSpan={3} className="px-3 py-3 text-text-2">
                No libraries reported. They are read again with each health check, or test the connection now.
              </td>
            </tr>
          ) : (
            s.libraries.map((l) => (
              <tr key={l.key}>
                <td className="border-b border-line px-3 py-1.5">
                  <span className="flex flex-col">
                    <span className="font-semibold">{l.title}</span>
                    <span className="font-mono text-[11px] text-text-2">
                      {l.locations.join(' · ') || '—'}
                    </span>
                  </span>
                </td>
                <td className="border-b border-line px-3 py-1.5">
                  <label className="sr-only" htmlFor={`map-${s.id}-${l.key}`}>
                    Root folder for {l.title}
                  </label>
                  <select
                    id={`map-${s.id}-${l.key}`}
                    value={l.rootFolderId ?? ''}
                    aria-disabled={busy || undefined}
                    onChange={(e) => !busy && onMap(l.key, e.target.value ? Number(e.target.value) : null)}
                    className="min-h-11 phone:min-h-10 w-full max-w-[260px] truncate rounded-md border border-line-strong bg-dial-face px-2 font-mono text-[13px] text-text"
                  >
                    <option value="">Not mapped</option>
                    {roots.map((r) => (
                      <option key={r.id} value={r.id}>
                        ↔ {r.path}
                      </option>
                    ))}
                  </select>
                </td>
                <td
                  className={cx(
                    'border-b border-line px-3 py-1.5 font-mono text-xs',
                    l.warning ? 'text-warn' : l.rootFolderId ? 'text-ok' : 'text-text-2',
                  )}
                >
                  {l.warning ? (
                    // Field-notes item 21: a library mapped to a folder that isn't its own.
                    <span className="flex max-w-[280px] flex-col gap-0.5">
                      <span>▲ Check the mapping</span>
                      <span className="font-sans text-[12px] leading-snug text-text-2">{l.warning}</span>
                    </span>
                  ) : l.rootFolderId ? (
                    `✓ ${l.itemCount} ${l.kind === 'tv' ? 'series' : l.kind === 'music' ? 'artists' : 'titles'}`
                  ) : l.kind === 'other' ? (
                    '○ not mapped'
                  ) : (
                    <span className="flex max-w-[280px] flex-col gap-0.5">
                      <span>○ Not mapped</span>
                      <span className="font-sans text-[12px] leading-snug">
                        Pick its root folder so imports there refresh it.
                      </span>
                    </span>
                  )}
                </td>
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  )
}

function EditServer({ s, onClose }: { s: MediaServer; onClose: () => void }) {
  const returnFocus = useReturnFocus()
  const [name, setName] = useState(s.name)
  const [url, setUrl] = useState(s.url)
  const [token, setToken] = useState('')
  const product = PRODUCT[s.kind] ?? s.kind
  const save = useServerMutation(() =>
    unwrap(
      api.PATCH('/mediaservers/{id}', {
        params: { path: { id: s.id } },
        body: { name, url: url !== s.url ? url : undefined, token: token || undefined },
      }),
    ),
  )
  const remove = useServerMutation(() =>
    unwrap(api.DELETE('/mediaservers/{id}', { params: { path: { id: s.id } } })),
  )
  const [confirm, setConfirm] = useState(false)
  return (
    <Dialog.Root open onOpenChange={(o) => !o && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content
          onCloseAutoFocus={returnFocus}
          className="fixed left-1/2 top-[max(8vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[84vh] w-[min(560px,94vw)] -translate-x-1/2 flex-col gap-4 overflow-y-auto rounded-md border border-line-strong bg-panel p-6 outline-none"
        >
          <Dialog.Title className="t-section m-0">Edit {product}</Dialog.Title>
          <Dialog.Description className="m-0 text-sm text-text-2">
            A new address or {s.kind === 'plex' ? 'token' : 'API key'} is tested before it's saved.
          </Dialog.Description>
          <form
            className="flex flex-col gap-3.5"
            onSubmit={(e) => {
              e.preventDefault()
              save.mutate(undefined, { onSuccess: onClose })
            }}
          >
            <TextField label="Name" value={name} onChange={(e) => setName(e.target.value)} />
            {s.kind === 'plex' && s.connections.length ? (
              <SelectField
                label="Connection"
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                options={s.connections.map((c) => ({
                  value: c.uri,
                  label: `${c.local ? 'local' : c.relay ? 'relay' : 'remote'} · ${c.uri}`,
                }))}
              />
            ) : (
              <TextField label="Server address" mono value={url} onChange={(e) => setUrl(e.target.value)} />
            )}
            {s.kind === 'plex' ? null : (
              <TextField
                label="New API key"
                type="password"
                autoComplete="off"
                value={token}
                placeholder={`Saved ••••${s.tokenLast4} · leave empty to keep`}
                onChange={(e) => setToken(e.target.value)}
              />
            )}
            <InlineProblem error={save.error ?? remove.error} />
            <div className="flex flex-wrap justify-between gap-2.5">
              {confirm ? (
                <span className="flex flex-wrap items-center gap-2">
                  <span className="text-sm text-text-2">The server and its media are untouched.</span>
                  <Button
                    variant="danger"
                    busy={remove.isPending}
                    onClick={() => remove.mutate(undefined, { onSuccess: onClose })}
                  >
                    Yes, disconnect
                  </Button>
                </span>
              ) : (
                <Button variant="danger" onClick={() => setConfirm(true)}>
                  Disconnect
                </Button>
              )}
              <span className="flex gap-2.5">
                <Dialog.Close asChild>
                  <Button variant="secondary">Cancel</Button>
                </Dialog.Close>
                <Button variant="primary" type="submit" busy={save.isPending}>
                  Save
                </Button>
              </span>
            </div>
          </form>
          <Dialog.Close
            aria-label="Close"
            className="absolute right-2 top-2 flex h-11 w-11 items-center justify-center rounded-md border-0 bg-transparent text-text-2"
          >
            <CloseIcon />
          </Dialog.Close>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

/** Connect Jellyfin (or the Emby stub): address plus API key, or an admin sign-in. */
export function KeyServerForm({
  kind,
  onDone,
}: {
  kind: 'jellyfin' | 'emby'
  onDone?: (s?: MediaServer) => void
}) {
  const [url, setUrl] = useState('')
  const [key, setKey] = useState('')
  const [user, setUser] = useState('')
  const [pass, setPass] = useState('')
  const [mode, setMode] = useState<'key' | 'user'>('key')
  const product = PRODUCT[kind]!
  const save = useServerMutation(() =>
    kind === 'jellyfin'
      ? unwrap(
          api.POST('/mediaservers/jellyfin', {
            body: mode === 'key' ? { url, apiKey: key } : { url, username: user, password: pass },
          }),
        )
      : unwrap(api.POST('/mediaservers/emby', { body: { url, apiKey: key } })),
  )
  const err = save.error instanceof ApiError ? save.error : null
  const byKey = mode === 'key' || kind === 'emby'
  // Signing in as an administrator: the server flags a missing username or
  // password as a missing key (there is no key box here), so each empty
  // box says what it needs (137 W1-8).
  const userErr =
    err && !byKey
      ? (err.field('username') ??
        (user.trim() ? undefined : err.field('apiKey') && 'Type the username of a Jellyfin administrator.'))
      : undefined
  const passErr =
    err && !byKey
      ? (err.field('password') ??
        (pass ? undefined : err.field('apiKey') && 'Type that administrator’s password.'))
      : undefined
  // Anything no box on screen speaks for is said under the form.
  const shown = byKey
    ? !!(err?.field('url') ?? err?.field('apiKey'))
    : !!(err?.field('url') ?? userErr ?? passErr)
  return (
    <form
      className="flex flex-col gap-3.5"
      aria-label={`Connect ${product}`}
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(undefined, { onSuccess: (s) => onDone?.(s as MediaServer) })
      }}
    >
      <TextField
        label="Server URL"
        mono
        type="url"
        placeholder={kind === 'jellyfin' ? 'http://192.0.2.10:8096' : 'http://emby.home.lan:8096'}
        value={url}
        onChange={(e) => setUrl(e.target.value)}
        error={err?.field('url')}
        required
      />
      {kind === 'jellyfin' ? (
        <div role="group" aria-label="How to sign in to Jellyfin" className="flex gap-2">
          {(
            [
              ['key', 'API key'],
              ['user', 'Admin username and password'],
            ] as const
          ).map(([m, label]) => (
            <button
              key={m}
              type="button"
              aria-pressed={mode === m}
              onClick={() => setMode(m)}
              className={cx(
                'min-h-11 phone:min-h-10 rounded-md border px-3 text-sm',
                mode === m
                  ? 'border-brass bg-brass font-bold text-brass-ink'
                  : 'border-line-strong bg-panel text-text',
              )}
            >
              {label}
            </button>
          ))}
        </div>
      ) : null}
      {byKey ? (
        <TextField
          label="API key"
          type="password"
          autoComplete="off"
          value={key}
          onChange={(e) => setKey(e.target.value)}
          help={
            kind === 'jellyfin'
              ? 'Create one in Jellyfin under Dashboard · API Keys.'
              : 'Find the key in Emby under Advanced, API keys.'
          }
          error={err?.field('apiKey')}
        />
      ) : (
        <>
          <TextField
            label="Username"
            autoComplete="off"
            value={user}
            onChange={(e) => setUser(e.target.value)}
            error={userErr}
          />
          <TextField
            label="Password"
            type="password"
            autoComplete="off"
            value={pass}
            onChange={(e) => setPass(e.target.value)}
            help="Used once to get a token; the password isn't kept."
            error={passErr}
          />
        </>
      )}
      {err && !shown ? <InlineProblem error={err} /> : null}
      <div>
        <Button variant="primary" type="submit" busy={save.isPending}>
          Test and save
        </Button>
      </div>
    </form>
  )
}

/** Connect Plex: sign in with plex.tv (PIN), pick a server and a connection. */
export function PlexConnect({ onDone }: { onDone?: (s: MediaServer) => void }) {
  const pin = usePlexPin('connect')
  const [chosen, setMachine] = useState('')
  const [conn, setConn] = useState('')
  const servers = pin.flow?.done ? pin.flow.servers : []
  const machine = chosen || servers.find((s) => !s.connected)?.machineId || ''
  const connect = useServerMutation(() =>
    unwrap(
      api.POST('/mediaservers/plex/connect', {
        body: { flowId: pin.flow!.id, machineId: machine, connectionUri: conn || undefined },
      }),
    ),
  )
  const picked = servers.find((s) => s.machineId === machine)
  if (!pin.flow?.done) {
    return (
      <div className="flex flex-col gap-3">
        <p className="m-0 text-sm leading-normal text-text-2">
          Sign in on plex.tv in the window that opens, then pick your server here. There's no token to copy,
          and your plex.tv password never reaches StayArrwhile.
        </p>
        <div>
          <Button variant="primary" busy={pin.busy} onClick={() => void pin.start()}>
            {pin.busy ? 'Waiting for plex.tv…' : 'Sign in with plex.tv'}
          </Button>
        </div>
        {pin.busy ? (
          <p role="status" className="m-0 font-mono text-xs text-text-2">
            ◐ Approve StayArrwhile in the plex.tv window. Code {pin.flow?.code ?? '…'}.{' '}
            {pin.flow ? (
              <a
                href={pin.flow.authUrl}
                target="_blank"
                rel="noreferrer"
                className="underline underline-offset-2"
              >
                Open plex.tv again
              </a>
            ) : null}
          </p>
        ) : null}
        <InlineProblem error={pin.error} />
      </div>
    )
  }
  return (
    <form
      className="flex flex-col gap-3.5"
      aria-label="Pick a Plex server"
      onSubmit={(e) => {
        e.preventDefault()
        connect.mutate(undefined, {
          onSuccess: (s) => {
            pin.reset()
            onDone?.(s as MediaServer)
          },
        })
      }}
    >
      <p role="status" className="m-0 font-mono text-xs text-ok">
        ✓ Signed in to plex.tv as {pin.flow.account} · {servers.length}{' '}
        {servers.length === 1 ? 'server' : 'servers'}
      </p>
      {servers.length === 0 ? (
        <p className="m-0 text-sm text-warn">
          ▲ That account has no Plex Media Server. Sign in with the account that owns the server.
        </p>
      ) : (
        <>
          <SelectField
            label="Server"
            value={machine}
            onChange={(e) => {
              setMachine(e.target.value)
              setConn('')
            }}
            options={servers.map((s) => ({
              value: s.machineId,
              label: `${s.name} · ${s.version}${s.owned ? '' : ' · shared with you'}${s.connected ? ' · already connected' : ''}`,
            }))}
          />
          <SelectField
            label="Connection"
            help="Local addresses are tried first; relays only if you pick one."
            value={conn}
            onChange={(e) => setConn(e.target.value)}
            options={[
              { value: '', label: 'Try in order (local first)' },
              ...(picked?.connections ?? []).map((c) => ({
                value: c.uri,
                label: `${c.local ? 'local' : c.relay ? 'relay' : 'remote'} · ${c.uri}`,
              })),
            ]}
          />
        </>
      )}
      <InlineProblem error={connect.error} />
      <div className="flex gap-2.5">
        <Button
          variant="primary"
          type="submit"
          disabled={!machine || picked?.connected}
          busy={connect.isPending}
        >
          Connect {picked?.name ?? 'Plex'}
        </Button>
        <Button variant="secondary" onClick={pin.reset}>
          Start again
        </Button>
      </div>
    </form>
  )
}

/** Media servers section of Settings · Connections. */
export function MediaServersSection({ onAdd }: { onAdd: (kind: 'jellyfin' | 'plex' | 'emby') => void }) {
  const q = useQuery(mediaServersQuery)
  const settings = q.data?.settings
  const put = useServerMutation((b: Schemas['MediaServerSettings']) =>
    unwrap(api.PUT('/mediaservers/settings', { body: b })),
  )
  const servers = q.data?.servers ?? []
  const roots = q.data?.rootFolders ?? []
  const hasEmby = servers.some((s) => s.kind === 'emby')
  return (
    <SettingsGroup
      id="media-servers"
      title="Media servers"
      stacked
      help={`${servers.length} connected. StayArrwhile manages the library; Jellyfin, Plex or Emby play it, and the household can sign in with them.`}
    >
      <div className="flex flex-wrap items-end justify-between gap-3">
        {settings ? (
          <div role="group" aria-label="Play hands off to" className="flex items-center gap-2">
            <span className="text-sm font-semibold">Play opens</span>
            <span className="flex overflow-hidden rounded-md border border-line-strong">
              {(
                [
                  ['jellyfin', 'Jellyfin'],
                  ['plex', 'Plex'],
                  ['ask', 'Ask each time'],
                ] as const
              ).map(([v, label]) => (
                <button
                  key={v}
                  type="button"
                  aria-pressed={settings.playOpens === v}
                  onClick={() => put.mutate({ ...settings, playOpens: v })}
                  className={cx(
                    'h-11 phone:h-10 border-0 px-3 text-sm',
                    settings.playOpens === v
                      ? 'bg-brass font-bold text-brass-ink'
                      : 'bg-panel font-semibold text-text',
                  )}
                >
                  {label}
                </button>
              ))}
            </span>
          </div>
        ) : null}
      </div>
      <InlineProblem error={q.error ?? put.error} />
      {servers.length ? (
        <DividedGrid rounded="md" cols={{ lg: 2 }}>
          {servers.map((s) => (
            <ServerCard key={s.id} s={s} roots={roots} />
          ))}
        </DividedGrid>
      ) : (
        <p className="m-0 rounded-md border border-dashed border-line-strong p-5 text-sm text-text-2">
          No media server yet. StayArrwhile still manages the library, but “Play” has nowhere to hand off and
          nothing is refreshed after an import.
        </p>
      )}
      {settings ? (
        <div className="flex items-center justify-between gap-4 rounded-md border border-line bg-panel p-4">
          <span className="flex flex-col gap-1">
            <span className="font-semibold">Household signs in with their media server account</span>
            <span className="text-[13px] text-text-2">
              {settings.householdSignIn
                ? 'Anyone with an account on a connected server can sign in and ask for titles. You approve requests.'
                : 'Only accounts you invite can sign in.'}
            </span>
          </span>
          <Switch
            checked={settings.householdSignIn}
            onCheckedChange={(v) => put.mutate({ ...settings, householdSignIn: v })}
            label="Household signs in with their media server account"
          />
        </div>
      ) : null}
      {hasEmby ? null : (
        <div className="flex flex-wrap items-center gap-4 rounded-md border border-dashed border-line-strong p-4">
          <span
            aria-hidden="true"
            className="flex h-11 w-11 items-center justify-center rounded-full border border-line-strong"
          >
            <span className="h-3.5 w-3.5 rounded-full border border-line-strong" />
          </span>
          <span className="flex min-w-[220px] flex-1 flex-col gap-0.5">
            <span className="flex flex-wrap items-center gap-2">
              <span className="font-semibold">Emby</span>
              <span className="font-mono text-[11px] text-text-2">○ NOT CONNECTED · OPTIONAL</span>
            </span>
            <span className="text-[13px] text-text-2">
              For someone in the house who uses Emby. The card and mapping are ready; the connector itself
              arrives later.
            </span>
          </span>
          <Button variant="secondary" onClick={() => onAdd('emby')}>
            Connect Emby
          </Button>
        </div>
      )}
    </SettingsGroup>
  )
}

/** The "Add connection" picker and form (D2Connections). */
export function AddConnection({
  pick,
  setPick,
  onClient,
}: {
  pick: string
  setPick: (p: string) => void
  onClient: (kind: 'new-qbittorrent' | 'new-sabnzbd') => void
}) {
  const groups: Array<{
    name: string
    items: Array<{ id: string; name: string; note: string; soon?: string }>
  }> = [
    {
      name: 'Media servers',
      items: [
        { id: 'jellyfin', name: 'Jellyfin', note: 'API key or admin sign-in' },
        { id: 'plex', name: 'Plex', note: 'sign in with plex.tv' },
        { id: 'emby', name: 'Emby', note: 'optional third server' },
      ],
    },
    {
      name: 'Download clients',
      items: [
        { id: 'qbittorrent', name: 'qBittorrent', note: 'torrent' },
        { id: 'sabnzbd', name: 'SABnzbd', note: 'usenet' },
        { id: 'nzbget', name: 'NZBGet', note: 'usenet', soon: 'arrives in a later phase' },
        { id: 'transmission', name: 'Transmission', note: 'torrent', soon: 'arrives in a later phase' },
      ],
    },
    {
      name: 'Other services',
      items: [
        { id: 'opensubtitles', name: 'OpenSubtitles', note: 'subtitles' },
        {
          id: 'flaresolverr',
          name: 'FlareSolverr',
          note: 'challenge solver',
          soon: 'managed under Settings · Indexers',
        },
      ],
    },
  ]
  const item = groups.flatMap((g) => g.items).find((i) => i.id === pick)
  return (
    <SettingsGroup
      id="add-connection"
      title="Add connection"
      stacked
      help="Pick a type, fill in where it lives, and test it; it is saved once the test passes."
    >
      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)]">
        <div className="flex flex-col gap-4">
          {groups.map((g) => (
            <div key={g.name} role="group" aria-label={g.name} className="flex flex-col gap-1.5">
              <span className="t-label">{g.name}</span>
              <span className="grid gap-2 sm:grid-cols-2 phone:gap-1.5">
                {g.items.map((it) => (
                  <button
                    key={it.id}
                    type="button"
                    aria-pressed={pick === it.id}
                    onClick={() => {
                      if (it.id === 'qbittorrent' || it.id === 'sabnzbd')
                        onClient(it.id === 'qbittorrent' ? 'new-qbittorrent' : 'new-sabnzbd')
                      else setPick(it.id)
                    }}
                    className={cx(
                      'flex min-h-12 flex-col items-start justify-center rounded-md border px-3 py-2 text-left',
                      pick === it.id ? 'border-brass bg-panel-active' : 'border-line-strong bg-panel',
                    )}
                  >
                    <span className="flex items-center gap-2 font-semibold text-text">
                      <span
                        aria-hidden="true"
                        className={cx(
                          'h-1.5 w-1.5 rounded-full border',
                          pick === it.id ? 'border-brass bg-brass' : 'border-line-strong',
                        )}
                      />
                      {it.name}
                    </span>
                    <span className="font-mono text-[11px] text-text-2">
                      {it.soon ? `○ ${it.soon}` : it.note}
                    </span>
                  </button>
                ))}
              </span>
            </div>
          ))}
        </div>
        <div className="flex flex-col gap-3 rounded-md border border-line bg-panel p-5">
          {item ? (
            <>
              <span className="t-label">
                {pick === 'jellyfin' || pick === 'plex' || pick === 'emby'
                  ? 'Media server'
                  : pick === 'opensubtitles'
                    ? 'Subtitle provider'
                    : item.note}
              </span>
              <h3 className="m-0 text-xl font-semibold">{item.name}</h3>
              {item.soon ? (
                <p className="m-0 text-sm text-text-2">
                  {item.name} {item.soon}.
                </p>
              ) : pick === 'opensubtitles' ? (
                <OpenSubtitlesForm onDone={() => setPick('')} />
              ) : pick === 'plex' ? (
                <PlexConnect onDone={() => setPick('')} />
              ) : pick === 'jellyfin' || pick === 'emby' ? (
                <>
                  <p className="m-0 text-sm text-text-2">
                    {pick === 'jellyfin'
                      ? 'Maps its libraries to your root folders and rescans just the folder that changed after each import.'
                      : 'Maps its TV, Films and Music libraries to your root folders and refreshes them after each import, once the connector arrives.'}
                  </p>
                  <KeyServerForm kind={pick} onDone={() => setPick('')} />
                </>
              ) : null}
            </>
          ) : (
            <p className="t-body m-0 text-text-2">Pick something to connect on the left.</p>
          )}
        </div>
      </div>
    </SettingsGroup>
  )
}
