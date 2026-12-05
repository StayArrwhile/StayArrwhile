import { useQuery } from '@tanstack/react-query'
import { Dialog } from 'radix-ui'
import { useState } from 'react'
import {
  candidatesQuery,
  itemSubtitlesQuery,
  trackLabel,
  trackStatus,
  useDownloadSubtitle,
  useResolveSubtitle,
  useSearchSubtitles,
  type SubtitleFileState,
  type SubtitleTrack,
} from '@/api/subtitles'
import { Button } from '@/components/primitives'
import { Pill, DividedGrid } from '@/components/v2'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { profileWords } from './words'
import { useReturnFocus } from '@/lib/useReturnFocus'

const sourceWord: Record<string, string> = {
  embedded: 'inside the file',
  sidecar: 'file on disk',
  download: 'downloaded',
}

/**
 * The Film page's subtitles: each wanted language with its state (● have,
 * ○ wanted, ▲ failed), anything else the file has, a search now, and a
 * manual choice of subtitle.
 */
export function SubtitlesPanel({ kind, id }: { kind: 'film' | 'series'; id: number }) {
  const q = useQuery(itemSubtitlesQuery(kind, id))
  const search = useSearchSubtitles()
  const [choose, setChoose] = useState<{ file: SubtitleFileState; track: SubtitleTrack } | null>(null)
  const files = q.data?.files ?? []
  return (
    <section aria-labelledby="subs-h" className="flex flex-col gap-3">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="flex flex-col gap-1.5">
          <h2 id="subs-h" className="t-section m-0">
            Subtitles
          </h2>
          <span className="t-small">
            {q.data ? `Profile: ${profileWords(q.data.assignment)}` : 'Loading…'}
            {q.data?.assignment.profile
              ? ` · ${q.data.assignment.profile.languages.join(', ')} · minimum score ${q.data.assignment.profile.minScore}`
              : ''}
          </span>
        </div>
        {files.length > 0 && q.data?.assignment.profile ? (
          <Button
            variant="secondary"
            busy={search.isPending}
            onClick={() => search.mutate({ kind, id })}
            aria-label={search.isSuccess ? 'Subtitle search queued' : 'Search subtitles now'}
          >
            {search.isSuccess ? '✓ Search queued' : 'Search subtitles now'}
          </Button>
        ) : null}
      </div>
      <InlineProblem error={search.error ?? q.error} />
      {q.isPending ? (
        <p role="status" className="t-small m-0">
          Loading subtitles…
        </p>
      ) : files.length === 0 ? (
        <p className="m-0 rounded-card border border-dashed border-line-strong p-4 text-sm text-text-2">
          No file on disk yet. Subtitles are searched for as soon as one is imported.
        </p>
      ) : (
        files.map((f) => (
          <div
            key={f.mediaFileId}
            // A series has a file per episode: each is a group named by its file.
            role={files.length > 1 ? 'group' : undefined}
            aria-label={files.length > 1 ? f.label : undefined}
            className="overflow-hidden rounded-card border border-line bg-panel"
          >
            {files.length > 1 ? (
              <p className="m-0 break-all border-b border-line px-4 py-2 font-mono text-xs text-text-2">
                {f.label}
              </p>
            ) : null}
            {f.probeError ? (
              <p className="m-0 border-b border-line px-4 py-2 text-[13px] text-warn">
                <span aria-hidden="true">▲ </span>ffprobe couldn&apos;t read this file, so subtitles inside it
                can&apos;t be seen: {f.probeError}
              </p>
            ) : null}
            {f.tracks.length === 0 ? (
              <p className="m-0 px-4 py-3 text-sm text-text-2">No subtitles wanted, and none on disk.</p>
            ) : (
              <ul className="m-0 list-none p-0">
                {f.tracks.map((t, i) => {
                  const st = trackStatus(t)
                  return (
                    <li
                      key={`${t.id}-${t.lang}-${t.forced}-${i}`}
                      className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-line px-4 py-3 last:border-b-0 md:grid md:grid-cols-[96px_minmax(140px,200px)_minmax(0,1fr)_auto]"
                    >
                      <Pill tone={st.tone} symbol={st.symbol} className="justify-self-start capitalize">
                        {st.word}
                      </Pill>
                      <span className="min-w-[140px] font-semibold">
                        {t.langName}
                        {t.forced ? ' · forced' : ''}
                        {t.hi ? ' · hearing-impaired' : ''}
                        <span className="block text-xs font-normal text-text-2">
                          {trackLabel(t)}
                          {t.source ? ` · ${sourceWord[t.source] ?? t.source}` : ''}
                          {t.wanted ? '' : ' · not in the profile'}
                        </span>
                      </span>
                      <span className="min-w-0 flex-1 text-[13px] leading-snug text-text-2 [overflow-wrap:anywhere]">
                        {t.detail}
                      </span>
                      <TrackActions track={t} onChoose={() => setChoose({ file: f, track: t })} />
                    </li>
                  )
                })}
              </ul>
            )}
          </div>
        ))
      )}
      {choose ? (
        <ChooseSubtitle file={choose.file} track={choose.track} onClose={() => setChoose(null)} />
      ) : null}
    </section>
  )
}

function TrackActions({ track: t, onChoose }: { track: SubtitleTrack; onChoose: () => void }) {
  const resolve = useResolveSubtitle()
  const lang = `${t.langName}${t.forced ? ' forced' : ''}`
  return (
    <span className="flex flex-wrap gap-2">
      {t.state === 'failed' ? (
        <Button
          size="sm"
          variant="primary"
          busy={resolve.isPending}
          onClick={() => resolve.mutate({ id: t.id, action: 'retry_sync' })}
          aria-label={`Try the sync again: ${lang}`}
        >
          Try the sync again
        </Button>
      ) : null}
      {t.source !== 'embedded' && !t.forced ? (
        <Button size="sm" variant="secondary" onClick={onChoose} aria-label={`Choose a subtitle: ${lang}`}>
          Choose a subtitle
        </Button>
      ) : null}
      <InlineProblem error={resolve.error} />
    </span>
  )
}

/** The manual choice: every candidate, scored, with what matched. */
function ChooseSubtitle({
  file,
  track,
  onClose,
}: {
  file: SubtitleFileState
  track: SubtitleTrack
  onClose: () => void
}) {
  const returnFocus = useReturnFocus()
  const q = useQuery(candidatesQuery(file.mediaFileId, track.lang, true))
  const dl = useDownloadSubtitle()
  return (
    <Dialog.Root open onOpenChange={(o) => !o && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content
          onCloseAutoFocus={returnFocus}
          className="fixed left-1/2 top-[max(8vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[84vh] w-[min(760px,94vw)] -translate-x-1/2 flex-col gap-3 overflow-y-auto rounded-md border border-line-strong bg-panel p-6 outline-none"
        >
          <Dialog.Title className="type-display m-0 text-xl">Choose a {track.langName} subtitle</Dialog.Title>
          <Dialog.Description className="m-0 break-all font-mono text-xs text-text-2">
            {file.label}
            {q.data
              ? ` · minimum score ${q.data.minScore} · hash > release group > source/resolution > title`
              : ''}
          </Dialog.Description>
          {q.isPending ? (
            <p role="status" className="m-0 font-mono text-xs text-text-2">
              Asking the providers…
            </p>
          ) : q.error ? (
            <InlineProblem error={q.error} />
          ) : q.data && q.data.candidates.length === 0 ? (
            <p className="m-0 text-sm text-text-2">No {track.langName} subtitle found for this file yet.</p>
          ) : (
            <DividedGrid as="ul" rounded="md">
              {q.data?.candidates.map((c) => {
                const below = c.score < (q.data?.minScore ?? 0)
                return (
                  <li
                    key={`${c.provider}-${c.id}`}
                    className="flex flex-wrap items-center gap-3 bg-panel px-4 py-3"
                  >
                    <span
                      className={`w-12 text-right font-mono text-lg font-semibold ${below ? 'text-warn' : 'text-teal'}`}
                    >
                      {c.score}
                    </span>
                    <span className="flex min-w-0 flex-1 flex-col gap-1">
                      <span className="break-all font-mono text-[13px]">{c.release || c.fileName}</span>
                      <span className="text-xs text-text-2">
                        {c.matched.length ? c.matched.join(' · ') : 'nothing matched this file'}
                        {c.hi ? ' · hearing-impaired' : ''}
                        {c.machineTranslated ? ' · machine-translated' : ''}
                        {` · ${c.downloads} downloads`}
                        {below ? ' · ▲ below the minimum' : ''}
                      </span>
                    </span>
                    <Button
                      size="sm"
                      variant={c === q.data?.candidates[0] ? 'primary' : 'secondary'}
                      busy={dl.isPending && dl.variables?.candidate.id === c.id}
                      onClick={() =>
                        dl.mutate({ mediaFileId: file.mediaFileId, candidate: c }, { onSuccess: onClose })
                      }
                      aria-label={`Download ${c.release || c.fileName}`}
                    >
                      Download
                    </Button>
                  </li>
                )
              })}
            </DividedGrid>
          )}
          <InlineProblem error={dl.error} />
          <Dialog.Close asChild>
            <Button variant="secondary" className="self-end">
              Close
            </Button>
          </Dialog.Close>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
