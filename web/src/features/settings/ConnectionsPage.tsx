import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Dialog } from 'radix-ui'
import { useEffect, useRef, useState } from 'react'
import { api, ApiError, unwrap, type Schemas } from '@/api/client'
import { clientsQuery, filmKeys, mappingsQuery, queueQuery } from '@/api/films'
import {
  Button,
  ConnectionCard,
  SelectField,
  StatusText,
  SwitchRow,
  TextField,
} from '@/components/primitives'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { useFocusFirstInvalid } from '@/features/shell/useFocusFirstInvalid'
import { OnThisPageLayout, Page, PageHead, SettingsGroup, DividedGrid } from '@/components/v2'
import { PageIcon } from '@/features/shell/pageIcons'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { mediaServersQuery } from '@/api/household'
import { AddConnection, MediaServersSection } from './MediaServers'
import { SubtitleProvidersSection } from './SubtitleProviders'
import { useReturnFocus } from '@/lib/useReturnFocus'

type Client = Schemas['DownloadClient']
type ClientInput = Schemas['DownloadClientInput']

const MB = 1024 * 1024

/** Settings · Connections (D2Connections): media servers, download clients, subtitle providers, remote path mappings and the add-connection picker. */
export function ConnectionsPage() {
  usePageTitle('Connections')
  const clients = useQuery(clientsQuery)
  const { data: queue } = useQuery(queueQuery)
  const servers = useQuery(mediaServersQuery)
  const [editing, setEditing] = useState<Client | 'new-qbittorrent' | 'new-sabnzbd' | null>(null)
  const [pick, setPick] = useState('')
  const n = (servers.data?.servers.length ?? 0) + (clients.data?.length ?? 0)
  const addKind = (k: string) => {
    setPick(k)
    window.requestAnimationFrame(() =>
      document.getElementById('add-connection')?.scrollIntoView({ block: 'start' }),
    )
  }
  return (
    <Page>
      <PageHead
        title="Connections"
        icon={<PageIcon path="/settings/connections" size={26} />}
        lede={
          <>
            {n ? `${n} connected` : 'Nothing connected yet'}: the media servers that play, the clients that
            download, subtitle providers, and path mappings between them.{' '}
            <StatusText tone={n ? 'ok' : 'idle'}>{n} connected · Emby optional</StatusText>
          </>
        }
        saves="Each connection is tested, then saved, from its own form or dialog."
        actions={
          <Button variant="primary" onClick={() => addKind(pick || 'jellyfin')}>
            Add connection
          </Button>
        }
      />
      <OnThisPageLayout
        items={[
          { id: 'media-servers', label: 'Media servers' },
          { id: 'download-clients', label: 'Download clients' },
          { id: 'subtitle-providers', label: 'Subtitle providers' },
          { id: 'path-mappings', label: 'Remote path mappings' },
          { id: 'add-connection', label: 'Add a connection' },
        ]}
      >
        <MediaServersSection onAdd={addKind} />
        <SettingsGroup
          id="download-clients"
          title="Download clients"
          stacked
          help="Where grabs go: qBittorrent for torrents, SABnzbd for usenet. Each is tested before it is saved."
        >
          <div className="flex flex-wrap items-end justify-between gap-3">
            <span className="flex gap-2">
              <Button variant="secondary" onClick={() => setEditing('new-qbittorrent')}>
                Add qBittorrent
              </Button>
              <Button variant="secondary" onClick={() => setEditing('new-sabnzbd')}>
                Add SABnzbd
              </Button>
            </span>
          </div>
          {clients.error ? <ErrorPanel error={clients.error} onRetry={() => void clients.refetch()} /> : null}
          {clients.data && clients.data.length === 0 ? (
            <p className="t-body m-0 text-text-2">
              No download clients yet. Add qBittorrent for torrents or SABnzbd for usenet; StayArrwhile tests
              the connection before saving.
            </p>
          ) : null}
          <div className="grid gap-4 lg:grid-cols-2">
            {clients.data?.map((c) => {
              const active =
                queue?.items.filter((i) => i.client === c.name && i.status === 'downloading') ?? []
              const speed = active.reduce((a, i) => a + i.speedBps, 0)
              return (
                <ClientCard
                  key={c.id}
                  client={c}
                  active={active.length}
                  speed={speed}
                  onEdit={() => setEditing(c)}
                />
              )
            })}
          </div>
        </SettingsGroup>
        <SubtitleProvidersSection onSetUp={() => addKind('opensubtitles')} />
        <Mappings />
        <AddConnection pick={pick} setPick={setPick} onClient={(k) => setEditing(k)} />
      </OnThisPageLayout>
      {editing ? <ClientDialog editing={editing} onClose={() => setEditing(null)} /> : null}
    </Page>
  )
}

export function ClientCard({
  client,
  active,
  speed,
  onEdit,
}: {
  client: Client
  active: number
  speed: number
  onEdit: () => void
}) {
  const [tested, setTested] = useState<string | null>(null)
  const test = useMutation({
    mutationFn: () => unwrap(api.POST('/clients/{id}/test', { params: { path: { id: client.id } } })),
    onSuccess: (r) => setTested(r.version),
  })
  return (
    <ConnectionCard
      name={client.name}
      kind={client.kind === 'qbittorrent' ? 'qBittorrent · torrents' : 'SABnzbd · usenet'}
      status={
        !client.enabled
          ? { tone: 'idle', text: 'Disabled' }
          : test.isError
            ? { tone: 'error', text: 'Test failed' }
            : tested
              ? { tone: 'ok', text: `Connected · ${tested}`, symbol: '✓' }
              : { tone: 'ok', text: active ? `${active} active · ${(speed / MB).toFixed(1)} MB/s` : 'Ready' }
      }
      rows={[
        {
          k: 'address',
          v: `${client.useSsl ? 'https' : 'http'}://${client.host}:${client.port}${client.urlBase ? '/' + client.urlBase : ''}`,
        },
        {
          k: 'categories',
          v: `films ${client.category} · series ${client.tvCategory} · music ${client.musicCategory || 'stayarr-music'}`,
        },
        {
          k: client.kind === 'qbittorrent' ? 'password' : 'api key',
          v: client.secretLast4 ? `••••${client.secretLast4}` : 'not set',
        },
        {
          k: 'after import',
          v: client.removeCompleted
            ? client.kind === 'qbittorrent'
              ? 'remove with files once seeding stops'
              : 'remove with files'
            : 'keep in client',
        },
      ]}
      note={
        <>
          {test.error ? <InlineProblem error={test.error} /> : null}
          {client.enabled ? <ClientFolders client={client} /> : null}
        </>
      }
      actions={
        <>
          <Button variant="secondary" size="sm" busy={test.isPending} onClick={() => test.mutate()}>
            {tested ? '✓ Tested' : 'Test'}
          </Button>
          <Button variant="quiet" size="sm" onClick={onEdit}>
            Edit
          </Button>
        </>
      }
      active={active > 0}
    />
  )
}

export function ClientDialog({
  editing,
  onClose,
}: {
  editing: Client | 'new-qbittorrent' | 'new-sabnzbd'
  onClose: () => void
}) {
  const returnFocus = useReturnFocus()
  const qc = useQueryClient()
  const existing = typeof editing === 'string' ? null : editing
  const kind = existing?.kind ?? (editing === 'new-sabnzbd' ? 'sabnzbd' : 'qbittorrent')
  const [f, setF] = useState<ClientInput>({
    kind,
    name: existing?.name ?? (kind === 'sabnzbd' ? 'SABnzbd' : 'qBittorrent'),
    host: existing?.host ?? '',
    port: existing?.port ?? (kind === 'sabnzbd' ? 8085 : 8080),
    useSsl: existing?.useSsl ?? false,
    urlBase: existing?.urlBase ?? '',
    username: existing?.username ?? (kind === 'qbittorrent' ? 'admin' : ''),
    secret: '',
    category: existing?.category ?? 'stayarr-films',
    tvCategory: existing?.tvCategory ?? 'stayarr-tv',
    musicCategory: existing?.musicCategory || 'stayarr-music',
    priority: existing?.priority ?? 1,
    enabled: existing?.enabled ?? true,
    removeCompleted: existing?.removeCompleted ?? true,
  })
  const [tested, setTested] = useState('')
  const [warnings, setWarnings] = useState<string[]>([])
  const test = useMutation({
    mutationFn: () =>
      unwrap(
        api.POST('/clients/test', {
          body: { ...f, ...(existing ? { id: existing.id } : {}) } as ClientInput,
        }),
      ),
    onSuccess: (r) => {
      setTested(r.version)
      setWarnings(r.warnings ?? [])
    },
  })
  const save = useMutation({
    mutationFn: () =>
      existing
        ? unwrap(api.PUT('/clients/{id}', { params: { path: { id: existing.id } }, body: f }))
        : unwrap(api.POST('/clients', { body: f })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: filmKeys.clients })
      onClose()
    },
  })
  const remove = useMutation({
    mutationFn: () => unwrap(api.DELETE('/clients/{id}', { params: { path: { id: existing!.id } } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: filmKeys.clients })
      void qc.invalidateQueries({ queryKey: filmKeys.queue })
      onClose()
    },
  })
  // Remove asks once more (item 137, W1-2). The server refuses while the
  // client has downloads on their way, and says what to do instead.
  const [confirming, setConfirming] = useState(false)
  const confirmRef = useRef<HTMLButtonElement>(null)
  const removeRef = useRef<HTMLButtonElement>(null)
  const askedOnce = useRef(false)
  useEffect(() => {
    // Focus follows the question: to Remove when asked, back when kept.
    if (confirming) confirmRef.current?.focus()
    else if (askedOnce.current) removeRef.current?.focus()
    askedOnce.current = askedOnce.current || confirming
  }, [confirming])
  const err = (save.error ?? test.error) instanceof ApiError ? ((save.error ?? test.error) as ApiError) : null
  const formRef = useRef<HTMLDivElement>(null)
  useFocusFirstInvalid(save.error ?? test.error, formRef)
  return (
    <Dialog.Root open onOpenChange={(o) => !o && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content
          onCloseAutoFocus={returnFocus}
          ref={formRef}
          className="fixed left-1/2 top-[max(6vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[88vh] w-[min(560px,94vw)] -translate-x-1/2 flex-col gap-4 overflow-y-auto rounded-md border border-line-strong bg-panel p-6 outline-none"
        >
          <Dialog.Title className="t-section m-0">
            {existing ? `Edit ${existing.name}` : `Add ${kind === 'sabnzbd' ? 'SABnzbd' : 'qBittorrent'}`}
          </Dialog.Title>
          <Dialog.Description className="m-0 text-sm text-text-2">
            {kind === 'sabnzbd'
              ? 'The API key is under Config · General in SABnzbd.'
              : 'Use the WebUI address and login from qBittorrent · Options · Web UI.'}{' '}
            Passwords and keys are stored encrypted.
          </Dialog.Description>
          <TextField
            label="Name"
            value={f.name}
            onChange={(e) => setF({ ...f, name: e.target.value })}
            error={err?.field('name')}
          />
          <div className="grid grid-cols-[1fr_120px] gap-3">
            <TextField
              label="Host"
              mono
              placeholder="192.0.2.20"
              value={f.host}
              onChange={(e) => setF({ ...f, host: e.target.value })}
              error={err?.field('host')}
            />
            <TextField
              label="Port"
              type="number"
              value={String(f.port)}
              onChange={(e) => setF({ ...f, port: Number(e.target.value) })}
              error={err?.field('port')}
            />
          </div>
          <TextField
            label="URL base (optional)"
            mono
            value={f.urlBase ?? ''}
            onChange={(e) => setF({ ...f, urlBase: e.target.value })}
          />
          <SwitchRow
            title="Use HTTPS"
            checked={!!f.useSsl}
            onCheckedChange={(v) => setF({ ...f, useSsl: v })}
          />
          {kind === 'qbittorrent' ? (
            <TextField
              label="Username"
              value={f.username ?? ''}
              onChange={(e) => setF({ ...f, username: e.target.value })}
            />
          ) : null}
          <TextField
            label={kind === 'sabnzbd' ? 'API key' : 'Password'}
            type="password"
            autoComplete="off"
            placeholder={existing?.secretLast4 ? `unchanged (••••${existing.secretLast4})` : ''}
            value={f.secret ?? ''}
            onChange={(e) => setF({ ...f, secret: e.target.value })}
            error={err?.field('secret')}
          />
          <TextField
            label="Film category"
            mono
            value={f.category ?? ''}
            onChange={(e) => setF({ ...f, category: e.target.value })}
            help="Film downloads go into this category, so StayArrwhile only tracks its own."
            error={err?.field('category')}
          />
          <TextField
            label="Series category"
            mono
            value={f.tvCategory ?? ''}
            onChange={(e) => setF({ ...f, tvCategory: e.target.value })}
            help="Series downloads go into this one."
            error={err?.field('tvCategory')}
          />
          <TextField
            label="Music category"
            mono
            value={f.musicCategory ?? ''}
            onChange={(e) => setF({ ...f, musicCategory: e.target.value })}
            help="Albums go into this one."
            error={err?.field('musicCategory')}
          />
          <SelectField
            label="Priority"
            value={String(f.priority ?? 1)}
            onChange={(e) => setF({ ...f, priority: Number(e.target.value) })}
            options={[1, 2, 3, 4, 5].map((n) => ({
              value: String(n),
              label: n === 1 ? '1 · first choice' : String(n),
            }))}
          />
          <SwitchRow
            title="Enabled"
            checked={f.enabled}
            onCheckedChange={(v) => setF({ ...f, enabled: v })}
          />
          <SwitchRow
            title="Remove after import"
            help={
              kind === 'qbittorrent'
                ? 'Once seeding stops, the torrent and its files are removed; the library keeps its own copy. Seeding only stops if qBittorrent has seeding limits: Options · BitTorrent · Seeding Limits, a ratio or a time, set to stop the torrent.'
                : 'From SABnzbd’s history, with the files it leaves behind.'
            }
            checked={!!f.removeCompleted}
            onCheckedChange={(v) => setF({ ...f, removeCompleted: v })}
          />
          <InlineProblem error={save.error ?? test.error ?? remove.error} />
          {tested ? (
            <p role="status" className="m-0 text-sm text-ok">
              <span aria-hidden="true">✓ </span>Connected · {tested}
            </p>
          ) : null}
          {warnings.map((w) => (
            <p key={w} className="m-0 text-sm">
              <span aria-hidden="true" className="text-warn">
                ▲{' '}
              </span>
              {w}
            </p>
          ))}
          <div className="flex flex-wrap justify-between gap-2">
            {existing && confirming ? (
              <span
                role="group"
                aria-label={`Remove ${existing.name}?`}
                className="flex flex-wrap items-center gap-2"
              >
                <span className="text-sm text-text-2">Remove {existing.name} and its download history?</span>
                <Button
                  variant="danger"
                  size="sm"
                  ref={confirmRef}
                  busy={remove.isPending}
                  onClick={() => remove.mutate()}
                >
                  Remove
                </Button>
                <Button
                  variant="quiet"
                  size="sm"
                  onClick={() => {
                    remove.reset()
                    setConfirming(false)
                  }}
                >
                  Keep it
                </Button>
              </span>
            ) : existing ? (
              <Button ref={removeRef} variant="quiet" onClick={() => setConfirming(true)}>
                Remove client
              </Button>
            ) : (
              <span />
            )}
            <span className="flex gap-2">
              <Button variant="secondary" busy={test.isPending} onClick={() => test.mutate()}>
                Test
              </Button>
              <Button variant="primary" busy={save.isPending} onClick={() => save.mutate()}>
                Save
              </Button>
            </span>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

const folderStatus: Record<
  Schemas['ClientFolder']['status'],
  { tone: 'ok' | 'warn' | 'error' | 'progress'; symbol: string; word: string }
> = {
  mapped: { tone: 'ok', symbol: '●', word: 'Mapped' },
  visible: { tone: 'ok', symbol: '●', word: 'Seen' },
  suggested: { tone: 'progress', symbol: '◐', word: 'Mapping suggested' },
  mapping_broken: { tone: 'error', symbol: '✕', word: 'Mapping broken' },
  unseen: { tone: 'warn', symbol: '▲', word: 'Not visible' },
}

const roleWord = { save: 'Saves to', incomplete: 'Incomplete in', category: 'Category folder' } as const

/**
 * Where the client saves, checked against what StayArrwhile sees, with the
 * mapping to add when it knows where the folder is mounted (field notes item 10).
 */
function ClientFolders({ client }: { client: Client }) {
  const qc = useQueryClient()
  const key = ['clients', client.id, 'folders'] as const
  const folders = useQuery({
    queryKey: key,
    queryFn: () => unwrap(api.GET('/clients/{id}/folders', { params: { path: { id: client.id } } })),
    staleTime: 30_000,
    retry: false,
  })
  const add = useMutation({
    mutationFn: (f: Schemas['ClientFolder']) =>
      unwrap(
        api.POST('/remote-path-mappings', {
          body: { host: client.host, remotePath: f.remotePath, localPath: f.localPath ?? '' },
        }),
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: filmKeys.mappings })
      void qc.invalidateQueries({ queryKey: key })
    },
  })
  if (folders.error) return <InlineProblem error={folders.error} />
  if (!folders.data?.length) return null
  return (
    <div className="flex flex-col gap-2">
      <span className="text-sm font-semibold">Folders</span>
      <ul className="m-0 flex list-none flex-col gap-2 p-0">
        {folders.data.map((f) => {
          const st = folderStatus[f.status]
          return (
            <li key={f.role + f.remotePath} className="flex flex-col gap-1 text-[13px] leading-normal">
              <span className="flex flex-wrap items-baseline gap-x-2">
                <span className="text-text-2">
                  {roleWord[f.role]}
                  {f.category ? ` (${f.category})` : ''}
                </span>
                <span className="break-all font-mono">{f.remotePath}</span>
                <StatusText tone={st.tone} symbol={st.symbol}>
                  {st.word}
                </StatusText>
              </span>
              <span className="text-text-2">{f.message}</span>
              {(f.status === 'suggested' || f.status === 'mapping_broken') && f.localPath ? (
                <span>
                  <Button
                    variant="secondary"
                    size="sm"
                    busy={add.isPending && add.variables?.remotePath === f.remotePath}
                    onClick={() => add.mutate(f)}
                  >
                    Add mapping {f.remotePath} → {f.localPath}
                  </Button>
                </span>
              ) : null}
            </li>
          )
        })}
      </ul>
      <InlineProblem error={add.error} />
    </div>
  )
}

export function Mappings() {
  const qc = useQueryClient()
  const { data } = useQuery(mappingsQuery)
  const [m, setM] = useState({ host: '', remotePath: '', localPath: '' })
  const add = useMutation({
    mutationFn: () => unwrap(api.POST('/remote-path-mappings', { body: m })),
    onSuccess: () => {
      setM({ host: '', remotePath: '', localPath: '' })
      void qc.invalidateQueries({ queryKey: filmKeys.mappings })
    },
  })
  const remove = useMutation({
    mutationFn: (id: number) =>
      unwrap(api.DELETE('/remote-path-mappings/{id}', { params: { path: { id } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: filmKeys.mappings }),
  })
  const err = add.error instanceof ApiError ? add.error : null
  useFocusFirstInvalid(add.error)
  return (
    <SettingsGroup
      id="path-mappings"
      title="Remote path mappings"
      help="When a client runs elsewhere (another container or machine) it reports its own paths. Map them to where StayArrwhile sees the same files, e.g. /downloads → /media/downloads. Each mapping saves as you add it."
    >
      {data && data.length > 0 ? (
        <DividedGrid as="ul" rounded="md">
          {data.map((r) => (
            <li
              key={r.id}
              className="flex flex-wrap items-center gap-3 bg-panel px-3 py-2 font-mono text-[13px]"
            >
              <span className="text-text-2">{r.host}</span>
              <span className="flex-1 break-all">
                {r.remotePath} <span className="text-teal">→</span> {r.localPath}
              </span>
              <Button
                variant="quiet"
                size="sm"
                aria-label={`Remove mapping ${r.remotePath}`}
                onClick={() => remove.mutate(r.id!)}
              >
                Remove
              </Button>
            </li>
          ))}
        </DividedGrid>
      ) : null}
      <form
        className="grid gap-3 sm:grid-cols-[1fr_1fr_1fr_auto] sm:items-end"
        onSubmit={(e) => {
          e.preventDefault()
          add.mutate()
        }}
      >
        <TextField
          label="Client host"
          mono
          value={m.host}
          onChange={(e) => setM({ ...m, host: e.target.value })}
          error={err?.field('host')}
        />
        <TextField
          label="Remote path"
          mono
          placeholder="/downloads"
          value={m.remotePath}
          onChange={(e) => setM({ ...m, remotePath: e.target.value })}
          error={err?.field('remotePath')}
        />
        <TextField
          label="Local path"
          mono
          placeholder="/media/downloads"
          value={m.localPath}
          onChange={(e) => setM({ ...m, localPath: e.target.value })}
        />
        <Button type="submit" variant="secondary" busy={add.isPending}>
          Add mapping
        </Button>
      </form>
      <InlineProblem error={add.error ?? remove.error} />
    </SettingsGroup>
  )
}
