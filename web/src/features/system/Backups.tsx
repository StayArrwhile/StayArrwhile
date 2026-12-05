import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { AlertDialog } from 'radix-ui'
import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { urlBase } from '@/api/client'
import {
  backupDownloadUrl,
  backupsQuery,
  systemSettingsQuery,
  useDeleteBackup,
  useRestoreBackup,
  useSaveSystemSettings,
  useUploadBackup,
  waitForRestart,
  type Backup,
} from '@/api/system'
import { Button, buttonClass, cx, DataTable, Stepper, type Column } from '@/components/primitives'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { formatStamp, formatWhen } from '@/lib/format'
import { OffsiteBackups } from './OffsiteBackups'
import { contents, kindHelp, kindWord, mib } from './words'

const kindTone: Record<string, string> = {
  scheduled: 'border-text-2 text-text-2',
  manual: 'border-brass text-brass',
  'pre-update': 'border-teal text-teal',
  safety: 'border-warn text-warn',
  uploaded: 'border-line-strong text-text',
}

const keepOptions = [3, 5, 7, 10, 14, 21, 30, 60, 90]

/** Full-screen notice while the server restarts into a restored backup. */
export function Restarting({ what, safety }: { what: string; safety?: string }) {
  const [secs, setSecs] = useState(0)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    let live = true
    void waitForRestart((s) => live && setSecs(s)).then((ok) => {
      if (!live) return
      if (ok) window.location.assign(`${urlBase()}/`)
      else setFailed(true)
    })
    return () => {
      live = false
    }
  }, [])
  return createPortal(
    <div
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="restart-h"
      aria-describedby="restart-d"
      className="fixed inset-0 z-[60] flex items-center justify-center bg-bg/95 p-6"
    >
      <div className="flex max-w-[560px] flex-col gap-3 rounded-md border border-line-strong bg-panel p-6">
        <h2 id="restart-h" className="t-section m-0">
          {failed ? 'StayArrwhile hasn’t come back' : 'Restarting'}
        </h2>
        <p id="restart-d" className="m-0 text-[15px] leading-normal">
          {failed
            ? 'It hasn’t answered for two minutes. Check the container’s logs; the safety backup is in the backups folder if you need to go back.'
            : what}
        </p>
        {safety ? (
          <p className="m-0 font-mono text-xs text-text-2">
            Safety backup first: <span className="break-all">{safety}</span>
          </p>
        ) : null}
        <p className="m-0 font-mono text-xs text-teal" aria-live="polite">
          {failed ? '' : <>◐ waiting for the server · {secs} s</>}
        </p>
      </div>
    </div>,
    document.body,
  )
}

function RestoreButton({ b, label }: { b: Backup; label: string }) {
  const restore = useRestoreBackup()
  const [ok, setOk] = useState(false)
  const [open, setOpen] = useState(false)
  if (restore.isSuccess) {
    return (
      <Restarting
        what={`Restoring the backup from ${label}. StayArrwhile is restarting with it; this page reloads when it answers again. Sign in with the owner password the backup was taken with.`}
        safety={restore.data.safety.name}
      />
    )
  }
  return (
    <AlertDialog.Root
      open={open}
      onOpenChange={(o) => {
        setOpen(o)
        if (!o) {
          setOk(false)
          restore.reset()
        }
      }}
    >
      <AlertDialog.Trigger
        className={buttonClass('secondary', 'sm', 'bg-transparent')}
        aria-label={`Restore backup from ${label}`}
      >
        Restore
      </AlertDialog.Trigger>
      <AlertDialog.Portal>
        <AlertDialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <AlertDialog.Content className="fixed left-1/2 top-1/2 z-50 flex max-h-[90vh] w-[min(560px,94vw)] -translate-x-1/2 -translate-y-1/2 flex-col gap-4 overflow-y-auto rounded-md border border-line-strong bg-panel p-6">
          <AlertDialog.Title className="t-section m-0">Restore the backup from {label}?</AlertDialog.Title>
          <AlertDialog.Description asChild>
            <div className="flex flex-col gap-2 text-sm leading-normal text-text-2">
              <p className="m-0">
                Everything in StayArrwhile now (the library, settings, users, history and keys) is replaced by
                what this backup holds ({b.rows.toLocaleString('en-GB')} rows, {b.version}).
              </p>
              <ul className="m-0 flex list-disc flex-col gap-1 pl-5">
                <li>A safety backup of the current state is taken first, so you can come back to it.</li>
                <li>StayArrwhile restarts. You sign in again with the owner password from that backup.</li>
                <li>Media files and the download clients aren’t touched.</li>
              </ul>
            </div>
          </AlertDialog.Description>
          <label className="flex min-h-11 phone:min-h-10 cursor-pointer items-center gap-3 text-sm">
            <input
              type="checkbox"
              className="h-5 w-5 accent-[var(--brass)]"
              checked={ok}
              onChange={(e) => setOk(e.target.checked)}
            />
            I understand everything here is replaced by this backup
          </label>
          {restore.error ? <ErrorPanel error={restore.error} /> : null}
          <div className="flex flex-wrap justify-end gap-2.5">
            <AlertDialog.Cancel className={buttonClass('secondary', 'md')}>
              Keep things as they are
            </AlertDialog.Cancel>
            <Button
              variant="danger"
              size="md"
              aria-disabled={!ok || restore.isPending || undefined}
              onClick={() => {
                if (ok && !restore.isPending) restore.mutate(b.name)
              }}
            >
              {restore.isPending ? 'Checking and taking a safety backup…' : 'Restore and restart'}
            </Button>
          </div>
        </AlertDialog.Content>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  )
}

function DeleteButton({ b, label }: { b: Backup; label: string }) {
  const del = useDeleteBackup()
  return (
    <AlertDialog.Root onOpenChange={(o) => !o && del.reset()}>
      <AlertDialog.Trigger
        className={buttonClass('quiet', 'sm', 'bg-transparent border-transparent')}
        aria-label={`Delete backup from ${label}`}
      >
        Delete
      </AlertDialog.Trigger>
      <AlertDialog.Portal>
        <AlertDialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <AlertDialog.Content className="fixed left-1/2 top-1/2 z-50 flex w-[min(480px,92vw)] -translate-x-1/2 -translate-y-1/2 flex-col gap-4 rounded-md border border-line-strong bg-panel p-6">
          <AlertDialog.Title className="t-section m-0">Delete the backup from {label}?</AlertDialog.Title>
          <AlertDialog.Description className="m-0 text-sm leading-normal text-text-2">
            The file <span className="break-all font-mono text-xs">{b.name}</span> is removed from the backups
            folder. This can’t be undone. Other backups stay.
          </AlertDialog.Description>
          {del.error ? <ErrorPanel error={del.error} /> : null}
          <div className="flex flex-wrap justify-end gap-2.5">
            <AlertDialog.Cancel className={buttonClass('secondary', 'md')}>Keep it</AlertDialog.Cancel>
            <AlertDialog.Action
              className={buttonClass('danger', 'md')}
              onClick={(e) => {
                e.preventDefault()
                del.mutate(b.name)
              }}
            >
              {del.isPending ? 'Deleting…' : 'Delete backup'}
            </AlertDialog.Action>
          </div>
        </AlertDialog.Content>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  )
}

function KeepStepper() {
  const st = useQuery(systemSettingsQuery)
  const save = useSaveSystemSettings()
  if (!st.data) return null
  const v = st.data
  return (
    <span className="flex flex-wrap items-center gap-2">
      <span className="t-label" id="keep-l">
        Keep
      </span>
      <Stepper
        options={
          keepOptions.includes(v.backupKeep)
            ? keepOptions
            : [...keepOptions, v.backupKeep].sort((a, b) => a - b)
        }
        value={v.backupKeep}
        onChange={(n) => save.mutate({ ...v, backupKeep: n })}
        format={(n) => String(n)}
        label="Scheduled backups to keep"
        decreaseLabel="Keep fewer backups"
        increaseLabel="Keep more backups"
        disabled={save.isPending}
      />
      <span className="font-mono text-xs text-text-2" aria-live="polite">
        {save.isError ? '✕ not saved' : save.isSuccess ? '● saved' : ''}
      </span>
    </span>
  )
}

/** Backups (D2System): the table with download and restore, keep N, upload. */
export function BackupsSection({ tz, now, clock24 }: { tz: string; now: number; clock24: boolean }) {
  const q = useQuery(backupsQuery)
  const upload = useUploadBackup()
  const file = useRef<HTMLInputElement>(null)
  const data = q.data
  const owner = data?.canRestore ?? false
  const sched = data?.schedule
  // "Fri 20 Nov 03:00"
  const when = (ms: number) =>
    formatStamp(ms, tz, clock24).replace(
      /\b([A-Z])([A-Z]+)\b/g,
      (_m, a: string, b: string) => a + b.toLowerCase(),
    )
  const cols: Column<Backup>[] = [
    {
      key: 'taken',
      header: 'Taken',
      className: 'font-mono text-[13px] whitespace-nowrap',
      render: (b) => when(b.takenAt),
    },
    {
      key: 'kind',
      header: 'Kind',
      render: (b) => (
        <span
          title={kindHelp[b.kind]}
          className={cx(
            'whitespace-nowrap rounded-sm border px-2 py-0.5 font-mono text-xs',
            kindTone[b.kind],
          )}
        >
          {kindWord[b.kind] ?? b.kind}
        </span>
      ),
    },
    {
      key: 'contains',
      header: 'Contains',
      className: 'text-text-2',
      render: (b) => (
        <span className="flex flex-col gap-0.5">
          <span>{contents(b.contents)}</span>
          {b.note ? <span className="font-mono text-xs text-muted">{b.note}</span> : null}
        </span>
      ),
    },
    {
      key: 'size',
      header: 'Size',
      numeric: true,
      className: 'font-mono text-[13px]',
      render: (b) => mib(b.size),
    },
    {
      key: 'actions',
      header: 'Actions',
      srHeader: true,
      align: 'right',
      className: 'whitespace-nowrap',
      render: (b) =>
        owner ? (
          <span className="inline-flex gap-1.5">
            <a
              href={backupDownloadUrl(b.name)}
              download={b.name}
              className={buttonClass('quiet', 'sm')}
              aria-label={`Download backup from ${when(b.takenAt)}`}
            >
              Download
            </a>
            <RestoreButton b={b} label={when(b.takenAt)} />
            <DeleteButton b={b} label={when(b.takenAt)} />
          </span>
        ) : (
          <span className="font-mono text-xs text-muted">owner only</span>
        ),
    },
  ]
  return (
    <section aria-labelledby="bak-h" className="flex scroll-mt-6 flex-col gap-3" id="backups">
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <h2 id="bak-h" className="t-section m-0 min-w-0 [overflow-wrap:anywhere]">
          Backups{' '}
          <span className="t-small font-sans font-normal">
            {sched
              ? `${sched.enabled ? `every ${sched.intervalS >= 86400 ? `${sched.intervalS / 86400} d` : `${sched.intervalS / 3600} h`}${sched.atMinute >= 0 ? ` at ${String(Math.floor(sched.atMinute / 60)).padStart(2, '0')}:${String(sched.atMinute % 60).padStart(2, '0')}` : ''} · next ${formatWhen(sched.nextRun, now, tz, clock24)}` : 'scheduled backups off'} · `
              : ''}
            {data ? `keep ${data.keep} · ${data.dir}` : ''}
          </span>
        </h2>
        <div className="flex flex-wrap items-center gap-3">
          {/* Only the owner changes how many are kept (item 130). */}
          {owner ? <KeepStepper /> : null}
          <Link
            to="/settings/general"
            hash="scheduler"
            className="flex min-h-11 phone:min-h-10 items-center text-sm font-semibold"
          >
            Change schedule →
          </Link>
        </div>
      </div>
      {q.error ? <ErrorPanel error={q.error} onRetry={() => void q.refetch()} /> : null}
      <DataTable
        caption="Backups"
        columns={cols}
        rows={data?.items ?? []}
        rowKey={(b) => b.name}
        loading={q.isPending}
        minWidth={760}
        empty={
          <span>
            No backups yet. The first scheduled one runs{' '}
            {sched ? formatWhen(sched.nextRun, now, tz, clock24) : 'tonight'}; or press{' '}
            <strong className="text-text">Back up now</strong> above.
          </span>
        }
      />
      <div className="flex flex-wrap items-center gap-3 text-[13px] text-text-2">
        <span>
          A backup holds the database, the key that opens its passwords and keys, and the settings. Keep
          downloaded backups private. Pre-update, safety and uploaded backups keep the latest{' '}
          {data?.keepAutomatic ?? 5} of each.
        </span>
        {owner ? (
          <>
            <input
              ref={file}
              type="file"
              accept=".zip,application/zip"
              hidden
              onChange={(e) => {
                const f = e.target.files?.[0]
                if (f) upload.mutate(f)
                e.target.value = ''
              }}
            />
            <Button
              variant="secondary"
              size="sm"
              onClick={() => file.current?.click()}
              disabled={upload.isPending}
            >
              {upload.isPending ? 'Checking the file…' : 'Upload a backup to restore'}
            </Button>
            <span aria-live="polite" className="font-mono text-xs">
              {upload.isSuccess ? (
                <span className="text-ok">● Uploaded and checked: it’s in the list as Uploaded</span>
              ) : null}
            </span>
          </>
        ) : (
          <span className="font-mono text-xs text-muted">
            Only the owner downloads, restores or deletes backups.
          </span>
        )}
      </div>
      {upload.error ? <ErrorPanel error={upload.error} /> : null}
      <OffsiteBackups when={when} owner={owner} />
    </section>
  )
}
