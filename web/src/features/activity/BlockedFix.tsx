import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { AlertDialog } from 'radix-ui'
import { useState } from 'react'
import { api, unwrap } from '@/api/client'
import { useResolve, type QueueItem, type ResolveAction } from '@/api/films'
import { Button, buttonClass } from '@/components/primitives'
import { flightOfQueue, NeedsYouCard, Sheet } from '@/components/v2'
import { flightImage } from '@/features/flight/Flight'
import { TrackCompare } from '@/features/music/TrackCompare'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { formatBytes, formatClock } from '@/lib/format'
import { useShell } from '@/features/shell/ShellContext'

/**
 * A held-up import (v0.3.3): what happened, the title it is for, why, and
 * its fixes as buttons, in place, with ▲ as its flight is ▲ Delayed (it
 * waits on the owner; ✕ is only for what nothing will retry). The same card
 * on Home and on Activity;
 * `compact` (Home, the tray) leaves out the track comparison and the
 * release's name, which Activity shows.
 */
export function BlockedFix({ item, compact }: { item: QueueItem; compact?: boolean }) {
  const b = item.blocked
  const resolve = useResolve()
  const [inspect, setInspect] = useState(false)
  if (!b) return null
  const f = flightOfQueue(item)
  const name = item.itemTitle || item.title
  const what = b.title.replace(/^Import (blocked|needs you|paused|waiting|failed):\s*/i, '')
  return (
    <NeedsYouCard
      tone="warn"
      title={what.charAt(0).toUpperCase() + what.slice(1)}
      subject={
        <>
          {f.href ? (
            <Link to={f.href} className="tap text-text no-underline hover:underline">
              {name}
            </Link>
          ) : (
            name
          )}
          {item.label ? <span className="font-normal text-text-2"> · {item.label}</span> : null}
        </>
      }
      detail={b.detail}
      image={flightImage(f) ?? ''}
      square={item.itemKind === 'album'}
      actions={
        <>
          {b.choices.map((c) => {
            if (c.action === 'inspect')
              return (
                <Button key={c.action} variant="secondary" size="sm" onClick={() => setInspect(true)}>
                  {c.label}
                </Button>
              )
            if (c.action === 'settings' && c.href) {
              const [to, hash] = c.href.split('#')
              return (
                <Link key={c.action} to={to} hash={hash} className={buttonClass('secondary', 'sm')}>
                  {c.label}
                </Link>
              )
            }
            const run = () => resolve.mutate({ id: item.id, action: c.action as ResolveAction })
            const busy = resolve.isPending && resolve.variables?.action === c.action
            if (c.confirm)
              return (
                <AlertDialog.Root key={c.action}>
                  <AlertDialog.Trigger asChild>
                    <Button variant={c.primary ? 'primary' : 'secondary'} size="sm" busy={busy}>
                      {c.label}
                    </Button>
                  </AlertDialog.Trigger>
                  <AlertDialog.Portal>
                    <AlertDialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
                    <AlertDialog.Content className="fixed left-1/2 top-1/2 z-50 flex w-[min(480px,92vw)] -translate-x-1/2 -translate-y-1/2 flex-col gap-4 rounded-card border border-line-strong bg-raised p-6">
                      <AlertDialog.Title className="t-section m-0">{c.label}?</AlertDialog.Title>
                      <AlertDialog.Description className="t-body m-0 text-text-2">
                        {c.confirm}
                      </AlertDialog.Description>
                      <div className="flex flex-wrap justify-end gap-2">
                        <AlertDialog.Cancel className={buttonClass('secondary', 'md')}>
                          Cancel
                        </AlertDialog.Cancel>
                        <AlertDialog.Action className={buttonClass('danger', 'md')} onClick={run}>
                          {c.label}
                        </AlertDialog.Action>
                      </div>
                    </AlertDialog.Content>
                  </AlertDialog.Portal>
                </AlertDialog.Root>
              )
            return (
              <Button
                key={c.action}
                variant={c.primary ? 'primary' : 'secondary'}
                size="sm"
                busy={busy}
                onClick={run}
              >
                {c.label}
              </Button>
            )
          })}
        </>
      }
    >
      {item.heal && item.heal.nextAt === 0 && item.heal.tried.length ? (
        <div className="flex flex-col gap-1">
          <span className="t-label">
            Tried {item.heal.tried.length} {item.heal.tried.length === 1 ? 'time' : 'times'} by itself
          </span>
          {!compact ? (
            <ol className="m-0 flex list-decimal flex-col gap-0.5 pl-5 text-sm">
              {item.heal.tried.map((t, i) => (
                <li key={i} className="[overflow-wrap:anywhere]">
                  {t}
                </li>
              ))}
            </ol>
          ) : null}
        </div>
      ) : null}
      {!compact && b.match ? <TrackCompare match={b.match} title={name} /> : null}
      {!compact ? <span className="t-readout break-all text-xs text-text-2">{item.title}</span> : null}
      <InlineProblem error={resolve.error} />
      {inspect ? <FilesSheet item={item} onClose={() => setInspect(false)} /> : null}
    </NeedsYouCard>
  )
}

/**
 * A held-up import the autopilot is trying again (F13): ◐, the try and
 * when, and why it was held up.
 */
export function HealLine({ item }: { item: QueueItem }) {
  const { summary } = useShell()
  const h = item.heal
  if (!h || h.nextAt === 0) return null
  const at = formatClock(h.nextAt, summary?.timeZone ?? 'UTC', summary?.ui.clock24 ?? true)
  return (
    <p className="t-small m-0">
      <span className="font-semibold text-teal">
        <span aria-hidden="true">◐ </span>Fixing itself
      </span>
      {` · try ${h.tries + 1} of ${h.maxTries} at ${at}`}
      {item.blocked ? ` · ${item.blocked.title}` : ''}
    </p>
  )
}

function FilesSheet({ item, onClose }: { item: QueueItem; onClose: () => void }) {
  const files = useQuery({
    queryKey: ['queue', item.id, 'files'],
    queryFn: () => unwrap(api.GET('/queue/{id}/files', { params: { path: { id: item.id } } })),
  })
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()} title="Files in this download" from="center" narrow>
      <p className="t-readout m-0 break-all text-xs text-text-2">{item.title}</p>
      {files.isPending ? (
        <p role="status" className="t-small m-0">
          Reading the folder…
        </p>
      ) : files.error ? (
        <InlineProblem error={files.error} />
      ) : (
        <ul className="m-0 flex list-none flex-col p-0">
          {files.data?.map((f) => (
            <li key={f.name} className="flex justify-between gap-4 border-b border-line py-2 text-sm">
              <span className="t-readout break-all">{f.name}</span>
              <span className="t-readout whitespace-nowrap text-text-2">{formatBytes(f.size)}</span>
            </li>
          ))}
        </ul>
      )}
    </Sheet>
  )
}
