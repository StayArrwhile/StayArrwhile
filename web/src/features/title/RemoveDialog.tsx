import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useDeleteFilm } from '@/api/films'
import { useDeleteSeries } from '@/api/series'
import { buttonClass } from '@/components/primitives'
import { Sheet, SwitchLine } from '@/components/v2'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { useIsPhone } from '@/features/shell/useIsPhone'

/**
 * "Remove from library…" (a title's More menu): the same question and the
 * same choice about its files as before, on its own. Nothing is removed
 * until Remove is pressed; the files go to the recycle bin only when asked.
 */
export function RemoveDialog({
  kind,
  id,
  title,
  open,
  onOpenChange,
}: {
  kind: 'film' | 'series'
  id: number
  title: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const phone = useIsPhone()
  const navigate = useNavigate()
  const delFilm = useDeleteFilm()
  const delSeries = useDeleteSeries()
  const del = kind === 'film' ? delFilm : delSeries
  const [files, setFiles] = useState(false)
  return (
    <Sheet
      open={open}
      onOpenChange={onOpenChange}
      title={`Remove ${title} from the library?`}
      from={phone ? 'bottom' : 'center'}
      narrow
    >
      <div className="flex flex-col gap-4 pt-1">
        <p className="m-0 text-sm text-text-2">
          It leaves the library and nothing looks for it any more. Its files stay where they are unless you
          say otherwise.
        </p>
        <SwitchLine
          checked={files}
          onCheckedChange={setFiles}
          title="Also move its files to the recycle bin"
          note={files ? 'They can be put back from the recycle bin.' : undefined}
        />
        <InlineProblem error={del.error} />
        <div className="flex flex-wrap justify-end gap-2.5">
          <button
            type="button"
            onClick={() => onOpenChange(false)}
            className={buttonClass('secondary', 'md', 'rounded-control max-phone:flex-1')}
          >
            Keep it
          </button>
          <button
            type="button"
            disabled={del.isPending}
            aria-busy={del.isPending || undefined}
            onClick={() =>
              del.mutate(
                { id, deleteFiles: files },
                { onSuccess: () => void navigate({ to: kind === 'film' ? '/films' : '/series' }) },
              )
            }
            className={buttonClass('danger', 'md', 'rounded-control max-phone:flex-1')}
          >
            Remove {kind === 'film' ? 'film' : 'series'}
          </button>
        </div>
      </div>
    </Sheet>
  )
}
