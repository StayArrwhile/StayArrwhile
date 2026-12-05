import { Link } from '@tanstack/react-router'
import { useResolveSubtitle, type SubtitleProblem } from '@/api/subtitles'
import { Button } from '@/components/primitives'
import { NeedsYouCard } from '@/components/v2'
import { InlineProblem } from '@/features/shell/ErrorPanel'

/**
 * A subtitle whose sync failed: the unsynced file is in place, and the
 * owner decides — try again, keep it as it is, or find another. Since
 * v0.3.3 it is a Needs you card like the others on Activity and Home.
 * A subtitle synced with a large shift (item 115) is one too: it's in
 * place, synced, but may be for a different cut.
 */
export function SubtitleNeedsYou({ problem: p }: { problem: SubtitleProblem }) {
  const resolve = useResolveSubtitle()
  const busy = (a: string) => resolve.isPending && resolve.variables?.action === a
  if (p.kind === 'shift') return <LargeShift problem={p} />
  return (
    <NeedsYouCard
      tone="warn"
      title={`Subtitle kept unsynced · ${p.langName}`}
      subject={
        <Link
          to={p.itemKind === 'film' ? '/films/$id' : '/series/$id'}
          params={{ id: String(p.itemId) }}
          className="tap text-text no-underline hover:underline"
        >
          {p.itemTitle}
        </Link>
      }
      detail={
        <>
          The sync to the audio failed, so the subtitle is in place as it came: it may run early or late.{' '}
          {p.problem}
        </>
      }
      actions={
        <>
          <Button
            variant="primary"
            size="sm"
            busy={busy('retry_sync')}
            onClick={() => resolve.mutate({ id: p.id, action: 'retry_sync' })}
          >
            Try the sync again
          </Button>
          <Button
            variant="secondary"
            size="sm"
            busy={busy('replace')}
            onClick={() => resolve.mutate({ id: p.id, action: 'replace' })}
          >
            Find another subtitle
          </Button>
          <Button
            variant="quiet"
            size="sm"
            busy={busy('keep')}
            onClick={() => resolve.mutate({ id: p.id, action: 'keep' })}
          >
            Keep it unsynced
          </Button>
        </>
      }
    >
      <span className="t-readout break-all text-xs text-text-2">{p.path.split('/').pop()}</span>
      <InlineProblem error={resolve.error} />
    </NeedsYouCard>
  )
}

/** A subtitle the sync moved more than a minute: keep it, or find another. */
function LargeShift({ problem: p }: { problem: SubtitleProblem }) {
  const resolve = useResolveSubtitle()
  const busy = (a: string) => resolve.isPending && resolve.variables?.action === a
  return (
    <NeedsYouCard
      tone="warn"
      title={`Subtitle moved a long way · ${p.langName}`}
      subject={
        <Link
          to={p.itemKind === 'film' ? '/films/$id' : '/series/$id'}
          params={{ id: String(p.itemId) }}
          className="tap text-text no-underline hover:underline"
        >
          {p.itemTitle}
        </Link>
      }
      detail={<>{p.problem}.</>}
      actions={
        <>
          <Button
            variant="primary"
            size="sm"
            busy={busy('replace')}
            onClick={() => resolve.mutate({ id: p.id, action: 'replace' })}
          >
            Find another subtitle
          </Button>
          <Button
            variant="quiet"
            size="sm"
            busy={busy('keep')}
            onClick={() => resolve.mutate({ id: p.id, action: 'keep' })}
          >
            It plays in step: keep it
          </Button>
        </>
      }
    >
      <span className="t-readout break-all text-xs text-text-2">{p.path.split('/').pop()}</span>
      <InlineProblem error={resolve.error} />
    </NeedsYouCard>
  )
}
