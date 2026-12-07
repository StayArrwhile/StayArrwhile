import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import {
  replaceSearchQuery,
  useReplaceGrab,
  type FileFit,
  type ReplaceInfo,
  type ReplaceTarget,
} from '@/api/fit'
import { qualitiesQuery } from '@/api/films'
import { Button } from '@/components/primitives'
import { Pill, Sheet, Skeleton, SwitchLine } from '@/components/v2'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { formatBytes } from '@/lib/format'
import { binWords, resWords, sizeChange } from './fitWords'

/**
 * "Replace with a copy that fits" (v0.4.5): searches every indexer for a
 * copy that fits the profile, over a file that doesn't, and shows the one it
 * would grab (its name, quality and size), how its size compares and where
 * the file it replaces goes. By default a copy stays at the file's own
 * resolution; "Allow one step down" searches again, and says how far first
 * (2160p to 1080p, as far as the profile goes, never further). A file of no
 * known resolution has no step down. Replace grabs it, saying which search
 * it was picked from; the file is replaced once the copy is in, as an
 * upgrade is. Cancel has the focus.
 */
export function ReplaceDialog({
  target,
  name,
  file,
  onClose,
}: {
  target: ReplaceTarget
  /** "Northlight (2024)", "Undertow S01E03". */
  name: string
  file: { quality: string; size: number; fit?: FileFit | null }
  onClose: () => void
}) {
  const [lower, setLower] = useState(false)
  // One search at a time, as the switch stands: every answer says how far
  // one step down goes, and the last answer stands in while the next search
  // runs, so the switch stays put. What is shown (and grabbed from) is the
  // current search's answer only.
  const search = useQuery({ ...replaceSearchQuery(target, lower, true), placeholderData: keepPreviousData })
  const shown = search.isPlaceholderData ? undefined : search.data
  const searching = search.isPending || search.isPlaceholderData
  const grab = useReplaceGrab(target)
  const cancel = useRef<HTMLButtonElement>(null)
  // How far one step down goes, and the file's resolution, are the same in
  // every answer: kept from the last good one, so a search that fails
  // leaves the switch, and what it says, where they were.
  const [known, setKnown] = useState<ReplaceInfo>()
  const answer = search.data?.replace
  if (answer && answer !== known) setKnown(answer)
  const last = answer ?? known
  // This file's own resolution, from its quality: what "lower" is measured
  // against (the server's, when the quality isn't listed).
  const { data: qualities } = useQuery(qualitiesQuery)
  const fileRes = qualities?.find((q) => q.name === file.quality)?.resolution ?? last?.resolution ?? 0
  const lowerTo = last?.lowerTo ?? 0
  // Only a release the search took as a copy that fits (never an ordinary
  // upgrade it would also recommend): the grab refuses anything else.
  const pick = shown?.decisions.find((d) => d.recommended && d.rejections.length === 0 && d.replace)
  const again = () => {
    grab.reset()
    void search.refetch()
  }
  const closest = shown?.decisions[0]?.rejections[0]?.message
  const info = shown?.replace
  const lowerCopy = pick && fileRes > 0 && pick.quality.resolution < fileRes
  return (
    <Sheet
      open
      onOpenChange={(o) => !o && onClose()}
      title="Replace with a copy that fits"
      from="center"
      narrow
      initialFocus={cancel}
      footer={
        <div className="flex flex-wrap justify-end gap-2.5">
          <Button ref={cancel} variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button
            variant="primary"
            disabled={!pick}
            busy={grab.isPending}
            onClick={() =>
              pick &&
              shown &&
              grab.mutate(
                { guid: pick.candidate.guid, indexerId: pick.candidate.indexerId, lower: shown.lower },
                { onSuccess: onClose },
              )
            }
          >
            {searching
              ? 'Searching…'
              : pick
                ? `Replace with this ${lowerCopy ? 'lower-quality ' : ''}copy`
                : 'Nothing to grab'}
          </Button>
        </div>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="m-0 text-[15px] leading-normal">
          <strong>{name}</strong>: your {file.quality} file, {formatBytes(file.size)}.
          {file.fit?.reasons.length ? (
            <span className="text-text-2">
              {' '}
              It doesn't fit: {file.fit.reasons.map((r) => r.text).join('; ')}.
            </span>
          ) : null}
        </p>
        {lowerTo > 0 ? (
          <SwitchLine
            checked={lower}
            onCheckedChange={setLower}
            title={`Allow one step down, to ${resWords(lowerTo)}`}
            note={
              lower
                ? `On: a copy may be ${resWords(lowerTo)} instead of ${resWords(fileRes)}, never lower.`
                : `Off: only copies at your file's own resolution (${resWords(fileRes)}).`
            }
          />
        ) : last && fileRes === 0 ? (
          <p className="t-small m-0">
            Your file's resolution isn't known, so a copy at any resolution that fits may be offered: check
            its quality below before you replace.
          </p>
        ) : null}
        <div aria-live="polite" className="flex flex-col gap-3">
          {searching ? (
            <>
              <p className="t-small m-0">Searching every indexer for a copy that fits…</p>
              <Skeleton shape="text" />
            </>
          ) : search.isError ? (
            <InlineProblem error={search.error} />
          ) : pick ? (
            <>
              <h3 className="m-0 text-base font-semibold">It would grab</h3>
              <p className="m-0 break-all font-mono text-sm">{pick.candidate.title}</p>
              <p className="m-0 text-sm text-text-2">
                {[pick.quality.name, formatBytes(pick.candidate.size), pick.candidate.indexer]
                  .filter(Boolean)
                  .join(' · ')}
                {sizeChange(pick.candidate.size, file.size)
                  ? ` · ${sizeChange(pick.candidate.size, file.size)} than your file`
                  : ''}
              </p>
              {lowerCopy ? (
                <p className="m-0">
                  <Pill tone="warn">
                    A lower quality: {resWords(pick.quality.resolution)} instead of {resWords(fileRes)}
                  </Pill>
                </p>
              ) : null}
              <p className="t-small m-0">{binWords(info)}</p>
            </>
          ) : (
            <p className="m-0 text-sm">
              <span className="text-warn">
                <span aria-hidden="true">▲ </span>Nothing that fits was found.
              </span>
              {closest ? <span className="text-text-2"> The closest: {closest}.</span> : null}
              {!lower && lowerTo > 0 ? (
                <span className="text-text-2">
                  {' '}
                  Allowing one step down, to {resWords(lowerTo)}, may find one.
                </span>
              ) : (
                <span className="text-text-2">
                  {' '}
                  You can keep this file as it is (Keep this file), or move the title to a profile it fits.
                </span>
              )}
            </p>
          )}
        </div>
        {grab.error ? (
          <div className="flex flex-col gap-2">
            <InlineProblem error={grab.error} />
            <div>
              <Button variant="secondary" size="sm" onClick={again}>
                Search again
              </Button>
            </div>
          </div>
        ) : null}
      </div>
    </Sheet>
  )
}
