import { imageUrl } from '@/api/films'
import { urlBase } from '@/api/client'
import { requestStatus, type MediaRequest } from '@/api/household'
import { cx, StatusPill } from '@/components/primitives'

/** A small poster (26×40 in tables, 36×54 in lists), real art when there is some. */
export function Thumb({
  path,
  size = 'sm',
  className,
}: {
  path?: string
  size?: 'sm' | 'md'
  className?: string
}) {
  const src = imageUrl(urlBase(), 'w185', path || undefined)
  const dims = size === 'sm' ? 'h-10 w-[26px]' : 'h-[54px] w-9'
  return src ? (
    <img
      src={src}
      alt=""
      loading="lazy"
      className={cx('flex-none rounded-sm border border-line object-cover', dims, className)}
    />
  ) : (
    <span
      aria-hidden="true"
      className={cx(
        'box-border block flex-none rounded-sm border-b-[10px] border-brass bg-panel-active',
        dims,
        className,
      )}
    />
  )
}

export function RequestPill({ r }: { r: Pick<MediaRequest, 'status' | 'waiting'> }) {
  const s = requestStatus(r)
  return (
    <StatusPill tone={s.tone} symbol={s.symbol}>
      {s.text}
    </StatusPill>
  )
}

/** Initial in a circle, coloured by role. */
export function Avatar({ name, role, size = 40 }: { name: string; role?: string; size?: number }) {
  const tone =
    role === 'owner' || role === 'admin'
      ? 'border-brass text-brass'
      : role === 'kids'
        ? 'border-teal text-teal'
        : 'border-text text-text'
  return (
    <span
      aria-hidden="true"
      style={{ width: size, height: size }}
      className={cx(
        'box-border flex flex-none items-center justify-center rounded-full border font-mono text-sm font-semibold',
        tone,
      )}
    >
      {(name || '?').charAt(0).toUpperCase()}
    </span>
  )
}

/** Segments for a quota (filled = used). */
export function QuotaSegments({ used, limit, label }: { used: number; limit: number; label: string }) {
  if (limit < 0) {
    return (
      <span
        aria-hidden="true"
        className="box-border block h-2 rounded-[1px] border border-dashed border-line-strong"
      />
    )
  }
  const n = Math.max(1, limit)
  return (
    <span
      role="img"
      aria-label={`${label}: ${used} of ${limit} used`}
      className="grid gap-[3px]"
      style={{ gridTemplateColumns: `repeat(${n}, minmax(0, 1fr))` }}
    >
      {Array.from({ length: n }, (_, i) => (
        <span
          key={i}
          className={cx(
            'block h-2 rounded-[1px]',
            i < used ? (used >= limit ? 'bg-warn' : 'bg-teal') : 'bg-line',
          )}
        />
      ))}
    </span>
  )
}
