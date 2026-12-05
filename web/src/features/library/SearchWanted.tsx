import { Link } from '@tanstack/react-router'
import { useSearchWanted } from '@/api/films'
import type { Schemas } from '@/api/client'
import { Button, cx } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'

type Kind = Schemas['WantedSearchInput']['kind']

/**
 * Search one wanted film, series or album from its row or card
 * (field-notes items 17 and 18). It is busy while the search is queued,
 * then says so; the search itself shows in Activity.
 */
export function SearchOneButton({
  kind,
  id,
  title,
  className,
  variant = 'secondary',
  overlay,
}: {
  kind: Kind
  id: number
  title: string
  className?: string
  variant?: 'secondary' | 'quiet'
  /** Laid over its own card's artwork (a wanted poster): the card's link is under it by design. */
  overlay?: boolean
}) {
  const run = useSearchWanted()
  return (
    <Button
      size="sm"
      variant={variant}
      className={className}
      data-overlay={overlay ? 'card' : undefined}
      busy={run.isPending}
      busyLabel="Queuing…"
      // Each name starts with the words on the button (axe label-content-name-mismatch).
      aria-label={
        run.isError
          ? `Try again: search for ${title}`
          : run.isSuccess
            ? `Queued: search for ${title}`
            : `Search for ${title}`
      }
      title={run.error ? 'The search couldn’t be queued. Try again, or see System · Logs.' : undefined}
      onClick={() => run.mutate({ kind, ids: [id] })}
    >
      {run.isError ? '▲ Try again' : run.isSuccess ? '✓ Queued' : 'Search'}
    </Button>
  )
}

/**
 * "Search all wanted (N)" for exactly what a list shows: by ids, or for
 * films by the page's filter. Progress shows in System, grabs in Activity.
 */
export function SearchAllWanted({
  label,
  count,
  unit,
  body,
  className,
}: {
  /** e.g. "Search all wanted" or "Search all missing episodes". */
  label: string
  count: number
  /** What count counts, when not the label's own noun: "series". */
  unit?: string
  body: Schemas['WantedSearchInput']
  className?: string
}) {
  const run = useSearchWanted()
  if (count === 0) return null
  return (
    <div className={cx('flex flex-wrap items-center gap-3', className)}>
      <Button
        variant="primary"
        size="sm"
        busy={run.isPending}
        busyLabel="Queuing…"
        onClick={() => run.mutate(body)}
      >
        {`${label} (${count}${unit ? ` ${unit}` : ''})`}
      </Button>
      {run.isSuccess ? (
        <span role="status" className="font-mono text-xs text-text-2">
          ✓ Queued · progress in{' '}
          <Link to="/system" className="text-teal underline underline-offset-2">
            System · Running now
          </Link>
          , grabs in{' '}
          <Link to="/activity" className="text-teal underline underline-offset-2">
            Activity
          </Link>
        </span>
      ) : null}
      <InlineProblem error={run.error} />
    </div>
  )
}
