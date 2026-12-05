import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { overviewQuery } from '@/api/series'
import { buttonClass } from '@/components/primitives'
import { NeedsYouCard, Skeleton, TrayLine } from '@/components/v2'
import { FlightView } from '@/features/flight/Flight'
import { HrefLink } from '@/features/library/LibraryRows'
import { indexerTrouble } from './navNotes'
import { useShell } from './ShellContext'

/**
 * The status tray (v0.3.3): from any page, the same Needs you cards and
 * harbour flights as Home, then the way to Activity, the clock and the next
 * RSS run. It reads the owner's Home answer, and only while it is open.
 */
export function TrayContents({ footer }: { footer: string }) {
  const { summary } = useShell()
  const overview = useQuery(overviewQuery)
  const d = overview.data
  const needs = d?.needs?.items ?? []
  const flights = (d?.board ?? []).filter((f) => f.state !== 'landed').slice(0, 4)
  const { resting } = indexerTrouble(summary?.counts)
  const fix: Record<string, { to: string; label: string }> = {
    blocked: { to: '/activity', label: 'Fix in Activity' },
    subtitles: { to: '/activity', label: 'Open Activity' },
    storms: { to: '/forecast', label: 'Open Coming up' },
    system: { to: '/system', label: 'Open System' },
    requests: { to: '/requests', label: 'Open Requests' },
    // v0.4.0: the autopilot's cards and the VPN guard.
    autopilot: { to: '/activity', label: 'Decide in Activity' },
    vpn: { to: '/settings/autopilot#vpn', label: 'Open the VPN guard' },
    // v0.4.1 (item 97): what the disk scan found.
    found: { to: '/library/found', label: 'Open Found on disk' },
  }
  return (
    <div className="flex max-h-[min(640px,80dvh)] flex-col gap-2 overflow-y-auto p-1">
      {!d ? (
        <Skeleton shape="text" />
      ) : (
        <>
          {needs.length ? (
            <ul aria-label="Needs you" className="m-0 flex list-none flex-col gap-2 p-0">
              {needs.map((n) => (
                <li key={n.kind}>
                  <NeedsYouCard
                    tone={n.tone}
                    title={n.title}
                    detail={n.detail}
                    className="!p-3"
                    actions={
                      <HrefLink href={fix[n.kind]?.to ?? n.href} className={buttonClass('secondary', 'sm')}>
                        {fix[n.kind]?.label ?? 'Open'}
                      </HrefLink>
                    }
                  />
                </li>
              ))}
            </ul>
          ) : (
            <TrayLine tone="ok">Nothing needs you</TrayLine>
          )}
          {resting > 0 ? (
            <TrayLine
              tone="warn"
              render={(className, children) => (
                <Link to="/indexers" className={className}>
                  {children}
                </Link>
              )}
            >
              {resting} {resting === 1 ? 'indexer is' : 'indexers are'} resting
            </TrayLine>
          ) : null}
          {flights.length ? (
            <ul aria-label="At sea" className="m-0 flex list-none flex-col gap-2 p-0">
              {flights.map((f) => (
                <li key={`${f.kind}-${f.id}-${f.queueId ?? 0}`}>
                  <FlightView flight={f} size="compact" className="!p-2.5" />
                </li>
              ))}
            </ul>
          ) : (
            <TrayLine tone="idle">Nothing at sea</TrayLine>
          )}
          <Link to="/activity" className="tap px-2.5 py-1 text-sm font-semibold">
            See all in Activity <span aria-hidden="true">›</span>
          </Link>
        </>
      )}
      <p className="t-readout m-0 border-t border-line-strong px-2.5 pb-1 pt-2.5 text-text-2">{footer}</p>
    </div>
  )
}
