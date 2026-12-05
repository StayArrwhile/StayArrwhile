import { useQuery } from '@tanstack/react-query'
import { useId, useState, type FormEvent } from 'react'
import type { Schemas } from '@/api/client'
import { migrateSourcesQuery, useProbe, useSaveSources, useScan, type MigrateProbe } from '@/api/migrate'
import { Button, LockIcon, Panel, TextField } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { AppStatusPill } from './pills'
import { DividedGrid } from '@/components/v2'

type Kind = Schemas['MigrateKind']

const APPS: Array<{ kind: Kind; name: string; port: number; where: string; becomes: string }> = [
  { kind: 'radarr', name: 'Radarr', port: 7878, where: 'Settings → General → Security', becomes: 'Films' },
  { kind: 'sonarr', name: 'Sonarr', port: 8989, where: 'Settings → General → Security', becomes: 'Series' },
  { kind: 'lidarr', name: 'Lidarr', port: 8686, where: 'Settings → General → Security', becomes: 'Music' },
  {
    kind: 'prowlarr',
    name: 'Prowlarr',
    port: 9696,
    where: 'Settings → General → Security',
    becomes: 'Indexers',
  },
  {
    kind: 'bazarr',
    name: 'Bazarr',
    port: 6767,
    where: 'Settings → General → Security',
    becomes: 'Subtitles',
  },
  { kind: 'seerr', name: 'Seerr', port: 5055, where: 'Settings → General', becomes: 'Requests' },
]

interface Row {
  kind: Kind
  url: string
  enabled: boolean
  key: string
  last4?: string
}

/** Where the old apps run: a host (or a URL per app) and each app's API key. */
export function SourcesForm(props: { scanError?: string; onCancel?: () => void }) {
  const { data: src, error } = useQuery(migrateSourcesQuery)
  if (error) return <InlineProblem error={error} />
  if (!src) return <p className="m-0 font-mono text-sm text-text-2">◐ Loading your apps…</p>
  return <Form src={src} {...props} />
}

function Form({
  src,
  scanError,
  onCancel,
}: {
  src: Schemas['MigrateSources']
  scanError?: string
  onCancel?: () => void
}) {
  const save = useSaveSources()
  const probe = useProbe()
  const scan = useScan()
  const [host, setHost] = useState(src.host)
  const [rows, setRows] = useState<Row[]>(() =>
    src.apps.map((a) => ({ kind: a.kind, url: a.url, enabled: a.enabled, key: '', last4: a.keyLast4 })),
  )
  const [probes, setProbes] = useState<Record<string, MigrateProbe>>({})
  const formId = useId()

  const setRow = (kind: Kind, patch: Partial<Row>) =>
    setRows((rs) => rs.map((r) => (r.kind === kind ? { ...r, ...patch } : r)))

  const changeHost = (h: string) => {
    const old = host
    setHost(h)
    // Apps still on their default address follow the host.
    setRows((rs) =>
      rs.map((r) => {
        const port = APPS.find((a) => a.kind === r.kind)?.port
        const def = old ? `http://${old}:${port}` : ''
        return !r.url || r.url === def ? { ...r, url: h ? `http://${h}:${port}` : '' } : r
      }),
    )
  }

  const body = (): Schemas['MigrateSourcesInput'] => ({
    host,
    apps: rows.map((r) => ({
      kind: r.kind,
      url: r.url,
      enabled: r.enabled,
      apiKey: r.key ? r.key : undefined,
    })),
  })

  const afterSave = (saved: Schemas['MigrateSources']) => {
    setRows((rs) =>
      rs.map((r) => ({ ...r, key: '', last4: saved.apps.find((a) => a.kind === r.kind)?.keyLast4 })),
    )
  }

  const look = () =>
    save.mutate(body(), {
      onSuccess: (saved) => {
        afterSave(saved)
        probe.mutate(undefined, {
          onSuccess: (ps) => setProbes(Object.fromEntries(ps.map((p) => [p.kind, p]))),
        })
      },
    })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate(body(), {
      onSuccess: (saved) => {
        afterSave(saved)
        scan.mutate()
      },
    })
  }

  const err = save.error ?? probe.error ?? scan.error

  return (
    <form id={formId} onSubmit={submit} className="flex flex-col gap-6" noValidate>
      <Panel className="flex flex-col gap-5">
        <div className="flex flex-col gap-2">
          <h2 className="t-section m-0">Where your apps run</h2>
          <p className="m-0 max-w-[720px] text-[15px] leading-normal text-text-2">
            Type the address of the machine your *arr apps run on. Each app gets its default port; change any
            address that differs (a different port, host or URL base). Leave out an app you don’t use.
          </p>
        </div>
        <div className="max-w-[420px]">
          <TextField
            label="Host"
            value={host}
            onChange={(e) => changeHost(e.target.value.trim())}
            placeholder="192.0.2.20"
            autoComplete="off"
            spellCheck={false}
            mono
            help="An IP address or name, such as 192.0.2.20 or nas.lan."
          />
        </div>
        <DividedGrid as="ul" aria-label="Apps to import from" rounded="md">
          {APPS.map((app) => {
            const r = rows.find((x) => x.kind === app.kind)
            if (!r) return null
            const p = probes[app.kind]
            return (
              <li key={app.kind} className="flex flex-col gap-3 bg-panel p-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="flex min-h-11 phone:min-h-10 items-center gap-3">
                    <input
                      id={`${formId}-${app.kind}`}
                      type="checkbox"
                      checked={r.enabled}
                      onChange={(e) => setRow(app.kind, { enabled: e.target.checked })}
                      className="h-5 w-5 cursor-pointer accent-[var(--brass)]"
                    />
                    <label htmlFor={`${formId}-${app.kind}`} className="flex cursor-pointer flex-col">
                      <span className="text-base font-bold">{app.name}</span>
                      <span className="font-mono text-[11px] tracking-[0.06em] text-text-2">
                        replaces → {app.becomes}
                      </span>
                    </label>
                  </span>
                  {p ? <AppStatusPill status={p.status} live /> : null}
                </div>
                {r.enabled ? (
                  <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(260px,1fr))]">
                    <TextField
                      label={`${app.name} address`}
                      value={r.url}
                      onChange={(e) => setRow(app.kind, { url: e.target.value.trim() })}
                      placeholder={`http://192.0.2.20:${app.port}`}
                      autoComplete="off"
                      spellCheck={false}
                      mono
                    />
                    <TextField
                      label={`${app.name} API key`}
                      type="password"
                      value={r.key}
                      onChange={(e) => setRow(app.kind, { key: e.target.value.trim() })}
                      placeholder={r.last4 ? `stored ••••${r.last4}` : 'paste the key'}
                      autoComplete="off"
                      spellCheck={false}
                      mono
                      help={
                        r.last4
                          ? `Stored encrypted (ends ${r.last4}). Paste a new one to replace it.`
                          : `In ${app.name}: ${app.where}.`
                      }
                    />
                  </div>
                ) : (
                  <p className="m-0 font-mono text-xs text-text-2">○ Left out of the import.</p>
                )}
                {p?.problem ? (
                  <p className="m-0 text-[13px] leading-normal text-text-2">
                    {p.problem}
                    {p.status === 'not-found' ? ` If you don’t use ${app.name}, untick it.` : ''}
                  </p>
                ) : p?.status === 'connected' ? (
                  <p className="m-0 font-mono text-xs text-teal">
                    {p.flavour ?? app.name} {p.version} answered.{p.warning ? ` ${p.warning}` : ''}
                  </p>
                ) : null}
              </li>
            )
          })}
        </DividedGrid>
        <p className="m-0 flex gap-2.5 text-sm leading-normal text-text-2">
          <LockIcon className="mt-0.5 flex-none text-teal" />
          <span>
            Read-only. StayArrwhile only sends GET requests to these apps and stores their keys encrypted.
            They keep running untouched.
          </span>
        </p>
      </Panel>
      {scanError ? (
        <p role="alert" className="m-0 rounded-md border border-error-edge p-4 text-sm text-error-text">
          <span aria-hidden="true">✕ </span>The last scan didn’t finish: {scanError}
        </p>
      ) : null}
      {err ? <InlineProblem error={err} /> : null}
      <div className="flex flex-wrap gap-3">
        <Button type="submit" variant="primary" size="lg" busy={save.isPending || scan.isPending}>
          Scan and plan a dry run
        </Button>
        <Button variant="secondary" size="lg" onClick={look} busy={probe.isPending}>
          Look for my apps
        </Button>
        {onCancel ? (
          <Button variant="quiet" size="lg" onClick={onCancel}>
            Back to the review
          </Button>
        ) : null}
      </div>
    </form>
  )
}
