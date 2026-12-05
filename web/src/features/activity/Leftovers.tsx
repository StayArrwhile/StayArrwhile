import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { AlertDialog } from 'radix-ui'
import { leftoversQuery, useLookAgain, useRemoveLeftovers, type Leftover } from '@/api/leftovers'
import { Button, buttonClass, StatusText, type Tone } from '@/components/primitives'
import { Section } from '@/components/v2'
import { ago } from '@/features/library/bannerWords'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { formatBytes } from '@/lib/format'

const kinds: Record<Leftover['kind'], { word: string; tone: Tone }> = {
  imported: { word: 'Imported', tone: 'ok' },
  partial: { word: 'Partial', tone: 'progress' },
  unknown: { word: 'Unknown', tone: 'idle' },
}

/**
 * Left in the download folder (v0.4.3, item 124): files and folders in the
 * download clients' folders that no download in the client matches. A
 * client that removed a torrent by itself (its share limit) left them for
 * ever. Each says what it is with a symbol and a word; Remove deletes one
 * (after a confirm), Remove all imported deletes those the library has its
 * own copy of. Hidden when the autopilot's part is Off, or nothing is left.
 */
export function Leftovers() {
  const q = useQuery(leftoversQuery)
  const look = useLookAgain()
  const remove = useRemoveLeftovers()
  // A clock for "Looked 3 min ago" (item 154), a tick every 15 s.
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 15_000)
    return () => window.clearInterval(id)
  }, [])
  const d = q.data
  if (!d || d.mode === 'off' || (d.items.length === 0 && d.skipped.length === 0)) return null
  const imported = d.items.filter((l) => l.kind === 'imported')
  const busy = (l?: Leftover) =>
    remove.isPending &&
    (l ? 'path' in remove.variables && remove.variables.path === l.path : 'imported' in remove.variables)
  return (
    <Section
      id="leftovers"
      title="Left in the download folder"
      note={
        d.items.length
          ? `${d.items.length} ${d.items.length === 1 ? 'thing' : 'things'} · ${formatBytes(d.total)}`
          : undefined
      }
      more={
        <Link
          to="/settings/autopilot"
          hash="leftovers"
          className="tap text-text-2 no-underline hover:text-text"
        >
          Settings <span aria-hidden="true">›</span>
        </Link>
      }
    >
      <p className="t-body m-0 max-w-[68ch] text-text-2">
        No download in the client matches these. Imported ones are safe to remove: the library has its own
        copy.
        {d.mode === 'auto' ? ' The autopilot removes those by itself; the rest wait for you.' : null}
      </p>
      {d.skipped.map((s) => (
        <p key={s} className="t-small m-0">
          <StatusText tone="warn">Not looked at</StatusText> {s}
        </p>
      ))}
      {d.items.length ? (
        <ul aria-label="Left in the download folder" className="m-0 flex list-none flex-col gap-2 p-0">
          {d.items.map((l) => {
            const k = kinds[l.kind]
            return (
              <li
                key={l.path}
                className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 rounded-card border border-line bg-panel px-4 py-3"
              >
                <StatusText tone={k.tone}>{k.word}</StatusText>
                <span className="min-w-0 break-all text-[15px] font-semibold">{l.name}</span>
                <span className="t-small">{formatBytes(l.size)}</span>
                <span className="t-small text-text-2">{l.client}</span>
                <span className="ml-auto">
                  <ConfirmRemove
                    leftover={l}
                    busy={busy(l)}
                    onConfirm={() => remove.mutate({ path: l.path })}
                  />
                </span>
                <span className="t-small basis-full text-text-2">{l.note}</span>
                {l.wait ? (
                  <span className="t-small basis-full">
                    <StatusText tone="progress">Waits</StatusText> {l.wait}
                  </span>
                ) : null}
                <span className="t-readout basis-full break-all text-xs text-text-2">{l.path}</span>
              </li>
            )
          })}
        </ul>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        {imported.length ? (
          <Button variant="primary" busy={busy()} onClick={() => remove.mutate({ imported: true })}>
            Remove all imported ({formatBytes(d.imported)})
          </Button>
        ) : null}
        <Button variant="secondary" busy={look.isPending} onClick={() => look.mutate()}>
          Look again
        </Button>
        {/* Item 154: Look again says it looked, and when. */}
        <span role="status" className="t-small text-text-2">
          {d.checkedAt ? `Looked ${ago(d.checkedAt, now)}` : null}
        </span>
        {remove.data ? <RemoveSaid freed={remove.data.freed} kept={remove.data.kept} /> : null}
        <InlineProblem error={remove.error ?? look.error} />
      </div>
    </Section>
  )
}

/**
 * What Remove all imported did, in words (item 154): what it freed, and
 * what it kept and why. It said only "Freed 0 B" when everything waited.
 */
function RemoveSaid({ freed, kept }: { freed: number; kept: Leftover[] }) {
  return (
    <div role="status" className="t-small flex basis-full flex-col gap-1">
      {freed > 0 || kept.length === 0 ? (
        <span>
          <StatusText tone="ok">Freed {formatBytes(freed)}</StatusText>
        </span>
      ) : (
        <span>
          <StatusText tone="progress">Nothing removed yet</StatusText>{' '}
          {kept.length === 1 ? 'The imported one waits:' : `The ${kept.length} imported ones wait:`}
        </span>
      )}
      {kept.map((l) => (
        <span key={l.path} className="text-text-2">
          {freed > 0 ? 'Kept ' : ''}
          {l.name}: {l.wait}.
        </span>
      ))}
    </div>
  )
}

/** Remove, after saying what goes for good. */
function ConfirmRemove({
  leftover: l,
  busy,
  onConfirm,
}: {
  leftover: Leftover
  busy: boolean
  onConfirm: () => void
}) {
  return (
    <AlertDialog.Root>
      <AlertDialog.Trigger asChild>
        <Button variant="secondary" size="sm" busy={busy} aria-label={`Remove ${l.name}`}>
          Remove
        </Button>
      </AlertDialog.Trigger>
      <AlertDialog.Portal>
        <AlertDialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <AlertDialog.Content className="fixed left-1/2 top-1/2 z-50 flex w-[min(480px,92vw)] -translate-x-1/2 -translate-y-1/2 flex-col gap-4 rounded-card border border-line-strong bg-raised p-6">
          <AlertDialog.Title className="t-section m-0">Remove {l.name}?</AlertDialog.Title>
          <AlertDialog.Description className="t-body m-0 text-text-2">
            This deletes {formatBytes(l.size)} from {l.client}&rsquo;s download folder for good. {l.note}
          </AlertDialog.Description>
          <div className="flex flex-wrap justify-end gap-2">
            <AlertDialog.Cancel className={buttonClass('secondary', 'md')}>Cancel</AlertDialog.Cancel>
            <AlertDialog.Action className={buttonClass('danger', 'md')} onClick={onConfirm}>
              Remove
            </AlertDialog.Action>
          </div>
        </AlertDialog.Content>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  )
}
