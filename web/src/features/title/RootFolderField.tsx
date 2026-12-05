import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useBulkPlan, type BulkKind } from '@/api/bulk'
import { rootFoldersQuery } from '@/api/films'
import { SelectField } from '@/components/primitives'
import { folderChoice, rootKindOf, skipLine } from '@/features/library/bulkWords'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { formatBytes } from '@/lib/format'

/**
 * A title's root folder in its Edit dialog (item 104). Another folder moves
 * the title's folder there with its files, in a job with progress (Activity);
 * the title points at its new folder only once its files are all there.
 * Picking one asks the server what the move takes (the bulk change's dry run
 * for this one title), so the size and the time are said before Save.
 */
export function RootFolderField({
  kind,
  id,
  current,
  movingTo,
  value,
  onChange,
}: {
  kind: Extract<BulkKind, 'film' | 'series'>
  id: number
  /** The title's root folder now (none: an older title, before root folders). */
  current: number
  /** The folder its files are moving to, while that runs. */
  movingTo?: string
  /** The folder picked (0 or `current`: no move). */
  value: number
  onChange: (rootFolderId: number) => void
}) {
  const { data: roots } = useQuery(rootFoldersQuery)
  const folders = (roots ?? []).filter((f) => f.kind === rootKindOf(kind))
  const plan = useBulkPlan()
  const ask = plan.mutate
  const reset = plan.reset
  const moving = !!movingTo
  const other = value > 0 && value !== current
  useEffect(() => {
    if (other) ask({ kind, ids: [id], change: { action: 'rootFolder', rootFolderId: value } })
    else reset()
  }, [ask, reset, other, kind, id, value])

  if (moving) {
    return (
      <div className="flex flex-col gap-1">
        <span className="text-sm font-semibold">Root folder</span>
        <p role="status" className="m-0 text-sm">
          <span aria-hidden="true">◐ </span>Moving to{' '}
          <span className="font-mono text-[13px]">{movingTo}</span>
        </p>
        <p className="m-0 text-sm text-text-2">
          Activity shows how far it has got. It can move again once it's there.
        </p>
      </div>
    )
  }
  if (folders.length < 2 && folders.every((f) => f.id === current)) return null
  const p = plan.data
  return (
    <div className="flex flex-col gap-2">
      <SelectField
        label="Root folder"
        help="Another folder moves its files there; it keeps this one until they're all there."
        value={String(value || current || '')}
        onChange={(e) => onChange(Number(e.target.value))}
        options={[
          ...(current ? [] : [{ value: '', label: 'Pick a root folder' }]),
          ...folders.map((f) => ({ value: String(f.id), label: folderChoice(f, formatBytes) })),
        ]}
      />
      <div aria-live="polite" className="flex flex-col gap-1.5">
        {other && plan.isPending ? <p className="t-small m-0">Working out what the move takes…</p> : null}
        {other && p ? (
          p.changes > 0 ? (
            <>
              <p className="m-0 text-sm font-semibold">{p.question}</p>
              {p.cost ? <p className="m-0 text-sm">{p.cost}</p> : null}
              <p className="m-0 text-sm text-text-2">
                {p.detail} Saving starts the move; it can't be undone.
              </p>
            </>
          ) : (
            p.skipped.map((s) => (
              <p key={s.reason} className="m-0 text-sm text-text-2">
                <span aria-hidden="true">○ </span>
                {s.count === 1 ? s.reason.replace(/^./, (c) => c.toUpperCase()) : skipLine(s)}
              </p>
            ))
          )
        ) : null}
      </div>
      <InlineProblem error={other ? plan.error : null} />
    </div>
  )
}
