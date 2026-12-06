import { Button, cx } from '@/components/primitives'
import type { Decision } from '@/api/films'
import { formatBytes } from '@/lib/format'

function age(iso: string, now: number): string {
  const t = Date.parse(iso)
  if (!t || t < 0) return '—'
  const h = Math.max(0, (now - t) / 3_600_000)
  if (h < 1) return `${Math.round(h * 60)} min`
  if (h < 48) return `${Math.round(h)} h`
  return `${Math.round(h / 24)} d`
}

/**
 * The interactive search's table: every release with its score, its custom
 * formats and each reason it was held or rejected. Unchanged from D2
 * inside (F25 proposal, film page, note 6); it lives on the Releases tab.
 */
export function ReleaseTable({
  decisions,
  loading,
  now,
  grabbing,
  grabbedGuid,
  onGrab,
  empty,
}: {
  decisions: Decision[]
  loading: boolean
  now: number
  grabbing?: string
  grabbedGuid: string | null
  onGrab: (d: Decision) => void
  /** What the table says when there are no rows (the default: none were found). */
  empty?: string
}) {
  return (
    <div
      className="relative overflow-x-auto rounded-md border border-line bg-panel"
      tabIndex={0}
      role="region"
      aria-label="Releases"
    >
      <table className="w-full min-w-[1040px] border-collapse text-sm">
        <thead>
          <tr className="text-left font-mono text-[11px] uppercase tracking-[0.12em] text-muted">
            {['Release', 'Indexer', 'Size', 'Age', 'Seeders / grabs', 'Quality', 'Score'].map((h, i) => (
              <th
                key={h}
                scope="col"
                className={cx(
                  'border-b border-line px-3 py-3 font-medium',
                  i === 0 && 'pl-[18px]',
                  i >= 2 && i !== 5 && 'text-right',
                )}
              >
                {h}
              </th>
            ))}
            <th scope="col" className="border-b border-line px-3 py-3 font-medium">
              <span className="sr-only">Action</span>
            </th>
          </tr>
        </thead>
        <tbody aria-busy={loading}>
          {loading && decisions.length === 0 ? (
            <tr>
              <td colSpan={8} className="px-[18px] py-6 font-mono text-xs text-text-2">
                Asking every indexer…
              </td>
            </tr>
          ) : decisions.length === 0 ? (
            <tr>
              <td colSpan={8} className="px-[18px] py-6 text-sm text-text-2">
                {empty ?? 'No releases found. Indexers may not have it yet; automatic searches keep trying.'}
              </td>
            </tr>
          ) : (
            decisions.map((d) => {
              const c = d.candidate
              const hot = d.recommended
              const grabbed = grabbedGuid === c.guid
              const pending = !d.pendingUntil.startsWith('0001')
              const reasons = d.rejections
              return (
                <tr key={`${c.indexerId}-${c.guid}`} className={hot ? 'bg-panel-active' : undefined}>
                  <td
                    className="border-b border-line py-3 pl-[18px] pr-3 align-top"
                    style={hot ? { boxShadow: 'inset 0 0 0 1px var(--brass)' } : undefined}
                  >
                    <span className="flex flex-col gap-1.5">
                      {hot ? (
                        <span className="self-start font-mono text-[11px] font-semibold tracking-[0.12em] text-brass">
                          ★ RECOMMENDED
                        </span>
                      ) : null}
                      <span
                        className={cx(
                          'break-all font-mono text-[13px]',
                          hot ? 'font-semibold text-text' : 'text-text-2',
                        )}
                      >
                        {c.title}
                      </span>
                      {d.formats.length > 0 ? (
                        <span className="flex flex-wrap gap-1">
                          {d.formats.map((f) => (
                            <span
                              key={f.id}
                              className={cx(
                                'rounded-sm border px-1.5 py-px font-mono text-[11px]',
                                f.score < 0
                                  ? 'border-error text-error-text'
                                  : 'border-line-strong text-text-2',
                              )}
                            >
                              {f.name} {f.score > 0 ? `+${f.score}` : f.score}
                            </span>
                          ))}
                        </span>
                      ) : null}
                      {reasons.length > 0 ? (
                        <span className="flex flex-col gap-0.5 text-[13px] leading-snug">
                          {reasons.map((r) => (
                            <span key={r.code} className={r.permanent ? 'text-error-text' : 'text-warn'}>
                              <span aria-hidden="true">{r.permanent ? '✕ ' : '◷ '}</span>
                              {r.permanent ? 'Rejected — ' : 'Held — '}
                              {r.message}
                            </span>
                          ))}
                        </span>
                      ) : hot ? (
                        <span className="text-[13px] text-ok">
                          <span aria-hidden="true">● </span>
                          {grabbed
                            ? 'Grabbed — sent to the download client.'
                            : pending
                              ? 'Best release, waiting for the delay profile.'
                              : 'Best release: grabbed automatically on the next search.'}
                        </span>
                      ) : (
                        <span className="text-[13px] text-text-2">
                          <span aria-hidden="true">○ </span>Acceptable, ranked lower.
                        </span>
                      )}
                      {d.fallback && !reasons.some((r) => r.permanent) ? (
                        <span className="text-[13px] text-text-2">
                          <span aria-hidden="true">◐ </span>
                          Bar lowered: the profile's fallback lets this in, and it upgrades later.
                        </span>
                      ) : null}
                    </span>
                  </td>
                  <td className="border-b border-line px-3 py-3 align-top">
                    {c.indexer}
                    <br />
                    <span className="font-mono text-xs text-muted">{c.protocol}</span>
                  </td>
                  <td className="whitespace-nowrap border-b border-line px-3 py-3 text-right align-top font-mono text-[13px]">
                    {/* An unknown size (the indexer gave none, or one that couldn't be read) says so. */}
                    {c.size > 0 ? formatBytes(c.size) : <span className="text-muted">size unknown</span>}
                  </td>
                  <td className="whitespace-nowrap border-b border-line px-3 py-3 text-right align-top font-mono text-[13px]">
                    {age(c.publishDate, now)}
                  </td>
                  <td className="whitespace-nowrap border-b border-line px-3 py-3 text-right align-top font-mono text-[13px]">
                    {c.protocol === 'torrent' ? `${c.seeders} seeders` : `${c.grabs} grabs`}
                  </td>
                  <td className="whitespace-nowrap border-b border-line px-3 py-3 align-top font-mono text-[13px]">
                    {d.quality.name}
                  </td>
                  <td
                    className={cx(
                      'whitespace-nowrap border-b border-line px-3 py-3 text-right align-top font-mono text-sm font-semibold',
                      d.score < 0 ? 'text-error-text' : hot ? 'text-teal' : 'text-text',
                    )}
                  >
                    {d.score > 0 ? `+${d.score}` : d.score}
                  </td>
                  <td className="border-b border-line px-3 py-3 align-top">
                    <Button
                      variant={hot && !grabbed ? 'primary' : 'secondary'}
                      size="sm"
                      busy={grabbing === c.guid}
                      disabled={grabbed || reasons.some((r) => r.code === 'unknown_item')}
                      aria-label={`${grabbed ? 'Grabbed' : hot ? 'Grab now' : reasons.length ? 'Override' : 'Grab'}: ${c.title}`}
                      onClick={() => onGrab(d)}
                    >
                      {grabbed ? (
                        <>
                          <span aria-hidden="true">● </span>Grabbed
                        </>
                      ) : hot ? (
                        'Grab now'
                      ) : reasons.length ? (
                        'Override'
                      ) : (
                        'Grab'
                      )}
                    </Button>
                  </td>
                </tr>
              )
            })
          )}
        </tbody>
      </table>
    </div>
  )
}
