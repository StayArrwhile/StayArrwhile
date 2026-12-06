import { useQuery } from '@tanstack/react-query'
import { AlertDialog } from 'radix-ui'
import { useEffect, useMemo, useState } from 'react'
import { ApiError, type Schemas } from '@/api/client'
import {
  apiKeyQuery,
  generalQuery,
  schedulesQuery,
  useRegenerateKey,
  useRevealKey,
  useSaveGeneral,
  useUpdateSchedule,
} from '@/api/queries'
import {
  Button,
  buttonClass,
  cx,
  SelectField,
  StatusText,
  SwitchRow,
  TextField,
} from '@/components/primitives'
import { musicStatusQuery } from '@/api/music'
import { formatClock } from '@/lib/format'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { UpdatesPanel } from './UpdatesPanel'
import { OnThisPageLayout, Page, PageHead, SettingsGroup, Skeleton } from '@/components/v2'
import { PageIcon } from '@/features/shell/pageIcons'
import { useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { SchedulerTable } from './SchedulerTable'
import { TMDBKey } from './TMDBKey'
import { TrustedProxiesField } from './TrustedProxiesField'

type General = Schemas['GeneralSettings']

const signInOptions = [
  { value: 'local+media', label: 'Local account + Jellyfin + Plex' },
  { value: 'local', label: 'Local account only' },
  { value: 'jellyfin', label: 'Jellyfin only' },
  { value: 'plex', label: 'Plex only' },
]
const artworkOptions = [1, 2, 5, 10, 20].map((n) => ({ value: String(n), label: `Keep ${n} GB` }))
const accents: Array<{ value: General['interface']['accent']; label: string; swatch: string }> = [
  { value: 'brass', label: 'Brass', swatch: 'bg-brass-house' },
  { value: 'teal', label: 'Teal', swatch: 'bg-teal' },
  { value: 'signal', label: 'Signal', swatch: 'bg-warn' },
  { value: 'mint', label: 'Mint', swatch: 'bg-ok' },
]

/** Settings · General: server, security & API key, scheduler, metadata, interface. */
export function GeneralSettingsPage() {
  const general = useQuery(generalQuery)
  const schedules = useQuery(schedulesQuery)
  const { now, summary } = useShell()
  // When a save went through by the server's clock (the shell's, which
  // ticks with the server's time), never the browser's (137 W1-16).
  const [savedNow, setSavedNow] = useState(0)
  const save = useSaveGeneral()
  const updateSchedule = useUpdateSchedule()
  const [draft, setDraft] = useState<General | null>(null)
  const [intervals, setIntervals] = useState<Record<string, number>>({})

  usePageTitle('General')

  const base = general.data?.settings
  const s = draft ?? base
  const dirty = useMemo(
    () =>
      (draft !== null && JSON.stringify(draft) !== JSON.stringify(base)) || Object.keys(intervals).length > 0,
    [draft, base, intervals],
  )

  // Warn before leaving with unsaved changes.
  useEffect(() => {
    if (!dirty) return
    const h = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', h)
    return () => window.removeEventListener('beforeunload', h)
  }, [dirty])

  if (general.error) {
    return (
      <Page>
        <PageHead title="General" icon={<PageIcon path="/settings/general" size={26} />} />
        <ErrorPanel error={general.error} onRetry={() => void general.refetch()} />
      </Page>
    )
  }

  const edit = <K extends keyof General>(group: K, patch: Partial<General[K]>) => {
    if (!s) return
    setDraft({ ...s, [group]: { ...s[group], ...patch } })
  }
  const discard = () => {
    setDraft(null)
    setIntervals({})
    save.reset()
  }
  const onSave = async () => {
    // Nothing changed: nothing is sent, and it doesn't claim to have saved (137 W1-16).
    if (!dirty) return
    try {
      if (draft) await save.mutateAsync(draft)
      for (const [kind, intervalS] of Object.entries(intervals)) {
        const sc = schedules.data?.find((x) => x.kind === kind)
        await updateSchedule.mutateAsync({ kind, intervalS, enabled: sc?.enabled ?? true })
      }
      setDraft(null)
      setIntervals({})
      setSavedNow(now)
    } catch {
      // Shown below via the mutation error.
    }
  }

  const err = save.error instanceof ApiError ? save.error : null
  const tz = general.data?.timeZone ?? summary?.timeZone ?? 'UTC'
  const overrides = general.data?.overrides ?? {}
  const savedAt = Math.max(general.data?.savedAt ?? 0, savedNow)
  const status = dirty ? (
    <StatusText tone="brass" symbol="◐">
      Unsaved changes
    </StatusText>
  ) : savedAt ? (
    <StatusText tone="ok">Saved {formatClock(savedAt, tz, s?.interface.clock24 ?? true)}</StatusText>
  ) : (
    <StatusText tone="idle">Defaults · not saved yet</StatusText>
  )

  return (
    <Page>
      <PageHead
        title="General"
        icon={<PageIcon path="/settings/general" size={26} />}
        lede="The server's address and name, sign-in, the scheduler, where titles and artwork come from, and how the interface looks."
        saves={
          <>
            Nothing here is saved until you press Save settings; Discard changes undoes your edits. Updates
            saves on its own. <span role="status">{status}</span>
          </>
        }
        actions={
          <>
            <Button variant="secondary" onClick={discard} aria-disabled={!dirty}>
              Discard changes
            </Button>
            <Button
              variant="primary"
              onClick={() => void onSave()}
              busy={save.isPending || updateSchedule.isPending}
              aria-disabled={!dirty}
            >
              {save.isPending ? 'Saving…' : 'Save settings'}
            </Button>
          </>
        }
      />
      {err ? <InlineProblem error={err} /> : null}
      {updateSchedule.error ? <InlineProblem error={updateSchedule.error} /> : null}

      {!s ? (
        <Skeleton shape="row" />
      ) : (
        <OnThisPageLayout
          items={[
            { id: 'server', label: 'Server' },
            { id: 'security', label: 'Security' },
            { id: 'scheduler', label: 'Scheduler' },
            { id: 'metadata', label: 'Metadata' },
            { id: 'interface', label: 'Interface' },
            { id: 'updates', label: 'Updates' },
          ]}
        >
          <SettingsGroup
            id="server"
            title="Server"
            help="Its name, and where it listens. The household and other apps use the public URL in links."
          >
            <TextField
              label="Instance name"
              mono
              value={s.server.instanceName}
              onChange={(e) => edit('server', { instanceName: e.target.value })}
              help="Shown in the browser tab and in notifications."
              error={err?.field('server.instanceName')}
            />
            <TextField
              label="Bind address"
              mono
              value={s.server.bind}
              disabled={!!overrides['server.bind']}
              onChange={(e) => edit('server', { bind: e.target.value })}
              help={
                overrides['server.bind']
                  ? `Set by ${overrides['server.bind']}. Change it where StayArrwhile is started.`
                  : 'All interfaces. Use 127.0.0.1 behind a reverse proxy on the same host.'
              }
              error={err?.field('server.bind')}
            />
            <TextField
              label="Port"
              mono
              inputMode="numeric"
              value={String(s.server.port)}
              disabled={!!overrides['server.port']}
              onChange={(e) => edit('server', { port: Number(e.target.value.replace(/\D/g, '')) || 0 })}
              help={
                overrides['server.port']
                  ? `Set by ${overrides['server.port']}. Change it where StayArrwhile is started.`
                  : 'Web interface and API.'
              }
              error={err?.field('server.port')}
            />
            <TextField
              label="Public URL"
              mono
              type="url"
              value={s.server.publicUrl}
              placeholder="https://stayarr.home.lan"
              onChange={(e) => edit('server', { publicUrl: e.target.value })}
              help="Used in notification links and when Jellyfin or Plex call back."
              error={err?.field('server.publicUrl')}
            />
            <div className="flex items-start gap-2.5 rounded-card border border-warn-edge bg-warn-wash p-3">
              <span aria-hidden="true" className="font-semibold text-warn">
                ▲
              </span>
              <span className="t-small text-text">
                {general.data?.restartRequired
                  ? 'The saved port or bind address differs from the one in use. Restart StayArrwhile to apply it.'
                  : 'Changing the port or bind address takes effect after a restart. Apps using the Sonarr/Radarr-compatible API will need the new address.'}
              </span>
            </div>
          </SettingsGroup>

          <SettingsGroup
            id="security"
            title="Security"
            help="How people sign in, and the key other apps use. Everyone signs in, on the local network too: viewer mode, kids' limits and requests all depend on knowing who is browsing. Sessions last 30 days on a device."
          >
            <SelectField
              label="Sign-in methods"
              options={signInOptions}
              value={s.security.signInMethods}
              onChange={(e) =>
                edit('security', { signInMethods: e.target.value as General['security']['signInMethods'] })
              }
              help="Jellyfin and Plex sign-in work once a connected media server allows it (Settings · Connections)."
            />
            <ApiKeyField />
            <SwitchRow
              title="Trust reverse-proxy headers"
              help="Reads X-Forwarded-For, X-Forwarded-Proto and X-Forwarded-Host from 127.0.0.1 and the trusted proxies below, so sign-in limits count per client and the session cookie is Secure over HTTPS."
              checked={s.security.trustProxyHeaders}
              onCheckedChange={(v) => edit('security', { trustProxyHeaders: v })}
            />
            <TrustedProxiesField
              value={s.security.trustedProxies ?? []}
              onChange={(list) => edit('security', { trustedProxies: list })}
              setBy={overrides['security.trustedProxies']}
              error={err?.field('security.trustedProxies')}
            />
          </SettingsGroup>

          <SchedulerTable
            schedules={schedules.data}
            loading={schedules.isLoading}
            error={schedules.error}
            onRetry={() => void schedules.refetch()}
            intervals={intervals}
            onInterval={(kind, v) => {
              const orig = schedules.data?.find((x) => x.kind === kind)?.intervalS
              setIntervals((cur) => {
                const next = { ...cur }
                if (v === orig) delete next[kind]
                else next[kind] = v
                return next
              })
            }}
            now={now}
            timeZone={tz}
            clock24={s.interface.clock24}
          />

          <SettingsGroup
            id="metadata"
            title="Metadata"
            help="Where titles, overviews, artwork and music come from, in which language, and how much artwork is kept."
          >
            <TMDBKey />
            <SelectField
              label="Metadata language"
              options={general.data?.options.languages ?? []}
              value={s.metadata.language}
              onChange={(e) => edit('metadata', { language: e.target.value })}
              help="Titles, overviews and artwork from TMDB."
            />
            <SelectField
              label="Certification country"
              options={general.data?.options.certifications ?? []}
              value={s.metadata.certificationCountry}
              onChange={(e) => edit('metadata', { certificationCountry: e.target.value })}
              help="Used for ratings like 15 and for kids profiles."
            />
            <TextField
              label="MusicBrainz server"
              mono
              type="url"
              value={s.metadata.musicBrainzUrl}
              onChange={(e) => edit('metadata', { musicBrainzUrl: e.target.value })}
              help="musicbrainz.org allows 1 request a second. Point this at a local mirror to refresh music faster."
              error={err?.field('metadata.musicBrainzUrl')}
            />
            <TextField
              label="MusicBrainz contact (optional)"
              value={s.metadata.musicBrainzContact ?? ''}
              onChange={(e) => edit('metadata', { musicBrainzContact: e.target.value })}
              help="Sent in the User-Agent MusicBrainz sees, as their etiquette asks. Empty sends the project page; nothing about your library is sent."
              error={err?.field('metadata.musicBrainzContact')}
            />
            <MusicBrainzCounter />
            <SelectField
              label="Artwork cache"
              options={artworkOptions}
              value={String(s.metadata.artworkCacheGb)}
              onChange={(e) => edit('metadata', { artworkCacheGb: Number(e.target.value) })}
              help="Posters and backdrops are resized and cached in /config/cache."
            />
          </SettingsGroup>

          <SettingsGroup
            id="interface"
            title="Interface"
            help="What everyone sees: the accent, colour from the latest arrival, moving dials and the clock."
          >
            <div className="flex flex-col gap-2">
              <span id="accent-l" className="text-sm font-semibold">
                Accent
              </span>
              <div role="group" aria-labelledby="accent-l" className="flex flex-wrap gap-2">
                {accents.map((a) => {
                  const on = s.interface.accent === a.value
                  return (
                    <button
                      key={a.value}
                      type="button"
                      aria-pressed={on}
                      onClick={() => edit('interface', { accent: a.value })}
                      className={cx(
                        'flex h-11 phone:h-10 items-center gap-2 rounded-control border px-3.5 font-sans text-sm text-text',
                        on
                          ? 'border-text bg-panel-active font-bold'
                          : 'border-line-strong bg-dial-face font-medium',
                      )}
                    >
                      <span aria-hidden="true" className={cx('h-3.5 w-3.5 rounded-sm', a.swatch)} />
                      {a.label}
                      {on ? <span className="sr-only">(selected)</span> : null}
                    </button>
                  )
                })}
              </div>
              <span className="t-small">
                Brass is the house colour. The others swap the accent only; status colours never change.
              </span>
            </div>
            <SwitchRow
              title="Colour from the latest arrival"
              help="Home's accent follows the newest film or series poster, kept readable at 4.5:1 whatever the poster. Status colours never change."
              checked={s.interface.posterTint}
              onCheckedChange={(v) => edit('interface', { posterTint: v })}
            />
            <SwitchRow
              title="Animate dials and rails"
              help="Follows the system “reduce motion” setting either way."
              checked={s.interface.animate}
              onCheckedChange={(v) => edit('interface', { animate: v })}
            />
            <SwitchRow
              title="24-hour clock"
              help="Applies to the forecast, history and notifications."
              checked={s.interface.clock24}
              onCheckedChange={(v) => edit('interface', { clock24: v })}
            />
            <p className="t-small m-0">
              Times: {formatClock(Date.UTC(2026, 10, 20, 21, 0), 'UTC', s.interface.clock24)} · Time zone:{' '}
              {tz} · Week starts Monday
            </p>
          </SettingsGroup>
          <UpdatesPanel />
        </OnThisPageLayout>
      )}
    </Page>
  )
}

/** API key: masked by default, Show / Copy / Regenerate (with confirmation). */
function ApiKeyField() {
  const info = useQuery(apiKeyQuery)
  const reveal = useRevealKey()
  const regen = useRegenerateKey()
  const [shown, setShown] = useState<string | null>(null)
  const [note, setNote] = useState('')

  const getKey = async () => shown ?? (await reveal.mutateAsync()).key
  const masked = info.data ? `${'•'.repeat(28)}${info.data.last4}` : '••••'

  const copy = async () => {
    try {
      const key = await getKey()
      await navigator.clipboard.writeText(key)
      setNote('Copied to the clipboard.')
    } catch {
      setNote('Couldn’t copy. Select the key and copy it by hand.')
    }
  }

  return (
    <div className="flex flex-col gap-1.5">
      <span id="apikey-l" className="text-sm font-semibold">
        API key
      </span>
      <div className="flex flex-wrap gap-2">
        <code
          aria-labelledby="apikey-l"
          className="t-readout flex min-h-11 flex-[1_1_240px] items-center break-all rounded-control border border-line-strong bg-dial-face px-3 text-text"
        >
          {shown ?? masked}
        </code>
        <Button
          variant="quiet"
          size="md"
          aria-pressed={!!shown}
          onClick={async () => {
            if (shown) {
              setShown(null)
              return
            }
            try {
              setShown(await getKey())
            } catch {
              setNote('Couldn’t show the key. Try again.')
            }
          }}
        >
          {shown ? 'Hide' : 'Show'}
        </Button>
        <Button variant="quiet" size="md" onClick={() => void copy()}>
          Copy
        </Button>
        <AlertDialog.Root>
          <AlertDialog.Trigger className={buttonClass('danger', 'md')}>Regenerate</AlertDialog.Trigger>
          <AlertDialog.Portal>
            <AlertDialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
            <AlertDialog.Content className="fixed left-1/2 top-1/2 z-50 flex w-[min(480px,92vw)] -translate-x-1/2 -translate-y-1/2 flex-col gap-4 rounded-md border border-line-strong bg-panel p-6">
              <AlertDialog.Title className="t-section m-0">Regenerate the API key?</AlertDialog.Title>
              <AlertDialog.Description className="m-0 text-sm leading-normal text-text-2">
                The current key stops working straight away. Apps using it (Sonarr/Radarr-compatible clients,
                Recyclarr, mobile apps) need the new key pasted in.
              </AlertDialog.Description>
              <div className="flex justify-end gap-2.5">
                <AlertDialog.Cancel className={buttonClass('secondary', 'md')}>
                  Keep the current key
                </AlertDialog.Cancel>
                <AlertDialog.Action
                  className={buttonClass('danger', 'md')}
                  onClick={() =>
                    regen.mutate(undefined, {
                      onSuccess: (k) => {
                        setShown(k.key)
                        setNote('New key created. The old one no longer works.')
                      },
                    })
                  }
                >
                  Regenerate
                </AlertDialog.Action>
              </div>
            </AlertDialog.Content>
          </AlertDialog.Portal>
        </AlertDialog.Root>
      </div>
      <span className="text-[13px] text-text-2">
        Used by the Sonarr v3, Radarr v3 and Prowlarr v1 compatible endpoints, and by mobile apps.
      </span>
      <span role="status" className="t-small text-teal">
        {note}
      </span>
      {regen.error ? <InlineProblem error={regen.error} /> : null}
    </div>
  )
}

/** What the MusicBrainz client has done since start: the requests sent,
 * the spacing it keeps and any back-offs (phase 8). */
function MusicBrainzCounter() {
  const { data } = useQuery({ ...musicStatusQuery, refetchInterval: 10_000 })
  if (!data) return null
  const pace =
    data.intervalMs >= 1000
      ? `${data.intervalMs / 1000} s between requests`
      : `${data.intervalMs} ms between requests (mirror)`
  return (
    <p className="t-small m-0">
      <StatusText tone={data.backOffs > 0 ? 'warn' : 'ok'}>
        {data.backOffs > 0 ? `MusicBrainz asked to wait ${data.backOffs} times` : 'Within the rate limit'}
      </StatusText>{' '}
      · {data.requests} requests since start · {pace}
      <br />
      User-Agent: <span className="break-all">{data.userAgent}</span>
    </p>
  )
}
