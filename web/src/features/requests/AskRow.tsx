import { Link } from '@tanstack/react-router'
import { useCreateRequest, useWithdrawRequest, type AskResult } from '@/api/household'
import { buttonClass, cx } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { Thumb } from './bits'
import { kindWord } from './words'

/** One search result to ask for (the old Ask page, now the top of Discover, F2): Ask or Add, Me too, ✓ Asked, or Open. */
export function AskRow({
  r,
  noneLeft,
  verb = 'Ask',
}: {
  r: AskResult
  noneLeft: boolean
  /** "Add" for accounts approved at once (F2). */
  verb?: 'Ask' | 'Add'
}) {
  const create = useCreateRequest()
  const withdraw = useWithdrawRequest()
  const title = `${r.title}${r.year ? ` (${r.year})` : ''}`
  const href = r.itemId ? `/${r.kind === 'series' ? 'series' : 'films'}/${r.itemId}` : undefined
  let control: React.ReactNode
  switch (r.action) {
    case 'open':
      control = href ? (
        <Link
          to={href}
          aria-label={`Open ${r.title}`}
          className={buttonClass('secondary', 'md', 'min-w-[76px]')}
        >
          Open
        </Link>
      ) : null
      break
    case 'asked':
      control = (
        <button
          type="button"
          aria-pressed="true"
          aria-label={
            r.request?.mine
              ? `Asked: cancel the request for ${r.title}`
              : `Me too: take back your vote for ${r.title}`
          }
          disabled={!!r.request?.mine && r.request.status !== 'pending'}
          onClick={() => r.request && withdraw.mutate(r.request.id)}
          className={buttonClass('secondary', 'md', 'min-w-[76px] !border-ok !text-ok')}
        >
          <span aria-hidden="true">✓ </span>
          {r.request?.mine ? 'Asked' : 'Me too'}
        </button>
      )
      break
    case 'metoo':
      control = (
        <button
          type="button"
          aria-pressed="false"
          aria-label={`Me too: ask for ${r.title} as well`}
          onClick={() => create.mutate({ kind: r.kind, tmdbId: r.tmdbId, source: 'discover' })}
          className={buttonClass('secondary', 'md', 'min-w-[76px]')}
        >
          Me too
        </button>
      )
      break
    case 'ask':
      control = (
        <button
          type="button"
          aria-pressed="false"
          aria-disabled={noneLeft || undefined}
          aria-label={verb === 'Add' ? `Add ${r.title}` : `Ask for ${r.title}`}
          onClick={() => !noneLeft && create.mutate({ kind: r.kind, tmdbId: r.tmdbId, source: 'discover' })}
          className={buttonClass(noneLeft ? 'secondary' : 'primary', 'md', 'min-w-[76px]')}
        >
          {verb}
        </button>
      )
      break
    default:
      control = null
  }
  return (
    <li className="flex flex-col gap-2 bg-panel p-3.5">
      <div className="flex items-center gap-3.5">
        <Thumb path={r.posterPath} size="md" />
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <span className="font-semibold">{title}</span>
          <span
            className={cx(
              'font-mono text-[11px] leading-snug',
              r.action === 'open'
                ? 'text-ok'
                : r.action === 'metoo' || r.action === 'asked'
                  ? 'text-warn'
                  : 'text-text-2',
            )}
          >
            {kindWord(r.kind)} · {r.action === 'open' ? '✓ ' : ''}
            {r.note}
          </span>
        </div>
        <span className="flex-none" aria-busy={create.isPending || withdraw.isPending || undefined}>
          {control}
        </span>
      </div>
      <InlineProblem error={create.error} />
      <InlineProblem error={withdraw.error} />
    </li>
  )
}
