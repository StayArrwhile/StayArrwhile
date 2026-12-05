import { useQuery } from '@tanstack/react-query'
import { Dialog } from 'radix-ui'
import { useMemo, useState } from 'react'
import { api, ApiError, unwrap, type Schemas } from '@/api/client'
import {
  notificationsQuery,
  useNotifyMutation,
  type NotifyChannel,
  type NotifySettings,
} from '@/api/household'
import {
  Button,
  CloseIcon,
  cx,
  SelectField,
  StatusPill,
  StatusText,
  Switch,
  SwitchRow,
  TextField,
  type Tone,
} from '@/components/primitives'
import { formatClock } from '@/lib/format'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { OnThisPageLayout, Page, PageHead, SettingsGroup, DividedGrid } from '@/components/v2'
import { PageIcon } from '@/features/shell/pageIcons'
import { useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { QuietHours } from './QuietHours'
import { endOf, hhmm } from './quietWords'
import { useReturnFocus } from '@/lib/useReturnFocus'

type Kind = 'discord' | 'ntfy' | 'email' | 'webhook'
const KIND_NAME: Record<Kind, string> = {
  discord: 'Discord',
  ntfy: 'ntfy',
  email: 'Email',
  webhook: 'Webhook',
}
const hh = (h: number) => `${String(h).padStart(2, '0')}:00`
const DAYS = [
  ['M', 'Monday', 'Mon'],
  ['T', 'Tuesday', 'Tue'],
  ['W', 'Wednesday', 'Wed'],
  ['T', 'Thursday', 'Thu'],
  ['F', 'Friday', 'Fri'],
  ['S', 'Saturday', 'Sat'],
  ['S', 'Sunday', 'Sun'],
] as const

function stateTone(c: NotifyChannel): Tone {
  return c.state === 'live' ? 'ok' : c.state === 'off' ? 'idle' : c.state === 'error' ? 'error' : 'warn'
}

const NOTES: Record<Kind, string> = {
  discord: 'Posts a card with the poster, quality and who asked.',
  ntfy: 'Push to the phone. Best kept to things that need you.',
  email: 'A short email per event, and the weekly digest.',
  webhook: 'For Home Assistant or your own scripts: a JSON POST per event.',
}

/** Settings · Notifications (D2Notifications). */
export function NotificationsPage() {
  usePageTitle('Notifications')
  const { now, summary } = useShell()
  const tz = summary?.timeZone ?? 'UTC'
  const data = useQuery(notificationsQuery)
  const [editing, setEditing] = useState<Kind | null>(null)
  const [edited, setDraft] = useState<NotifySettings | null>(null)
  const [tests, setTests] = useState<Schemas['NotifyTestResult'][] | null>(null)
  const draft = edited ?? data.data?.settings ?? null
  const routes = useNotifyMutation((r: Schemas['NotifyRoute'][]) =>
    unwrap(api.PUT('/notifications/routes', { body: { routes: r } })),
  )
  const reset = useNotifyMutation(() => unwrap(api.POST('/notifications/routes/reset')))
  const saveSettings = useNotifyMutation((s: NotifySettings) =>
    unwrap(api.PUT('/notifications/settings', { body: s })),
  )
  const sendTest = useNotifyMutation(() => unwrap(api.POST('/notifications/test')))
  const digest = useNotifyMutation(() => unwrap(api.POST('/notifications/digest')))

  if (data.error)
    return (
      <Page>
        <PageHead title="Notifications" icon={<PageIcon path="/settings/notifications" size={26} />} />
        <ErrorPanel error={data.error} onRetry={() => void data.refetch()} />
      </Page>
    )
  const d = data.data
  const channels = d?.channels ?? []
  const live = channels.filter((c) => c.state === 'live')
  const needs = channels.find((c) => c.state === 'setup' && c.id)
  const dirty = !!d && !!edited && JSON.stringify(edited) !== JSON.stringify(d.settings)

  const on = (ev: string, ch: NotifyChannel) =>
    !!d?.routes.some((r) => r.event === ev && r.channelId === ch.id)
  const toggle = (ev: string, ch: NotifyChannel) => {
    if (!d || !ch.id) return
    const next = on(ev, ch)
      ? d.routes.filter((r) => !(r.event === ev && r.channelId === ch.id))
      : [...d.routes, { event: ev, channelId: ch.id }]
    routes.mutate(next)
  }
  const testText = tests
    ? `✓ ${formatClock(now, tz)} · ` +
      tests
        .map(
          (t) =>
            `${t.name} ${t.ok ? 'delivered' : t.skipped ? `skipped, ${t.skipped.toLowerCase()}` : `failed: ${t.error}`}`,
        )
        .join(' · ')
    : ''

  return (
    <Page>
      <PageHead
        title="Notifications"
        icon={<PageIcon path="/settings/notifications" size={26} />}
        lede={
          <StatusText tone={needs ? 'warn' : live.length ? 'ok' : 'idle'}>
            {live.length} of 4 channels live
            {needs
              ? ` · ${KIND_NAME[needs.kind as Kind].toLowerCase()} ${needs.stateText.toLowerCase()}`
              : ''}
          </StatusText>
        }
        saves="What goes where, quiet hours and the digest save with Save settings. Each channel saves from its own dialog."
        actions={
          <>
            <Button
              variant="secondary"
              busy={sendTest.isPending}
              onClick={() => sendTest.mutate(undefined, { onSuccess: (r) => setTests(r) })}
            >
              {tests ? 'Send test again' : 'Send test'}
            </Button>
            <Button
              variant="primary"
              disabled={!dirty}
              busy={saveSettings.isPending}
              onClick={() => edited && saveSettings.mutate(edited, { onSuccess: () => setDraft(null) })}
            >
              {dirty ? 'Save settings' : 'Saved'}
            </Button>
          </>
        }
      />
      <p role="status" className="t-small m-0 min-h-5">
        {testText}
      </p>
      <InlineProblem error={sendTest.error ?? saveSettings.error ?? routes.error ?? reset.error} />

      <OnThisPageLayout
        items={[
          { id: 'channels', label: 'Channels' },
          { id: 'what-goes-where', label: 'What goes where' },
          { id: 'quiet-hours', label: 'Quiet hours' },
          { id: 'weekly-digest', label: 'Weekly digest' },
        ]}
      >
        <SettingsGroup
          id="channels"
          title="Channels"
          stacked
          help="The four places the owner is told. Household members are told through Jellyfin, Plex or email, set per user."
        >
          <DividedGrid cols={{ sm: 2, wide: 4 }}>
            {channels.map((c) => (
              <article
                key={c.kind}
                aria-label={KIND_NAME[c.kind as Kind]}
                className="flex flex-col gap-2.5 bg-panel p-4"
              >
                <div className="flex items-center justify-between gap-2">
                  <h3 className="m-0 text-[17px] font-semibold">{KIND_NAME[c.kind as Kind]}</h3>
                  <StatusPill tone={stateTone(c)}>{c.stateText}</StatusPill>
                </div>
                <span className="font-mono text-xs text-text-2">{c.target}</span>
                <p
                  className={cx(
                    'm-0 text-[13px] leading-normal',
                    c.state === 'setup' ? 'text-warn' : 'text-text-2',
                  )}
                >
                  {c.state === 'setup' && c.events
                    ? `${c.events} ${c.events === 1 ? 'event is' : 'events are'} routed here but nothing is sent until it's finished.`
                    : c.lastError
                      ? `Last send failed: ${c.lastError}`
                      : NOTES[c.kind as Kind]}
                </p>
                <div className="mt-auto flex items-end justify-between gap-2">
                  <span className="flex items-baseline gap-1.5">
                    <span className="font-mono text-2xl font-semibold">{c.events}</span>
                    <span className="font-mono text-xs text-text-2">of 9 events</span>
                  </span>
                  <Button
                    variant={c.id ? 'secondary' : 'outline-brass'}
                    aria-label={`${c.id ? 'Edit' : 'Set up'} ${KIND_NAME[c.kind as Kind]}`}
                    onClick={() => setEditing(c.kind as Kind)}
                  >
                    {c.id ? 'Edit' : 'Set up'}
                  </Button>
                </div>
              </article>
            ))}
          </DividedGrid>
        </SettingsGroup>

        <SettingsGroup
          id="what-goes-where"
          title="What goes where"
          stacked
          help="Nine events across the four channels: tick where each one is told."
        >
          <div className="flex flex-wrap items-end justify-between gap-3">
            <div className="flex items-center gap-3">
              <span role="status" className="t-small">
                <span className="text-lg font-semibold text-text">{d?.routes.length ?? 0}</span> of 36 routes
                on
                {d?.held ? ` · ${d.held} held for quiet hours` : ''}
              </span>
              <Button
                variant="secondary"
                size="sm"
                busy={reset.isPending}
                onClick={() => reset.mutate(undefined)}
              >
                Reset to defaults
              </Button>
            </div>
          </div>
          <div
            role="region"
            aria-label="Event × channel matrix"
            tabIndex={0}
            className="relative overflow-x-auto rounded-card border border-line"
          >
            <table className="w-full min-w-[820px] border-collapse bg-panel text-sm">
              <thead>
                <tr>
                  <th
                    scope="col"
                    className="border-b border-line px-4 py-3 text-left font-sans text-xs font-semibold text-text-2"
                  >
                    Event
                  </th>
                  {channels.map((c) => (
                    <th
                      key={c.kind}
                      scope="col"
                      className="border-b border-line px-3 py-3 text-left font-sans text-xs font-semibold text-text-2"
                    >
                      {KIND_NAME[c.kind as Kind]}
                      <br />
                      <span
                        className={cx(
                          'normal-case tracking-normal',
                          stateTone(c) === 'ok'
                            ? 'text-ok'
                            : stateTone(c) === 'idle'
                              ? 'text-text-2'
                              : 'text-warn',
                        )}
                      >
                        {c.state === 'live'
                          ? '● live'
                          : c.state === 'off'
                            ? c.id
                              ? '○ off'
                              : '○ not set up'
                            : `▲ held · ${c.stateText.toLowerCase()}`}
                      </span>
                    </th>
                  ))}
                  <th
                    scope="col"
                    className="border-b border-line px-3 py-3 text-left font-sans text-xs font-semibold text-text-2"
                  >
                    In quiet hours
                  </th>
                </tr>
              </thead>
              <tbody>
                {(d?.events ?? []).map((e) => {
                  const dig = e.key === 'digest'
                  const ex = draft?.quiet.exceptions.includes(e.key)
                  return (
                    <tr key={e.key}>
                      <th scope="row" className="border-b border-line px-4 py-2 text-left font-normal">
                        <span className="flex flex-col">
                          <span className="font-semibold">{e.label}</span>
                          <span className="font-mono text-xs text-text-2">{e.example}</span>
                        </span>
                      </th>
                      {channels.map((c) => {
                        const checked = on(e.key, c)
                        const held = checked && c.state !== 'live'
                        return (
                          <td key={c.kind} className="border-b border-line px-2 py-1">
                            <Switch
                              checked={checked}
                              disabled={!c.id}
                              pending={routes.isPending}
                              onCheckedChange={() => toggle(e.key, c)}
                              label={`${e.label} to ${KIND_NAME[c.kind as Kind]}${held ? ' (held)' : ''}`}
                              warnText={held ? 'held' : undefined}
                            />
                          </td>
                        )
                      })}
                      <td
                        className={cx(
                          'border-b border-line px-3 font-mono text-xs whitespace-nowrap',
                          'text-text-2',
                        )}
                      >
                        {dig
                          ? 'sent on schedule'
                          : !draft?.quiet.enabled
                            ? 'sent at once'
                            : ex
                              ? 'sent at once'
                              : `waits until ${hhmm(endOf(draft.quiet))}`}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
              <tfoot>
                <tr>
                  <th scope="row" className="px-4 py-3 text-left font-sans text-xs font-semibold text-text-2">
                    Events per channel
                  </th>
                  {channels.map((c) => (
                    <td key={c.kind} className="px-3 py-3 font-mono text-sm">
                      {c.events}
                      {c.state !== 'live' && c.events ? ' held' : ''}
                    </td>
                  ))}
                  <td className="px-3 py-3 font-mono text-xs text-text-2">
                    {draft?.quiet.enabled
                      ? `${draft.quiet.exceptions.length} sent at once`
                      : 'quiet hours off'}
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>
        </SettingsGroup>

        {draft && d ? (
          <>
            <QuietHours
              draft={draft}
              setDraft={setDraft}
              now={now}
              tz={tz}
              clock24={summary?.ui.clock24 ?? true}
            />
            <Digest
              draft={draft}
              setDraft={setDraft}
              next={d.digestNext}
              now={now}
              tz={tz}
              targets={channels.filter((c) => on('digest', c))}
              offer={channels.find((c) => c.id && c.state === 'live') ?? channels.find((c) => c.id)}
              route={(c) => toggle('digest', c)}
              routing={routes.isPending}
              send={() => digest.mutate(undefined)}
              sending={digest.isPending}
              sent={digest.data}
              error={digest.error}
            />
          </>
        ) : null}
      </OnThisPageLayout>

      {editing ? (
        <ChannelDialog channel={channels.find((c) => c.kind === editing)!} onClose={() => setEditing(null)} />
      ) : null}
    </Page>
  )
}

function Digest({
  draft,
  setDraft,
  next,
  now,
  tz,
  targets,
  offer,
  route,
  routing,
  send,
  sending,
  sent,
  error,
}: {
  draft: NotifySettings
  setDraft: (s: NotifySettings) => void
  next: number
  now: number
  tz: string
  targets: NotifyChannel[]
  /** A set-up channel to offer when the digest goes nowhere (item 102). */
  offer?: NotifyChannel
  route: (c: NotifyChannel) => void
  routing: boolean
  send: () => void
  sending: boolean
  sent?: { routed: number; digest: Schemas['DigestPreview'] }
  error: unknown
}) {
  const g = draft.digest
  const set = (p: Partial<NotifySettings['digest']>) => setDraft({ ...draft, digest: { ...g, ...p } })
  const PARTS: Array<[keyof NotifySettings['digest'], string, string]> = [
    ['new', 'New arrivals', 'what was imported this week'],
    ['next', 'Coming this week', 'the next 7 days of the forecast'],
    ['want', 'Still wanted', 'missing or below cutoff'],
    ['sys', 'Disk and health', 'free space and indexers'],
  ]
  const nextText = useMemo(() => {
    if (!g.enabled) return 'not scheduled'
    return new Intl.DateTimeFormat('en-GB', {
      weekday: 'short',
      day: 'numeric',
      month: 'short',
      hour: '2-digit',
      minute: '2-digit',
      timeZone: tz,
    })
      .format(next)
      .replace(',', '')
  }, [g.enabled, next, tz])
  return (
    <SettingsGroup
      id="weekly-digest"
      title="Weekly digest"
      help="One message a week with what arrived, what is wanted and what needed you."
      status={
        <Switch checked={g.enabled} onCheckedChange={(v) => set({ enabled: v })} label="Weekly digest" />
      }
    >
      <div className="flex flex-col gap-1.5">
        <span id="dd-l" className="text-sm font-semibold">
          Day
        </span>
        <div role="group" aria-labelledby="dd-l" className="flex flex-wrap gap-2 phone:gap-1">
          {DAYS.map((dd, i) => (
            <button
              key={dd[1]}
              type="button"
              aria-pressed={g.day === i}
              aria-label={dd[1]}
              onClick={() => set({ day: i })}
              className={cx(
                'h-11 w-11 phone:h-10 phone:w-10 rounded-md border font-mono text-sm',
                g.day === i
                  ? 'border-brass bg-brass font-bold text-brass-ink'
                  : 'border-line-strong bg-panel text-text',
              )}
            >
              {dd[0]}
            </button>
          ))}
        </div>
      </div>
      <div className="flex flex-wrap items-end justify-between gap-4">
        {/* A dropdown, like quiet hours' From and To (item 106). */}
        <SelectField
          label="Time"
          options={Array.from({ length: 24 }, (_, i) => ({ value: String(i), label: hh(i) }))}
          value={String(g.hour)}
          onChange={(e) => set({ hour: Number(e.target.value) })}
          className="w-[120px]"
        />
        <span className="flex flex-col items-end">
          <span className="text-sm font-semibold">Next</span>
          <span className="font-mono text-sm">{nextText}</span>
        </span>
      </div>
      <ul className="m-0 flex list-none flex-col p-0">
        {PARTS.map(([k, label, eg]) => (
          <li key={k}>
            <SwitchRow title={label} help={eg} checked={!!g[k]} onCheckedChange={(v) => set({ [k]: v })} />
          </li>
        ))}
      </ul>
      <div className="flex flex-wrap items-center justify-between gap-3">
        {sent || targets.length ? (
          <span role="status" className="t-small">
            {sent
              ? `✓ Test digest sent to ${sent.routed} ${sent.routed === 1 ? 'channel' : 'channels'} at ${formatClock(now, tz)}`
              : `Goes to ${targets.map((t) => `${KIND_NAME[t.kind as Kind]}${t.state !== 'live' ? ' (held)' : ''}`).join(' · ')}`}
          </span>
        ) : (
          // On but routed nowhere, it's never sent: say so where it's set, and
          // offer a channel, never route it silently (item 102).
          <span role="status" className="flex flex-col gap-1">
            <StatusText tone={g.enabled ? 'warn' : 'idle'}>
              {g.enabled ? 'Not sent: no channel gets the digest' : 'Not routed to any channel'}
            </StatusText>
            {g.enabled ? (
              <span className="t-small">
                {offer ? 'Send it to a channel to start getting it.' : 'Set up a channel above to get it.'}
              </span>
            ) : null}
          </span>
        )}
        <span className="flex flex-wrap gap-2">
          {g.enabled && !targets.length && offer ? (
            <Button variant="primary" busy={routing} onClick={() => route(offer)}>
              Send it to {KIND_NAME[offer.kind as Kind]}
            </Button>
          ) : null}
          <Button variant="secondary" busy={sending} onClick={send}>
            Send test digest
          </Button>
        </span>
      </div>
      <InlineProblem error={error} />
      {sent ? (
        <details className="rounded-md border border-line p-3">
          <summary className="cursor-pointer text-sm font-semibold">What was sent</summary>
          <pre className="m-0 mt-2 whitespace-pre-wrap font-mono text-xs text-text-2">{sent.digest.text}</pre>
        </details>
      ) : null}
    </SettingsGroup>
  )
}

const FIELDS: Record<
  Kind,
  Array<{
    key: string
    label: string
    secret?: boolean
    type?: string
    help?: string
    options?: Array<{ value: string; label: string }>
  }>
> = {
  discord: [
    {
      key: 'webhookUrl',
      label: 'Webhook URL',
      secret: true,
      help: 'Discord: Server settings · Integrations · Webhooks · Copy URL.',
    },
    { key: 'label', label: 'Channel name (shown here)', help: 'For example #media.' },
  ],
  ntfy: [
    { key: 'server', label: 'Server', help: 'https://ntfy.sh, or your own ntfy server.' },
    { key: 'topic', label: 'Topic', help: 'Letters, numbers, dashes and underscores.' },
    { key: 'token', label: 'Access token (optional)', secret: true },
    {
      key: 'priority',
      label: 'Priority',
      options: ['1', '2', '3', '4', '5'].map((v) => ({ value: v, label: v === '3' ? '3 · default' : v })),
    },
  ],
  email: [
    { key: 'host', label: 'SMTP server', help: 'For example smtp.home.lan.' },
    { key: 'port', label: 'Port', type: 'number', help: '587 for STARTTLS, 465 for TLS.' },
    {
      key: 'security',
      label: 'Security',
      options: [
        { value: 'starttls', label: 'STARTTLS (recommended)' },
        { value: 'tls', label: 'TLS from the start' },
        { value: 'none', label: 'None (only for a server on this machine)' },
      ],
    },
    { key: 'username', label: 'Username' },
    { key: 'password', label: 'Password', secret: true },
    { key: 'from', label: 'From address' },
    { key: 'to', label: 'Send owner emails to', help: 'Comma-separated for more than one.' },
  ],
  webhook: [
    { key: 'url', label: 'URL to POST to', secret: true },
    { key: 'headerName', label: 'Header name (optional)', help: 'For example Authorization.' },
    { key: 'headerValue', label: 'Header value', secret: true },
  ],
}

function ChannelDialog({ channel, onClose }: { channel: NotifyChannel; onClose: () => void }) {
  const returnFocus = useReturnFocus()
  const kind = channel.kind as Kind
  const [enabled, setEnabled] = useState(channel.id ? channel.enabled : true)
  const [values, setValues] = useState<Record<string, string>>(() => {
    const v: Record<string, string> = {}
    for (const f of FIELDS[kind])
      if (!f.secret) v[f.key] = channel.settings[f.key] != null ? String(channel.settings[f.key]) : ''
    if (kind === 'ntfy' && !v.server) v.server = 'https://ntfy.sh'
    if (kind === 'email' && !v.security) v.security = 'starttls'
    if (kind === 'email' && !v.port) v.port = '587'
    return v
  })
  const [skipVerify, setSkipVerify] = useState(channel.settings.skipVerify === true)
  const [secrets, setSecrets] = useState<Record<string, string>>({})
  const save = useNotifyMutation(() =>
    unwrap(
      api.PUT('/notifications/channels/{kind}', {
        params: { path: { kind } },
        body: {
          enabled,
          settings: {
            ...Object.fromEntries(
              Object.entries(values).map(([k, v]) => [
                k,
                k === 'port' || k === 'priority' ? Number(v) || 0 : v,
              ]),
            ),
            ...(kind === 'email' ? { skipVerify } : {}),
          },
          secrets,
        },
      }),
    ),
  )
  const test = useNotifyMutation(() =>
    unwrap(api.POST('/notifications/channels/{kind}/test', { params: { path: { kind } } })),
  )
  const err = save.error instanceof ApiError ? save.error : null
  return (
    <Dialog.Root open onOpenChange={(o) => !o && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content
          onCloseAutoFocus={returnFocus}
          className="fixed left-1/2 top-[max(6vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[88vh] w-[min(560px,94vw)] -translate-x-1/2 flex-col gap-4 overflow-y-auto rounded-md border border-line-strong bg-panel p-6 outline-none"
        >
          <Dialog.Title className="t-section m-0">{KIND_NAME[kind]}</Dialog.Title>
          <Dialog.Description className="m-0 text-sm text-text-2">
            {NOTES[kind]} Saved secrets show as their last four characters.
          </Dialog.Description>
          <form
            className="flex flex-col gap-3.5"
            onSubmit={(e) => {
              e.preventDefault()
              save.mutate(undefined, { onSuccess: onClose })
            }}
          >
            <SwitchRow title="Use this channel" checked={enabled} onCheckedChange={setEnabled} />
            {FIELDS[kind].map((f) =>
              f.options ? (
                <SelectField
                  key={f.key}
                  label={f.label}
                  value={values[f.key] ?? ''}
                  onChange={(e) => setValues({ ...values, [f.key]: e.target.value })}
                  options={f.options}
                  help={f.help}
                />
              ) : f.secret ? (
                <TextField
                  key={f.key}
                  label={f.label}
                  type="password"
                  autoComplete="off"
                  value={secrets[f.key] ?? ''}
                  placeholder={
                    channel.secretsSet[f.key]
                      ? `Saved ${channel.secretsSet[f.key]} · leave empty to keep`
                      : ''
                  }
                  onChange={(e) => setSecrets({ ...secrets, [f.key]: e.target.value })}
                  help={f.help}
                  error={err?.field(`secrets.${f.key}`)}
                />
              ) : (
                <TextField
                  key={f.key}
                  label={f.label}
                  type={f.type ?? 'text'}
                  value={values[f.key] ?? ''}
                  onChange={(e) => setValues({ ...values, [f.key]: e.target.value })}
                  help={f.help}
                  error={err?.field(`settings.${f.key}`)}
                />
              ),
            )}
            {kind === 'email' ? (
              <SwitchRow
                title="Accept a self-signed certificate"
                help="Only for a mail server on your own network that doesn't have a proper certificate."
                checked={skipVerify}
                onCheckedChange={setSkipVerify}
              />
            ) : null}
            {err && !err.problem.fields ? <InlineProblem error={err} /> : null}
            {test.data ? (
              <p role="status" className="t-small m-0">
                {test.data
                  .map((t) => (t.ok ? '✓ Delivered just now' : t.skipped ? `○ ${t.skipped}` : `✕ ${t.error}`))
                  .join(' · ') || '○ Save it first'}
              </p>
            ) : null}
            <InlineProblem error={test.error} />
            <div className="flex flex-wrap justify-end gap-2.5">
              <Button
                variant="secondary"
                disabled={!channel.id}
                busy={test.isPending}
                onClick={() => test.mutate(undefined)}
              >
                Send a test
              </Button>
              <Dialog.Close asChild>
                <Button variant="secondary">Cancel</Button>
              </Dialog.Close>
              <Button variant="primary" type="submit" busy={save.isPending}>
                Save
              </Button>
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
