import { useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { ApiError, type Schemas } from '@/api/client'
import { pathsQuery, useSavePaths } from '@/api/queries'
import { Button, HairlineGrid, Switch, TextField } from '@/components/primitives'
import { formatBytes } from '@/lib/format'
import { patternProblem, renderPattern, sampleFilm, sampleSeries } from '@/lib/naming'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'

export const pathsFormId = 'paths-form'

const kindLabel: Record<Schemas['RootFolderKind'], string> = { tv: 'Series', film: 'Films', music: 'Music' }

/** Step 5: root folders, naming patterns with live preview, file handling. */
export function PathsStep({ onSaved }: { onSaved: () => void }) {
  const { data, error, refetch, isLoading } = useQuery(pathsQuery)
  if (error) {
    return (
      <div className="p-8">
        <ErrorPanel error={error} onRetry={() => void refetch()} />
      </div>
    )
  }
  if (isLoading || !data) {
    return (
      <p role="status" className="m-0 p-8 font-mono text-xs text-text-2">
        ◐ Checking folders…
      </p>
    )
  }
  return <PathsForm initial={data} onSaved={onSaved} />
}

function PathsForm({ initial: data, onSaved }: { initial: Schemas['PathsSetup']; onSaved: () => void }) {
  const save = useSavePaths()
  const [roots, setRoots] = useState(() => data.roots.map((r) => ({ kind: r.kind, path: r.path })))
  const [media, setMedia] = useState<Schemas['MediaManagement']>(data.media)

  const err = save.error instanceof ApiError ? save.error : null
  const checks = save.data?.roots ?? data?.roots ?? []
  const missing = err?.problem.fields?.some(
    (f) => f.message.includes('doesn’t exist') || f.message.includes("doesn't exist"),
  )

  const submit = (e: FormEvent, createMissing = false) => {
    e.preventDefault()
    save.mutate({ roots, media, createMissing }, { onSuccess: onSaved })
  }

  const seriesProblem = patternProblem(media.seriesPattern)
  const filmProblem = patternProblem(media.filmPattern)

  return (
    <form
      id={pathsFormId}
      onSubmit={(e) => submit(e)}
      noValidate
      className="flex flex-col gap-7 p-4 wide:p-8"
    >
      <section aria-labelledby="root-h" className="flex flex-col gap-3.5">
        <h2 id="root-h" className="t-section m-0">
          Root folders{' '}
          <span className="t-small font-sans font-normal">
            {checks[0]?.totalBytes
              ? `${formatBytes(checks[0].freeBytes)} free of ${formatBytes(checks[0].totalBytes)}`
              : 'one per section'}
          </span>
        </h2>
        <HairlineGrid className="grid-cols-[repeat(auto-fit,minmax(240px,1fr))]">
          {roots.map((r, i) => {
            const check = checks.find((c) => c.path === r.path)
            const fieldErr = err?.field(`roots.${i}.path`)
            return (
              <div key={r.kind} className="flex flex-col gap-2 bg-panel px-[18px] py-4">
                <TextField
                  label={kindLabel[r.kind]}
                  mono
                  value={r.path}
                  spellCheck={false}
                  onChange={(e) =>
                    setRoots(roots.map((x, j) => (j === i ? { ...x, path: e.target.value } : x)))
                  }
                  error={fieldErr}
                />
                {!fieldErr && check ? (
                  check.writable ? (
                    <span className="font-mono text-xs font-semibold text-ok">✓ Writable</span>
                  ) : (
                    <span className="font-mono text-xs text-warn">
                      <span aria-hidden="true">▲ </span>
                      {check.problem}
                    </span>
                  )
                ) : null}
              </div>
            )
          })}
        </HairlineGrid>
        {missing ? (
          <div className="flex flex-wrap items-center gap-3 rounded-md border border-warn-edge bg-warn-wash p-3">
            <span className="flex-[1_1_280px] text-[13px] leading-normal">
              <span aria-hidden="true" className="font-mono font-semibold text-warn">
                ▲{' '}
              </span>
              Some folders don’t exist yet. StayArrwhile can create them, as long as the folder above each one
              exists.
            </span>
            <Button variant="secondary" size="sm" onClick={(e) => submit(e as unknown as FormEvent, true)}>
              Create missing folders
            </Button>
          </div>
        ) : null}
      </section>

      <section aria-labelledby="name-h" className="flex flex-col gap-3.5">
        <h2 id="name-h" className="t-section m-0">
          Naming
        </h2>
        {(
          [
            ['seriesPattern', 'Series pattern', sampleSeries, seriesProblem],
            ['filmPattern', 'Film pattern', sampleFilm, filmProblem],
          ] as const
        ).map(([key, label, sample, problem]) => (
          <div key={key} className="flex flex-col gap-2.5 rounded-md border border-line bg-panel px-5 py-4">
            <TextField
              label={label}
              mono
              spellCheck={false}
              value={media[key]}
              onChange={(e) => setMedia({ ...media, [key]: e.target.value })}
              error={err?.field(`media.${key}`) ?? (problem || undefined)}
            />
            <span className="flex flex-wrap items-baseline gap-x-3 gap-y-1 font-mono text-[13px] leading-relaxed">
              <span className="text-[11px] uppercase tracking-[0.12em] text-muted">Preview</span>
              <output className="break-all text-teal">{renderPattern(media[key], sample)}.mkv</output>
            </span>
          </div>
        ))}
      </section>

      <section aria-labelledby="file-h" className="flex flex-col gap-3.5">
        <h2 id="file-h" className="t-section m-0">
          File handling
        </h2>
        <HairlineGrid>
          <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2.5 bg-panel px-4 py-3">
            <span className="flex flex-[1_1_280px] flex-col gap-0.5">
              <span id="hl-t" className="text-[15px] font-bold">
                Hardlinks instead of copies
              </span>
              <span id="hl-h" className="text-[13px] leading-[1.4] text-text-2">
                {media.hardlinks
                  ? 'Imports are instant and take no extra space when downloads and /media share a disk. Torrents keep seeding.'
                  : 'Every import is copied. It takes longer, and a file uses its space twice while it seeds.'}
              </span>
            </span>
            <Switch
              checked={media.hardlinks}
              onCheckedChange={(v) => setMedia({ ...media, hardlinks: v })}
              labelledBy="hl-t"
              describedBy="hl-h"
            />
          </div>
          <div className="flex flex-wrap items-end gap-4 bg-panel px-4 py-3">
            <span className="flex flex-[1_1_280px] flex-col gap-0.5 self-center">
              <span className="text-[15px] font-bold">Recycle bin</span>
              <span className="text-[13px] leading-[1.4] text-text-2">
                Replaced and removed files wait here before they are gone for good.
              </span>
            </span>
            <div className="w-full max-w-[260px]">
              <TextField
                label="Folder"
                mono
                value={media.recycleBin}
                onChange={(e) => setMedia({ ...media, recycleBin: e.target.value })}
                error={err?.field('media.recycleBin')}
              />
            </div>
            <div className="w-28">
              <TextField
                label="Keep (days)"
                type="number"
                inputMode="numeric"
                min={0}
                max={365}
                mono
                value={String(media.recycleDays)}
                onChange={(e) => setMedia({ ...media, recycleDays: Number(e.target.value) || 0 })}
                error={err?.field('media.recycleDays')}
              />
            </div>
          </div>
        </HairlineGrid>
      </section>
      {err && !err.problem.fields?.length ? <InlineProblem error={err} /> : null}
      {save.isPending ? (
        <p role="status" className="m-0 font-mono text-xs text-teal">
          ◐ Saving and checking folders…
        </p>
      ) : null}
    </form>
  )
}
