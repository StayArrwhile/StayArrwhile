import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { ApiError } from '@/api/client'
import { backupsQuery, systemSettingsQuery, useFetchOffsiteBackup, useSaveSystemSettings } from '@/api/system'
import { Button, cx, Panel, SelectField, TextField } from '@/components/primitives'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { mib } from './words'
import { DividedGrid } from '@/components/v2'

const keepOptions = [1, 2, 3, 5, 7, 10, 14, 21, 30, 60, 90]

type Draft = { mode: 'off' | 'automatic'; dir: string; keep: number }

/**
 * Off-site copies (F21, v0.2.2): after each scheduled or manual backup a copy goes to
 * a second folder (a NAS share, say), keeping the newest N there. Off or
 * Automatic; the copies listed here can be brought back to restore.
 */
export function OffsiteBackups({ when, owner }: { when: (ms: number) => string; owner: boolean }) {
  const st = useQuery(systemSettingsQuery)
  const list = useQuery(backupsQuery)
  const save = useSaveSystemSettings()
  const fetchBack = useFetchOffsiteBackup()
  const [draft, setDraft] = useState<Draft | null>(null)
  const v = st.data
  const o = list.data?.offsite
  if (!v || !o) return null
  const cur: Draft = draft ?? { mode: o.mode, dir: o.dir, keep: o.keep }
  const dirty = draft !== null && (draft.mode !== o.mode || draft.dir !== o.dir || draft.keep !== o.keep)
  const err = save.error instanceof ApiError ? save.error : null
  const edit = (p: Partial<Draft>) => {
    save.reset()
    setDraft({ ...cur, ...p })
  }
  const onSave = () =>
    save.mutate(
      { ...v, offsiteMode: cur.mode, offsiteDir: cur.dir, offsiteKeep: cur.keep },
      { onSuccess: () => setDraft(null) },
    )
  const last = o.last
  const fieldErr = err?.field('offsiteDir') ?? err?.field('offsiteKeep') ?? err?.field('offsiteMode')
  return (
    <Panel aria-labelledby="off-h" className="flex flex-col gap-3.5">
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <h3 id="off-h" className="t-section m-0 text-base">
          Off-site copies{' '}
          <span className="t-small font-sans font-normal">
            {o.mode === 'automatic' ? `after each backup · keep ${o.keep} of each kind` : 'off'}
          </span>
        </h3>
        {last && o.mode === 'automatic' ? (
          <span className={cx('font-mono text-xs', last.ok ? 'text-ok' : 'text-warn')}>
            {last.ok ? `● copied ${when(last.at)}` : `▲ the last copy failed ${when(last.at)}`}
          </span>
        ) : null}
      </div>
      <p className="m-0 text-[13px] leading-normal text-text-2">
        A copy of each scheduled backup, and of Back up now, goes to a second folder, for example on your NAS
        share, so a lost config folder isn’t a lost library. Only StayArrwhile’s own backup files there are
        ever removed; nothing else in that folder is touched.
      </p>
      {last && !last.ok && o.mode === 'automatic' ? (
        <p className="m-0 rounded-md border border-warn-edge bg-warn-wash px-3 py-2 text-sm">
          <span aria-hidden="true" className="text-warn">
            ▲{' '}
          </span>
          {last.error}. The backup itself is safe in the config folder. Check the share is mounted and
          writable, then back up now.
        </p>
      ) : null}
      {owner ? (
        <div className="flex flex-col gap-3">
          <div role="group" aria-label="Copy backups off-site" className="flex flex-wrap gap-2">
            {(
              [
                ['off', 'Off'],
                ['automatic', 'Automatic'],
              ] as const
            ).map(([m, label]) => (
              <button
                key={m}
                type="button"
                aria-pressed={cur.mode === m}
                onClick={() => edit({ mode: m })}
                className={cx(
                  'min-h-11 phone:min-h-10 rounded-md border px-3.5 text-sm',
                  cur.mode === m
                    ? 'border-brass bg-brass font-bold text-brass-ink'
                    : 'border-line-strong bg-panel text-text',
                )}
              >
                {label}
              </button>
            ))}
          </div>
          <div className="grid gap-3 md:grid-cols-[1fr_200px]">
            <TextField
              label="Off-site folder"
              mono
              value={cur.dir}
              placeholder="/media/_backups/stayarrwhile"
              onChange={(e) => edit({ dir: e.target.value })}
              help="As StayArrwhile sees it, inside a mounted share. It's created if missing and checked when you save."
              error={err?.field('offsiteDir')}
            />
            <SelectField
              label="Copies to keep"
              value={String(cur.keep)}
              options={(keepOptions.includes(cur.keep) ? keepOptions : [...keepOptions, cur.keep]).map(
                (n) => ({
                  value: String(n),
                  label: String(n),
                }),
              )}
              onChange={(e) => edit({ keep: Number(e.target.value) })}
              error={err?.field('offsiteKeep')}
            />
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <Button
              variant="primary"
              size="md"
              aria-disabled={!dirty || save.isPending}
              onClick={() => {
                if (dirty && !save.isPending) onSave()
              }}
            >
              {save.isPending ? 'Checking the folder…' : 'Save off-site copies'}
            </Button>
            <span className="font-mono text-xs" aria-live="polite">
              {save.isSuccess && !dirty ? <span className="text-ok">● saved</span> : null}
              {err?.field('offsiteMode') ? (
                <span className="text-error-text">✕ {err.field('offsiteMode')}</span>
              ) : null}
            </span>
          </div>
          {save.error && !fieldErr ? <ErrorPanel error={save.error} /> : null}
        </div>
      ) : (
        <p className="m-0 font-mono text-xs text-muted">
          {o.dir ? `Copies go to ${o.dir}. ` : ''}Only the owner changes this.
        </p>
      )}
      {o.dir ? (
        <div className="flex flex-col gap-2">
          <span className="t-label [overflow-wrap:anywhere]">In {o.dir}</span>
          {o.problem ? (
            <p className="m-0 text-sm text-warn">
              <span aria-hidden="true">▲ </span>
              {o.problem}
            </p>
          ) : o.items.length === 0 ? (
            <p className="m-0 text-sm text-text-2">No copies there yet.</p>
          ) : (
            <DividedGrid as="ul" rounded="md">
              {o.items.map((b) => (
                <li
                  key={b.name}
                  className="flex flex-wrap items-center justify-between gap-2 bg-panel px-3.5 py-2"
                >
                  <span className="flex flex-col">
                    <span className="font-mono text-[13px]">{when(b.takenAt)}</span>
                    <span className="font-mono text-xs text-muted">
                      {b.version} · {mib(b.size)}
                    </span>
                  </span>
                  {owner ? (
                    <Button
                      variant="secondary"
                      size="sm"
                      aria-label={`Bring back the off-site backup from ${when(b.takenAt)} to restore`}
                      busy={fetchBack.isPending && fetchBack.variables === b.name}
                      onClick={() => fetchBack.mutate(b.name)}
                    >
                      Bring back to restore
                    </Button>
                  ) : null}
                </li>
              ))}
            </DividedGrid>
          )}
          <span aria-live="polite" className="font-mono text-xs">
            {fetchBack.isSuccess ? (
              <span className="text-ok">
                ● Checked and copied into the backups above as Uploaded: restore it from there
              </span>
            ) : null}
          </span>
          {fetchBack.error ? <ErrorPanel error={fetchBack.error} /> : null}
        </div>
      ) : null}
    </Panel>
  )
}
