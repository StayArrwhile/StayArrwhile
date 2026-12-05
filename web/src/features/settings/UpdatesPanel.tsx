import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { ApiError } from '@/api/client'
import { systemSettingsQuery, updateQuery, useCheckForUpdate, useSaveSystemSettings } from '@/api/system'
import { Button, SwitchRow, TextField } from '@/components/primitives'
import { SettingsGroup, Skeleton } from '@/components/v2'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { useShell } from '@/features/shell/ShellContext'
import { formatWhen } from '@/lib/format'

/**
 * Updates (phase 9): the opt-in release check. Off, with no address, until
 * the owner turns it on; it only reads one address and never installs.
 */
export function UpdatesPanel() {
  const st = useQuery(systemSettingsQuery)
  const up = useQuery(updateQuery)
  const save = useSaveSystemSettings()
  const check = useCheckForUpdate()
  const { summary } = useShell()
  const [url, setUrl] = useState<string | null>(null)
  const v = st.data
  const value = url ?? v?.updateUrl ?? ''
  const fieldErr = save.error instanceof ApiError ? save.error.field('updateUrl') : undefined
  const r = check.data ?? up.data
  return (
    <SettingsGroup
      id="updates"
      title="Updates"
      help="Whether StayArrwhile looks for a new release, and where. It only says so: nothing is installed by itself. This group saves on its own."
    >
      {!v ? (
        <Skeleton shape="text" />
      ) : (
        <>
          <SwitchRow
            title="Check for new releases"
            help="Off by default. When on, StayArrwhile reads the releases address below once a day and tells you on System when a newer version is out. It never downloads or installs anything: in Docker you update by pulling the new image."
            checked={v.updateCheck}
            onCheckedChange={(on) => save.mutate({ ...v, updateCheck: on, updateUrl: value.trim() })}
          />
          <TextField
            label="Releases address"
            mono
            placeholder="https://…/releases/latest"
            value={value}
            onChange={(e) => setUrl(e.target.value)}
            onBlur={() => {
              if (url !== null && url.trim() !== v.updateUrl) save.mutate({ ...v, updateUrl: url.trim() })
            }}
            error={fieldErr}
            help="A GitHub “latest release” API address or a JSON file with a version. Nothing is set by default."
          />
          <div className="flex flex-wrap items-center gap-3">
            <Button
              variant="secondary"
              size="sm"
              onClick={() => check.mutate()}
              disabled={!v.updateCheck || !v.updateUrl || check.isPending}
            >
              {check.isPending ? 'Checking…' : 'Check now'}
            </Button>
            <span className="t-small" aria-live="polite">
              {!v.updateCheck
                ? `○ Off · you're on ${r?.current ?? '—'}`
                : r?.problem
                  ? `▲ ${r.problem}`
                  : r?.latest
                    ? r.newer
                      ? `▲ ${r.latest} is out · you're on ${r.current}`
                      : `● Latest release · ${r.current}${r.checkedAt ? ` · checked ${formatWhen(r.checkedAt, summary?.now ?? 0, summary?.timeZone ?? 'UTC', summary?.ui.clock24 ?? true)}` : ''}`
                    : '○ Not checked yet'}
            </span>
            {r?.newer && r.url ? (
              <a href={r.url} target="_blank" rel="noreferrer noopener" className="text-sm font-semibold">
                Release notes<span className="sr-only"> (opens in a new tab)</span>
              </a>
            ) : null}
          </div>
          {save.error && !fieldErr ? <InlineProblem error={save.error} /> : null}
          {check.error ? <InlineProblem error={check.error} /> : null}
        </>
      )}
    </SettingsGroup>
  )
}
