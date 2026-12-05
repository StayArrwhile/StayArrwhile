import { cx } from './cx'
import { tokenize } from './tokenize'

export interface TokenChipProps {
  /** Token text without braces, e.g. "Series Title" or "season:00". */
  token: string
  /** When given, the chip is a button that inserts the token. */
  onInsert?: (token: string) => void
  /** Highlight a token already used in the pattern. */
  used?: boolean
  className?: string
}

/** A naming-template token, e.g. {Series Title}. Clicking inserts it. */
export function TokenChip({ token, onInsert, used, className }: TokenChipProps) {
  const cls = cx(
    'inline-flex min-h-11 items-center rounded-sm border px-2.5 phone:min-h-10 font-mono text-[13px]',
    used ? 'border-teal bg-panel-active text-teal' : 'border-line-strong bg-dial-face text-text',
    className,
  )
  const text = `{${token}}`
  if (!onInsert) return <code className={cls}>{text}</code>
  return (
    <button type="button" className={cls} onClick={() => onInsert(text)} aria-label={`Insert ${text}`}>
      {text}
    </button>
  )
}

/** Read-only pattern with its tokens shown as chips. */
export function PatternView({ pattern }: { pattern: string }) {
  return (
    <span className="flex flex-wrap items-center gap-2 font-mono text-[13px] phone:gap-1">
      {tokenize(pattern).map((p, i) =>
        p.token ? (
          <code key={i} className="rounded-sm border border-line-strong bg-dial-face px-1.5 py-0.5 text-teal">
            {p.text}
          </code>
        ) : (
          <span key={i} className="text-text-2">
            {p.text}
          </span>
        ),
      )}
    </span>
  )
}
