import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api, unwrap, type Schemas } from '@/api/client'
import { clientsQuery, queueQuery } from '@/api/films'
import { mediaServersQuery, useServerMutation, type MediaServer } from '@/api/household'
import { Button, ConnectionCard, cx, HairlineGrid, StatusPill, Switch } from '@/components/primitives'
import { ClientCard, ClientDialog, Mappings } from '@/features/settings/ConnectionsPage'
import { KeyServerForm, PlexConnect } from '@/features/settings/MediaServers'
import { InlineProblem } from '@/features/shell/ErrorPanel'

type Kind = 'jellyfin' | 'plex' | 'emby'
const CHOICES: Array<{ kind: Kind; name: string; off: string; connect: string }> = [
  {
    kind: 'jellyfin',
    name: 'Jellyfin',
    off: 'Connect with a server address and an API key.',
    connect: 'Connect Jellyfin',
  },
  {
    kind: 'plex',
    name: 'Plex',
    off: 'Sign in with plex.tv and pick a server. No token to copy.',
    connect: 'Sign in with plex.tv',
  },
  {
    kind: 'emby',
    name: 'Emby',
    off: 'Optional. Connect with a server address and an API key.',
    connect: 'Connect Emby',
  },
]
const SECTIONS: Array<{ label: string; kind: 'tv' | 'film' | 'music' }> = [
  { label: 'Series', kind: 'tv' },
  { label: 'Films', kind: 'film' },
  { label: 'Music', kind: 'music' },
]

/** Step 2: Jellyfin, Plex and Emby as equal choices; more than one may be connected. */
export function MediaServerStep() {
  const q = useQuery(mediaServersQuery)
  const servers = q.data?.servers ?? []
  const roots = q.data?.rootFolders ?? []
  const settings = q.data?.settings
  const [open, setOpen] = useState<Kind | null>(null)
  const put = useServerMutation((b: Schemas['MediaServerSettings']) =>
    unwrap(api.PUT('/mediaservers/settings', { body: b })),
  )
  const remove = useServerMutation((id: number) =>
    unwrap(api.DELETE('/mediaservers/{id}', { params: { path: { id } } })),
  )
  const byKind = (k: Kind) => servers.filter((s) => s.kind === k)
  const names = servers.map((s) => s.name)
  const libFor = (s: MediaServer | undefined, kind: string, path?: string) =>
    s?.libraries.find(
      (l) => l.kind === kind && l.rootFolderId != null && (!path || l.rootFolderPath === path),
    )
  const rootOf = (kind: string) => roots.find((r) => r.kind === kind)
  return (
    <div className="flex flex-col gap-7 p-4 wide:p-8">
      <HairlineGrid className="grid-cols-[repeat(auto-fit,minmax(280px,1fr))]">
        {CHOICES.map((c) => {
          const s = byKind(c.kind)[0]
          const mapped = s ? s.libraries.filter((l) => l.rootFolderId != null) : []
          return (
            <div key={c.kind} className="flex min-h-[212px] flex-col gap-3 bg-panel p-5">
              <span className="flex items-center justify-between gap-2">
                <span className="text-lg font-semibold">{c.name}</span>
                <StatusPill tone={s ? 'ok' : 'idle'} live>
                  {s ? 'Connected' : 'Not connected'}
                </StatusPill>
              </span>
              <span className="text-[15px] font-semibold">{s ? `“${s.name}”` : 'Not connected'}</span>
              <span className="font-mono text-xs text-text-2">{s?.url ?? '—'}</span>
              <span className={cx(s ? 'font-mono text-xs text-teal' : 'text-sm leading-normal text-text-2')}>
                {s
                  ? `${mapped.length} ${mapped.length === 1 ? 'library' : 'libraries'} mapped · ${mapped.map((l) => l.title).join(', ') || 'none yet'}`
                  : c.off}
              </span>
              <div className="mt-auto">
                {s ? (
                  <Button
                    variant="secondary"
                    aria-label={`Disconnect ${c.name}`}
                    busy={remove.isPending}
                    onClick={() => remove.mutate(s.id)}
                  >
                    Disconnect
                  </Button>
                ) : (
                  <Button
                    variant={open === c.kind ? 'secondary' : 'primary'}
                    aria-label={
                      c.kind === 'plex' ? 'Sign in with plex.tv to connect Plex' : `Connect ${c.name}`
                    }
                    aria-expanded={open === c.kind}
                    onClick={() => setOpen(open === c.kind ? null : c.kind)}
                  >
                    {c.connect}
                  </Button>
                )}
              </div>
            </div>
          )
        })}
      </HairlineGrid>
      {open ? (
        <section
          aria-label={`Connect ${CHOICES.find((c) => c.kind === open)!.name}`}
          className="flex flex-col gap-3 rounded-md border border-line bg-panel p-5"
        >
          <h2 className="t-section m-0">Connect {CHOICES.find((c) => c.kind === open)!.name}</h2>
          {open === 'plex' ? (
            <PlexConnect onDone={() => setOpen(null)} />
          ) : (
            <KeyServerForm kind={open} onDone={() => setOpen(null)} />
          )}
        </section>
      ) : null}
      <InlineProblem error={remove.error ?? put.error ?? q.error} />
      <p role="status" className="m-0 font-mono text-xs leading-relaxed text-text-2">
        {servers.length > 1
          ? `${servers.length} servers connected. “Play” offers each one, and new files are announced to all of them.`
          : servers.length === 1
            ? `1 server connected. “Play” hands off to ${names[0]}. Connect another at any time.`
            : '▲ No server connected. StayArrwhile still manages the library, but “Play” has nowhere to hand off.'}
      </p>
      <section aria-labelledby="lib-h" className="flex flex-col gap-3.5">
        <h2 id="lib-h" className="t-section m-0">
          Library mapping{' '}
          <span className="t-small font-sans font-normal">
            3 sections ·{' '}
            {servers.length
              ? `${servers.length} ${servers.length === 1 ? 'server' : 'servers'} · matched by folder`
              : 'no server connected'}
          </span>
        </h2>
        <div
          role="region"
          aria-label="Library mapping"
          tabIndex={0}
          className="relative overflow-x-auto rounded-md border border-line"
        >
          <table className="w-full min-w-[720px] border-collapse bg-panel text-sm">
            <thead>
              <tr>
                {[
                  'StayArrwhile section',
                  'Jellyfin library',
                  'Plex library',
                  'Emby library',
                  'Folder',
                  'Status',
                ].map((h) => (
                  <th
                    key={h}
                    scope="col"
                    className="border-b border-line px-3.5 py-2.5 text-left font-sans text-xs font-semibold text-text-2"
                  >
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {SECTIONS.map((sec) => {
                const root = rootOf(sec.kind)
                const cells = (['jellyfin', 'plex', 'emby'] as const).map((k) =>
                  libFor(byKind(k)[0], sec.kind, root?.path),
                )
                const n = cells.filter(Boolean).length
                return (
                  <tr key={sec.label}>
                    <td className="border-b border-line px-3.5 py-2.5 font-semibold">{sec.label}</td>
                    {cells.map((l, i) => (
                      <td
                        key={i}
                        className={cx(
                          'border-b border-line px-3.5 py-2.5 font-mono text-[13px]',
                          l ? 'text-text' : 'text-muted',
                        )}
                      >
                        {l?.title ?? '—'}
                      </td>
                    ))}
                    <td className="border-b border-line px-3.5 py-2.5 font-mono text-[13px]">
                      {root?.path ?? '▲ no root folder yet'}
                    </td>
                    <td className="border-b border-line px-3.5 py-2.5">
                      {servers.length ? (
                        <StatusPill tone={n === servers.length ? 'ok' : n ? 'warn' : 'idle'}>
                          {n ? `Mapped · ${n} of ${servers.length}` : 'Not mapped'}
                        </StatusPill>
                      ) : (
                        <StatusPill tone="idle">Not mapped</StatusPill>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
        {roots.length === 0 ? (
          <p className="m-0 text-sm text-text-2">
            Root folders are set in step 5; libraries are matched to them by folder, and you can change the
            mapping under Settings · Connections.
          </p>
        ) : null}
      </section>
      {settings ? (
        <div className="flex items-center justify-between gap-4 rounded-md border border-line bg-panel p-4">
          <span className="flex flex-col gap-1">
            <span className="font-semibold">Household signs in with their media server account</span>
            <span className="text-[13px] text-text-2">
              {settings.householdSignIn
                ? `Anyone with an account on ${names.length ? names.join(' or ') : 'a connected server'} can sign in and ask for titles. You approve requests.`
                : 'Only the owner can sign in. You can invite people later from Requests.'}
            </span>
          </span>
          <Switch
            checked={settings.householdSignIn}
            onCheckedChange={(v) => put.mutate({ ...settings, householdSignIn: v })}
            label="Household signs in with their media server account"
          />
        </div>
      ) : null}
    </div>
  )
}

/** Step 3: download clients, tested before they're saved, and the remote path mapping. */
export function ClientsStep() {
  const clients = useQuery(clientsQuery)
  const { data: queue } = useQuery(queueQuery)
  const [editing, setEditing] = useState<
    Schemas['DownloadClient'] | 'new-qbittorrent' | 'new-sabnzbd' | null
  >(null)
  const list = clients.data ?? []
  const has = (k: string) => list.some((c) => c.kind === k)
  const testAll = useMutation({
    mutationFn: () =>
      Promise.all(
        list.map((c) => unwrap(api.POST('/clients/{id}/test', { params: { path: { id: c.id } } }))),
      ),
  })
  return (
    <div className="flex flex-col gap-7 p-4 wide:p-8">
      <HairlineGrid className="grid-cols-[repeat(auto-fit,minmax(340px,1fr))]">
        {list.map((c) => (
          <ClientCard
            key={c.id}
            client={c}
            active={queue?.items.filter((i) => i.client === c.name && i.status === 'downloading').length ?? 0}
            speed={0}
            onEdit={() => setEditing(c)}
          />
        ))}
        {(['qbittorrent', 'sabnzbd'] as const)
          .filter((k) => !has(k))
          .map((k) => (
            <ConnectionCard
              key={k}
              name={k === 'qbittorrent' ? 'qBittorrent' : 'SABnzbd'}
              kind={k === 'qbittorrent' ? 'Torrent client' : 'Usenet client'}
              status={{ tone: 'idle', text: 'Not connected' }}
              rows={[
                { k: 'categories', v: 'stayarr-tv · stayarr-films · stayarr-music' },
                { k: 'used for', v: k === 'qbittorrent' ? 'Torznab indexers' : 'Newznab indexers' },
              ]}
              actions={
                <Button
                  variant="primary"
                  size="sm"
                  aria-label={`Connect ${k === 'qbittorrent' ? 'qBittorrent' : 'SABnzbd'}`}
                  onClick={() => setEditing(k === 'qbittorrent' ? 'new-qbittorrent' : 'new-sabnzbd')}
                >
                  Connect
                </Button>
              }
            />
          ))}
      </HairlineGrid>
      {list.length ? (
        <div className="flex flex-wrap items-center gap-3">
          <Button variant="secondary" busy={testAll.isPending} onClick={() => testAll.mutate()}>
            {testAll.isSuccess ? '✓ All clients answered' : 'Test every client'}
          </Button>
          <InlineProblem error={testAll.error} />
        </div>
      ) : (
        <p className="m-0 font-mono text-xs text-text-2">
          ▲ No client yet. Grabs wait until one is connected.
        </p>
      )}
      <Mappings />
      <p className="m-0 text-sm leading-normal text-text-2">
        Needed when a client runs in its own container or on another machine and names the download folder
        differently. Keeping downloads on the same disk as the library lets imports use hardlinks.
      </p>
      {editing ? <ClientDialog editing={editing} onClose={() => setEditing(null)} /> : null}
    </div>
  )
}
