import { useState } from 'react'
import type { FilmDetail } from '@/api/films'
import { useKeepMisfit } from '@/api/fit'
import type { Episode, SeriesDetail } from '@/api/series'
import { Button, StatusText } from '@/components/primitives'
import { useClock } from '@/features/library/LibraryRows'
import { ReplaceManyDialog } from '@/features/library/ReplaceMany'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { fitHeading, fitStanding, replacedLine } from './fitWords'
import { Section } from './Overview'
import { ReplaceDialog } from './ReplaceDialog'

/**
 * A film's file that doesn't fit its profile (v0.4.5), on its page: why, in
 * words, what has been done about it, and the two ways on: Replace with a
 * copy that fits (the dialog) and Keep this file. A file that came in by a
 * replace says when, and from what. Owners and admins only.
 */
export function FilmFitSection({ film, name }: { film: FilmDetail; name: string }) {
  const clock = useClock()
  const keep = useKeepMisfit()
  const [open, setOpen] = useState(false)
  const file = film.file
  if (!file) return null
  const fit = file.fit
  if (!fit) {
    return file.replaced ? (
      <p className="m-0 text-sm text-text-2">
        <StatusText tone="ok">Fits {film.profileName}</StatusText> · {replacedLine(file.replaced, clock)}
      </p>
    ) : null
  }
  const standing = fitStanding(fit, clock)
  return (
    <Section title="Doesn't fit its profile" id="fit-h">
      <div className="flex flex-col gap-3 rounded-card border border-line bg-panel p-4 phone:p-5">
        <StatusText tone="warn">{fitHeading(film.profileName)}</StatusText>
        <ul className="m-0 flex list-none flex-col gap-1 p-0 text-[15px]">
          {fit.reasons.map((r) => (
            <li key={r.text}>{r.text}</li>
          ))}
        </ul>
        {standing ? <p className="t-small m-0">{standing}</p> : null}
        {file.replaced ? <p className="t-small m-0">{replacedLine(file.replaced, clock)}</p> : null}
        <div className="flex flex-wrap gap-2.5">
          <Button variant="secondary" onClick={() => setOpen(true)}>
            Replace with a copy that fits…
          </Button>
          <Button
            variant="quiet"
            busy={keep.isPending}
            onClick={() => keep.mutate({ kind: 'film', id: film.id, kept: !fit.kept })}
          >
            {fit.kept ? 'Stop keeping it' : 'Keep this file'}
          </Button>
        </div>
        <InlineProblem error={keep.error} />
      </div>
      {open ? (
        <ReplaceDialog
          target={{ kind: 'film', id: film.id }}
          name={name}
          file={{ quality: file.quality, size: file.size, fit }}
          onClose={() => setOpen(false)}
        />
      ) : null}
    </Section>
  )
}

/**
 * A series' episode files that don't fit its profile: how many, and
 * Replace them (the plan first, then a copy that fits for each, a few
 * downloading at a time). Each episode's row says why, with its own
 * Replace and Keep this file.
 */
export function SeriesFitSection({ series }: { series: SeriesDetail }) {
  const [open, setOpen] = useState(false)
  const n = series.misfitEpisodes
  if (!n) return null
  return (
    <div className="flex flex-col gap-2.5 rounded-card border border-line bg-panel p-4 phone:p-5">
      <StatusText tone="warn">
        {n} {n === 1 ? "episode doesn't" : "episodes don't"} fit {series.profileName}
      </StatusText>
      <p className="t-small m-0">Their rows below say why, each with its own Replace and Keep this file.</p>
      <div className="flex flex-wrap gap-2.5">
        <Button variant="secondary" onClick={() => setOpen(true)}>
          Replace {n === 1 ? 'it' : `the ${n}`}…
        </Button>
      </div>
      {open ? (
        <ReplaceManyDialog target={{ kind: 'series', ids: [series.id] }} onClose={() => setOpen(false)} />
      ) : null}
    </div>
  )
}

/**
 * An episode's file that doesn't fit, in its open row: why, what has been
 * done, Replace with a copy that fits (the dialog) and Keep this file; or,
 * for a file that came in by a replace, when and from what.
 */
export function EpisodeFit({ e, series }: { e: Episode; series: string }) {
  const clock = useClock()
  const keep = useKeepMisfit()
  const [open, setOpen] = useState(false)
  const file = e.file
  if (!file || (!file.fit && !file.replaced)) return null
  const fit = file.fit
  if (!fit) return <p className="t-small m-0">{file.replaced ? replacedLine(file.replaced, clock) : ''}</p>
  const standing = fitStanding(fit, clock)
  return (
    <div className="flex flex-col gap-2">
      <StatusText tone="warn">Doesn't fit the series' profile</StatusText>
      <ul className="m-0 flex list-none flex-col gap-1 p-0 text-sm">
        {fit.reasons.map((r) => (
          <li key={r.text}>{r.text}</li>
        ))}
      </ul>
      {standing ? <p className="t-small m-0">{standing}</p> : null}
      <div className="flex flex-wrap gap-2.5">
        <Button variant="secondary" size="sm" onClick={() => setOpen(true)}>
          Replace with a copy that fits…
        </Button>
        <Button
          variant="quiet"
          size="sm"
          busy={keep.isPending}
          onClick={() => keep.mutate({ kind: 'series', id: e.seriesId, episodeIds: [e.id], kept: !fit.kept })}
        >
          {fit.kept ? 'Stop keeping it' : 'Keep this file'}
        </Button>
      </div>
      <InlineProblem error={keep.error} />
      {open ? (
        <ReplaceDialog
          target={{ kind: 'series', id: e.seriesId, episodeId: e.id }}
          name={`${series} ${e.label}`}
          file={{ quality: file.quality, size: file.size, fit }}
          onClose={() => setOpen(false)}
        />
      ) : null}
    </div>
  )
}
