import type { ReactNode } from 'react'
import { cx, type Tone } from './cx'
import { StatusPill } from './StatusPill'

export interface ConnectionCardProps {
  name: string
  kind?: string
  status: { tone: Tone; text: string; symbol?: string }
  /** Mono key/value rows: host, categories, latency… */
  rows?: Array<{ k: string; v: ReactNode }>
  note?: ReactNode
  actions?: ReactNode
  active?: boolean
  className?: string
}

/** Connection instrument card for a server or client (Connections, Setup, Import). */
export function ConnectionCard({
  name,
  kind,
  status,
  rows,
  note,
  actions,
  active,
  className,
}: ConnectionCardProps) {
  return (
    <div className={cx('flex flex-col gap-3.5 p-5', active ? 'bg-panel-active' : 'bg-panel', className)}>
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <span className="flex flex-col gap-0.5">
          <span className="type-display text-xl" style={{ fontStretch: '118%' }}>
            {name}
          </span>
          {kind ? <span className="font-mono text-xs text-text-2">{kind}</span> : null}
        </span>
        <StatusPill tone={status.tone} symbol={status.symbol} live>
          {status.text}
        </StatusPill>
      </div>
      {rows && rows.length > 0 ? (
        <dl className="m-0 flex flex-col font-mono text-[13px]">
          {rows.map((r) => (
            <div key={r.k} className="flex justify-between gap-4 border-t border-line py-[9px]">
              <dt className="text-muted">{r.k}</dt>
              <dd className="m-0 text-right font-semibold">{r.v}</dd>
            </div>
          ))}
        </dl>
      ) : null}
      {note ? <div className="text-sm leading-normal text-text-2">{note}</div> : null}
      {actions ? <div className="mt-auto flex flex-wrap gap-2">{actions}</div> : null}
    </div>
  )
}
