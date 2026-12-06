import { useEffect, useRef, useState } from 'react'
import { useReplaceMisfits, type FitReplaceInput, type FitReplacePlan } from '@/api/fit'
import { Button } from '@/components/primitives'
import { Sheet, SwitchLine } from '@/components/v2'
import { InlineProblem } from '@/features/shell/ErrorPanel'

/** Which titles a Replace for many takes: ids, or the Films page's filters. */
export type ReplaceMany = Pick<FitReplaceInput, 'kind' | 'ids' | 'filter'>

/**
 * Replace for many (v0.4.5: Select mode, Replace all, a series' episodes):
 * the server's plan first, in words (how many files, what they take now,
 * how many may go lower and from what to what, where the files they
 * replace go, and the ones left alone and why), then the request; the
 * replace job finds a copy that fits for each, a few at a time. A lower
 * quality, and files of a quality above their profile, are ticked here,
 * never assumed. Cancel has the focus.
 */
export function ReplaceManyDialog({ target, onClose }: { target: ReplaceMany; onClose: () => void }) {
  const [lower, setLower] = useState(false)
  const [above, setAbove] = useState(false)
  const plan = useReplaceMisfits()
  const run = useReplaceMisfits()
  const cancel = useRef<HTMLButtonElement>(null)
  const [kept, setKept] = useState<FitReplacePlan | undefined>(undefined)
  const key = JSON.stringify([target, lower, above])
  const ask = plan.mutate
  useEffect(() => {
    ask({ ...target, lower, above, dryRun: true }, { onSuccess: setKept })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ask, key])
  const p = plan.isError ? undefined : (plan.data ?? kept)
  const done = run.data
  return (
    <Sheet
      open
      onOpenChange={(o) => !o && onClose()}
      title="Replace with copies that fit"
      from="center"
      narrow
      initialFocus={cancel}
      footer={
        <div className="flex flex-wrap justify-end gap-2.5">
          <Button ref={cancel} variant="secondary" onClick={onClose}>
            {done ? 'Close' : 'Cancel'}
          </Button>
          {done ? null : (
            <Button
              variant="primary"
              disabled={!p || p.files === 0 || plan.isPending}
              busy={run.isPending}
              onClick={() => run.mutate({ ...target, lower, above })}
            >
              {p && p.files > 0 ? `Replace ${p.files === 1 ? 'it' : p.files}` : 'Nothing to replace'}
            </Button>
          )}
        </div>
      }
    >
      <div className="flex flex-col gap-4">
        <SwitchLine
          checked={lower}
          onCheckedChange={setLower}
          title="Allow a lower quality"
          note="Off: each copy stays at its file's own resolution."
          disabled={!!done}
        />
        <SwitchLine
          checked={above}
          onCheckedChange={setAbove}
          title="Include files of a quality above their profile"
          note="A copy that fits them is a lower quality."
          disabled={!!done}
        />
        <div aria-live="polite" className="flex flex-col gap-3">
          {done ? (
            <p role="status" className="m-0 text-[15px]">
              <span aria-hidden="true">✓ </span>
              Looking for a copy that fits for {done.asked} {done.asked === 1 ? 'file' : 'files'}. Activity
              shows each as it is grabbed.
            </p>
          ) : plan.isPending && !p ? (
            <p className="t-small m-0">Working out what this does…</p>
          ) : p ? (
            <p className="m-0 text-[15px] leading-normal text-text-2">{p.summary}</p>
          ) : null}
        </div>
        <InlineProblem error={plan.error ?? run.error} />
      </div>
    </Sheet>
  )
}
