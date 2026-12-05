import { ApiError } from '@/api/client'
import { Button, cx } from '@/components/primitives'

/** Errors in plain words, with a next step (Definition of done). */
export function ErrorPanel({
  error,
  onRetry,
  fullPage,
}: {
  error: unknown
  onRetry?: () => void
  fullPage?: boolean
}) {
  const p =
    error instanceof ApiError
      ? error.problem
      : {
          title: 'Something went wrong',
          detail: 'This page hit an unexpected error.',
          fix: 'Reload the page. If it keeps happening, check the logs in /config/logs.',
        }
  return (
    <div className={cx(fullPage && 'flex min-h-screen items-center justify-center bg-bg p-6')}>
      <div
        role="alert"
        className="flex max-w-[640px] flex-col gap-2.5 rounded-md border border-error-edge bg-panel p-5"
      >
        <span className="font-mono text-xs font-semibold uppercase tracking-[0.14em] text-error-text">
          <span aria-hidden="true">✕ </span>
          {p.title}
        </span>
        <p className="m-0 text-[15px] leading-normal">{p.detail}</p>
        {p.fix ? <p className="m-0 text-sm leading-normal text-text-2">{p.fix}</p> : null}
        {onRetry ? (
          <div>
            <Button variant="secondary" size="sm" onClick={onRetry}>
              Try again
            </Button>
          </div>
        ) : null}
      </div>
    </div>
  )
}

/** Inline problem from a failed mutation. */
export function InlineProblem({ error }: { error: unknown }) {
  if (!error) return null
  const p =
    error instanceof ApiError
      ? error.problem
      : { title: 'Something went wrong', detail: String(error), fix: '' }
  return (
    <div
      role="alert"
      className="flex items-start gap-2.5 rounded-md border border-error-edge bg-panel p-3 text-[13px] leading-normal"
    >
      <span aria-hidden="true" className="font-mono font-semibold text-error-text">
        ✕
      </span>
      <span>
        <strong className="font-semibold">{p.title}.</strong> {p.detail}{' '}
        {p.fix ? <span className="text-text-2">{p.fix}</span> : null}
      </span>
    </div>
  )
}
