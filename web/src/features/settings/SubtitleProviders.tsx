import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import {
  subtitleProvidersQuery,
  useDeleteSubtitleProvider,
  useSaveSubtitleProvider,
  useTestSubtitleProvider,
  type SubtitleProvider,
} from '@/api/subtitles'
import { Button, ConnectionCard, SwitchRow, TextField, type Tone } from '@/components/primitives'
import { SettingsGroup } from '@/components/v2'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { useShell } from '@/features/shell/ShellContext'
import { formatClock, formatStamp } from '@/lib/format'

function providerStatus(p: SubtitleProvider, now: number, clock: (ms: number) => string) {
  const s: { tone: Tone; text: string; symbol?: string } = { tone: 'idle', text: 'Not set up' }
  if (!p.apiKeyLast4) return s
  if (!p.enabled) return { tone: 'idle' as Tone, text: 'Off' }
  switch (p.status) {
    case 'quota':
      if (p.quotaResetAt > now)
        return { tone: 'warn' as Tone, text: `Quota used up · until ${clock(p.quotaResetAt)}` }
      return { tone: 'ok' as Tone, text: 'Connected · quota renewed' }
    case 'login':
      return p.username && p.passwordSet
        ? { tone: 'error' as Tone, text: 'Sign-in refused' }
        : { tone: 'warn' as Tone, text: 'Needs sign-in' }
    case 'error':
      return { tone: 'warn' as Tone, text: 'Not answering' }
    case 'ok':
      return { tone: 'ok' as Tone, text: 'Connected' }
  }
  return { tone: 'idle' as Tone, text: p.configured ? 'Not tested yet' : 'Needs sign-in' }
}

/** Settings · Connections: subtitle providers (OpenSubtitles.com first). */
export function SubtitleProvidersSection({ onSetUp }: { onSetUp: () => void }) {
  const q = useQuery(subtitleProvidersQuery)
  const { summary, now } = useShell()
  const tz = summary?.timeZone ?? 'UTC'
  const clock24 = summary?.ui.clock24 ?? true
  const test = useTestSubtitleProvider()
  const remove = useDeleteSubtitleProvider()
  return (
    <SettingsGroup
      id="subtitle-providers"
      title="Subtitle providers"
      stacked
      help="Where subtitles are downloaded from, with your account and today's allowance."
    >
      {q.error ? <ErrorPanel error={q.error} onRetry={() => void q.refetch()} /> : null}
      <div className="grid gap-4 lg:grid-cols-2">
        {q.data?.map((p) => {
          const st = providerStatus(p, now, (ms) => formatClock(ms, tz, clock24))
          const rows = p.apiKeyLast4
            ? [
                { k: 'account', v: p.username || '—' },
                { k: 'API key', v: `••••${p.apiKeyLast4}` },
                {
                  k: 'downloads left today',
                  v:
                    p.quotaRemaining >= 0 && p.quotaTotal > 0
                      ? `${p.quotaRemaining} of ${p.quotaTotal}`
                      : 'not known yet',
                },
                ...(p.status === 'quota' && p.quotaResetAt > now
                  ? [{ k: 'quota resets', v: formatStamp(p.quotaResetAt, tz, clock24) }]
                  : []),
                { k: 'fetched by StayArrwhile', v: String(p.downloads) },
                { k: 'last checked', v: p.checkedAt ? formatStamp(p.checkedAt, tz, clock24) : 'never' },
              ]
            : []
          return (
            <ConnectionCard
              key={p.name}
              name={p.label}
              kind="Subtitle provider · fetches subtitles after import"
              status={st}
              rows={rows}
              note={
                p.status === 'login' || p.status === 'error' ? (
                  <span className="text-warn">{p.lastError}</span>
                ) : p.apiKeyLast4 ? (
                  'Free accounts have a daily download limit; searches don’t count.'
                ) : (
                  'Add your API key and account to fetch wanted subtitles automatically.'
                )
              }
              actions={
                p.apiKeyLast4 ? (
                  <>
                    <Button
                      size="sm"
                      variant="secondary"
                      busy={test.isPending}
                      onClick={() => test.mutate(p.name)}
                    >
                      {test.isSuccess && test.data?.status === 'ok' ? '✓ Tested' : 'Test'}
                    </Button>
                    <Button size="sm" variant="secondary" onClick={onSetUp}>
                      Edit
                    </Button>
                    <Button
                      size="sm"
                      variant="quiet"
                      busy={remove.isPending}
                      onClick={() => remove.mutate(p.name)}
                    >
                      Remove
                    </Button>
                  </>
                ) : (
                  <Button size="sm" variant="primary" onClick={onSetUp}>
                    Set up {p.label}
                  </Button>
                )
              }
            />
          )
        })}
      </div>
      <InlineProblem error={test.error ?? remove.error} />
    </SettingsGroup>
  )
}

/** The OpenSubtitles.com form in the add-connection panel. */
export function OpenSubtitlesForm({ onDone }: { onDone: () => void }) {
  const q = useQuery(subtitleProvidersQuery)
  const cur = q.data?.find((p) => p.name === 'opensubtitles')
  const save = useSaveSubtitleProvider()
  const test = useTestSubtitleProvider()
  const [enabled, setEnabled] = useState<boolean | null>(null)
  const [username, setUsername] = useState<string | null>(null)
  const [apiKey, setApiKey] = useState('')
  const [password, setPassword] = useState('')
  const on = enabled ?? (cur ? cur.enabled || !cur.apiKeyLast4 : true)
  const user = username ?? cur?.username ?? ''
  const submit = () =>
    save.mutate(
      {
        name: 'opensubtitles',
        enabled: on,
        username: user,
        apiKey: apiKey || undefined,
        password: password || undefined,
      },
      {
        onSuccess: () =>
          test.mutate('opensubtitles', {
            onSuccess: (p) => {
              if (p.status === 'ok' || p.status === 'quota') onDone()
            },
          }),
      },
    )
  return (
    <form
      className="flex flex-col gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <p className="m-0 text-sm text-text-2">
        Fetches subtitles after import and syncs them to the audio. Create an API key under your
        OpenSubtitles.com account’s API consumers; downloads need your username and password too.
      </p>
      <TextField
        label="API key"
        type="password"
        autoComplete="off"
        mono
        value={apiKey}
        placeholder={
          cur?.apiKeyLast4 ? `••••${cur.apiKeyLast4} (kept unless you type a new one)` : 'Paste key'
        }
        onChange={(e) => setApiKey(e.target.value)}
      />
      <TextField
        label="Username"
        autoComplete="off"
        value={user}
        onChange={(e) => setUsername(e.target.value)}
      />
      <TextField
        label="Password"
        type="password"
        autoComplete="new-password"
        value={password}
        placeholder={cur?.passwordSet ? '•••• (kept unless you type a new one)' : 'Password'}
        onChange={(e) => setPassword(e.target.value)}
      />
      <SwitchRow title="Use OpenSubtitles.com" checked={on} onCheckedChange={setEnabled} />
      <p className="m-0 text-xs text-text-2">
        Free accounts have a daily download limit. Secrets are stored encrypted.
      </p>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" variant="primary" busy={save.isPending || test.isPending}>
          Save and test
        </Button>
      </div>
      {test.data && test.data.status !== 'ok' && test.data.status !== 'quota' ? (
        <p role="alert" className="m-0 text-sm text-warn">
          <span aria-hidden="true">▲ </span>
          {test.data.lastError || 'The test didn’t pass.'}
        </p>
      ) : test.data ? (
        <p role="status" className="m-0 text-sm text-ok">
          <span aria-hidden="true">● </span>Signed in
          {test.data.quotaTotal > 0
            ? ` · ${test.data.quotaRemaining} of ${test.data.quotaTotal} downloads left today`
            : ''}
        </p>
      ) : null}
      <InlineProblem error={save.error ?? test.error} />
    </form>
  )
}
