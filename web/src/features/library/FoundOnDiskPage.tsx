import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { api, unwrap, urlBase } from '@/api/client'
import { imageUrl } from '@/api/films'
import {
  foundQuery,
  useAddFound,
  useIgnoreFound,
  useLookNow,
  type FoundAdded,
  type FoundItem,
  type FoundMonitor,
} from '@/api/found'
import { lookupArtistsQuery } from '@/api/music'
import { Button, FilmIcon, FolderIcon, MusicIcon, TvIcon, cx } from '@/components/primitives'
import { Page, PageHead, Pill, SelectBox, Section, Sheet, SwitchLine, TextBox } from '@/components/v2'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { formatBytes } from '@/lib/format'
import { AddAllBar } from './FoundAddAll'
import { artistFacts, foundFacts, foundLede, foundMonitorChoices, matchName, matchTone } from './foundWords'

const KINDS: Array<{ kind: FoundItem['kind']; title: string }> = [
  { kind: 'film', title: 'Films' },
  { kind: 'tv', title: 'Series' },
  { kind: 'music', title: 'Music' },
]

/**
 * Found on disk (v0.4.1, field notes item 97): the folders and loose video
 * files in a root folder that no title owns, each with a suggested match.
 * Add links the files where they are; nothing on disk changes unless the
 * owner asks for a loose file to go into a folder of its own.
 */
export function FoundOnDiskPage() {
  usePageTitle('Found on disk')
  const data = useQuery(foundQuery)
  const [added, setAdded] = useState<FoundAdded | null>(null)
  const look = useLookNow()
  if (data.error)
    return (
      <Page>
        <PageHead title="Found on disk" icon={<FolderIcon size={26} />} />
        <ErrorPanel error={data.error} onRetry={() => void data.refetch()} />
      </Page>
    )
  const list = data.data
  const items = list?.items ?? []
  const fresh = items.filter((i) => i.status === 'new')
  const ignored = items.filter((i) => i.status === 'ignored')
  return (
    <Page>
      <PageHead
        title="Found on disk"
        icon={<FolderIcon size={26} />}
        lede={list ? foundLede(list) : 'Reading your root folders…'}
        saves="Add links the files where they are. Nothing on disk changes unless you ask for a loose file to go into a folder of its own."
        actions={
          <Button
            variant="secondary"
            busy={look.isPending}
            disabled={list?.mode === 'off'}
            onClick={() => look.mutate()}
          >
            Look now
          </Button>
        }
      >
        <p className="t-small m-0">
          The disk scan looks every 12 hours (System · Schedules).{' '}
          <Link to="/settings/media" className="text-brass underline underline-offset-2">
            Off, Ask me or Automatic: Files and naming
          </Link>
        </p>
      </PageHead>
      <InlineProblem error={look.error} />
      <p role="status" className="t-small m-0 min-h-5">
        {look.data && !added ? `✓ ${look.data.message}` : null}
        {added ? (
          <>
            ✓ {added.summary}.{' '}
            <Link
              to={
                added.kind === 'film' ? '/films/$id' : added.kind === 'artist' ? '/music/$id' : '/series/$id'
              }
              params={{ id: String(added.id) }}
              className="text-brass underline underline-offset-2"
            >
              Open {added.title}
            </Link>
          </>
        ) : null}
      </p>
      {KINDS.map(({ kind, title }) => {
        const rows = fresh.filter((i) => i.kind === kind)
        if (rows.length === 0) return null
        return (
          <Section key={kind} title={title} note={rows.length === 1 ? '1 found' : `${rows.length} found`}>
            <AddAllBar kind={kind} rows={rows} running={list?.adding?.find((a) => a.kind === kind)} />
            <ul className="m-0 flex list-none flex-col gap-3 p-0">
              {rows.map((it) => (
                <li key={it.id}>
                  <FoundRow item={it} onAdded={setAdded} />
                </li>
              ))}
            </ul>
          </Section>
        )
      })}
      {ignored.length > 0 ? (
        <details className="rounded-card border border-line p-4">
          <summary className="cursor-pointer text-sm font-semibold">Ignored ({ignored.length})</summary>
          <ul className="m-0 mt-3 flex list-none flex-col gap-2 p-0">
            {ignored.map((it) => (
              <li key={it.id}>
                <IgnoredRow item={it} />
              </li>
            ))}
          </ul>
        </details>
      ) : null}
    </Page>
  )
}

function KindIcon({ kind }: { kind: FoundItem['kind'] }) {
  if (kind === 'music') return <MusicIcon size={28} />
  if (kind === 'tv') return <TvIcon size={28} />
  return <FilmIcon size={28} />
}

function Thumb({ item }: { item: FoundItem }) {
  const src = item.matchPoster ? imageUrl(urlBase(), 'w185', item.matchPoster) : undefined
  return (
    <span
      aria-hidden="true"
      className={cx(
        'flex flex-none items-center justify-center overflow-hidden rounded-card border border-line bg-panel text-text-2',
        item.kind === 'music' ? 'h-[72px] w-[72px]' : 'h-[96px] w-[64px]',
      )}
    >
      {src ? (
        <img src={src} alt="" className="h-full w-full object-cover" loading="lazy" />
      ) : (
        <KindIcon kind={item.kind} />
      )}
    </span>
  )
}

function FoundRow({ item, onAdded }: { item: FoundItem; onAdded: (a: FoundAdded) => void }) {
  const add = useAddFound()
  const ignore = useIgnoreFound()
  const [move, setMove] = useState(false)
  const [matching, setMatching] = useState(false)
  // Item 105: an artist folder is added by its name on MusicBrainz (or the
  // artist picked with Match to…), following the albums chosen here.
  const music = item.kind === 'music'
  const [monitor, setMonitor] = useState<FoundMonitor>('existing')
  const m = matchTone(item)
  const name = matchName(item)
  const extra = music ? { monitor } : { moveIntoFolder: move }
  return (
    <article
      aria-labelledby={`found-${item.id}`}
      className="flex min-w-0 flex-col gap-3 rounded-card border border-line bg-panel p-4 phone:flex-row"
    >
      <Thumb item={item} />
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <h3 id={`found-${item.id}`} className="m-0 text-base font-semibold [overflow-wrap:anywhere]">
          {item.name}
        </h3>
        <p className="m-0 font-mono text-xs text-text-2 [overflow-wrap:anywhere]">{item.path}</p>
        <p className="t-small m-0">{foundFacts(item, formatBytes)}</p>
        <div className="flex flex-wrap items-center gap-2">
          <Pill tone={m.tone}>{m.words}</Pill>
          {music ? (
            <span className="t-small">
              {/* An album folder's note says so (item 155). */}
              {item.note || 'The artist MusicBrainz has by this name; pick another with Match to…'}
            </span>
          ) : item.matchTmdbId ? (
            <span className="text-sm">
              {name}
              <span className="sr-only">, {item.confidence}% sure</span>
            </span>
          ) : (
            <span className="t-small">{item.note || 'Pick the title yourself with Match to…'}</span>
          )}
        </div>
        {item.loose && item.canAdd ? (
          <SwitchLine
            checked={move}
            onCheckedChange={setMove}
            title="Move it into a folder of its own"
            note="Named by your naming rules. Off: the file stays where it is."
          />
        ) : null}
        {music && item.canAdd ? (
          <SelectBox
            label="Follow"
            help="Which of the artist's albums StayArrwhile looks for. The files stay where they are."
            value={monitor}
            onChange={(e) => setMonitor(e.target.value as FoundMonitor)}
            options={foundMonitorChoices}
            className="max-w-[320px]"
          />
        ) : null}
        <div className="flex flex-wrap items-center gap-2.5">
          {item.canAdd ? (
            <Button
              variant="primary"
              disabled={!music && !item.matchTmdbId}
              busy={add.isPending}
              onClick={() => add.mutate({ id: item.id, ...extra }, { onSuccess: onAdded })}
            >
              {music ? (
                <>
                  Add <span className="sr-only">{item.name}</span>
                </>
              ) : item.matchTmdbId ? (
                `Add as ${name}`
              ) : (
                'Add'
              )}
            </Button>
          ) : null}
          {item.canAdd ? (
            <Button variant="secondary" onClick={() => setMatching(true)}>
              Match to…
            </Button>
          ) : null}
          <Button
            variant="quiet"
            busy={ignore.isPending}
            onClick={() => ignore.mutate({ id: item.id, ignore: true })}
          >
            Ignore
          </Button>
        </div>
        <InlineProblem error={add.error ?? ignore.error} />
      </div>
      {matching && music ? (
        <ArtistMatchSheet
          item={item}
          onClose={() => setMatching(false)}
          onPick={(mbid) =>
            add.mutate(
              { id: item.id, mbid, ...extra },
              {
                onSuccess: (a) => {
                  setMatching(false)
                  onAdded(a)
                },
              },
            )
          }
          busy={add.isPending}
          error={add.error}
        />
      ) : matching ? (
        <MatchSheet
          item={item}
          onClose={() => setMatching(false)}
          onPick={(tmdbId) =>
            add.mutate(
              { id: item.id, tmdbId, ...extra },
              {
                onSuccess: (a) => {
                  setMatching(false)
                  onAdded(a)
                },
              },
            )
          }
          busy={add.isPending}
          error={add.error}
        />
      ) : null}
    </article>
  )
}

interface Hit {
  tmdbId: number
  title: string
  year: number
  posterPath?: string
}

/** "Match to…": search TMDB and add it as the title picked. */
function MatchSheet({
  item,
  onClose,
  onPick,
  busy,
  error,
}: {
  item: FoundItem
  onClose: () => void
  onPick: (tmdbId: number) => void
  busy: boolean
  error: unknown
}) {
  const [term, setTerm] = useState(item.title || item.name)
  const [asked, setAsked] = useState(item.title || item.name)
  const series = item.kind === 'tv'
  const hits = useQuery({
    queryKey: ['found', 'match', item.kind, asked],
    enabled: asked.trim() !== '',
    queryFn: async (): Promise<Hit[]> =>
      series
        ? unwrap(api.GET('/series/lookup', { params: { query: { term: asked } } }))
        : unwrap(api.GET('/films/lookup', { params: { query: { term: asked } } })),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setAsked(term)
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()} title={`Match ${item.name}`} from="center" narrow>
      <form onSubmit={submit} className="flex flex-wrap items-end gap-2.5">
        <TextBox
          label={series ? 'Search TMDB for the series' : 'Search TMDB for the film'}
          value={term}
          onChange={(e) => setTerm(e.target.value)}
          className="min-w-[220px] flex-1"
        />
        <Button type="submit" variant="secondary">
          Search
        </Button>
      </form>
      <InlineProblem error={hits.error ?? error} />
      <ul className="m-0 mt-4 flex list-none flex-col gap-2 p-0" aria-busy={hits.isFetching}>
        {(hits.data ?? []).slice(0, 12).map((h) => (
          <li key={h.tmdbId} className="flex items-center gap-3 rounded-card border border-line p-2">
            <span
              aria-hidden="true"
              className="h-[60px] w-[40px] flex-none overflow-hidden rounded-chip bg-panel"
            >
              {h.posterPath ? (
                <img
                  src={imageUrl(urlBase(), 'w185', h.posterPath)}
                  alt=""
                  className="h-full w-full object-cover"
                />
              ) : null}
            </span>
            <span className="min-w-0 flex-1 text-sm font-semibold">
              {h.title}
              {h.year ? <span className="font-normal text-text-2"> ({h.year})</span> : null}
            </span>
            <Button variant="primary" size="sm" busy={busy} onClick={() => onPick(h.tmdbId)}>
              Add as this<span className="sr-only"> ({h.title})</span>
            </Button>
          </li>
        ))}
        {hits.data && hits.data.length === 0 ? (
          <li className="t-small">TMDB has nothing by that name.</li>
        ) : null}
      </ul>
    </Sheet>
  )
}

/**
 * "Match to…" for an artist folder (item 105): search MusicBrainz (once a
 * second, only when asked) and add it as the artist picked. An artist
 * already in the library can't be picked twice.
 */
function ArtistMatchSheet({
  item,
  onClose,
  onPick,
  busy,
  error,
}: {
  item: FoundItem
  onClose: () => void
  onPick: (mbid: string) => void
  busy: boolean
  error: unknown
}) {
  const [term, setTerm] = useState(item.title || item.name)
  const [asked, setAsked] = useState(item.title || item.name)
  const hits = useQuery(lookupArtistsQuery(asked))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setAsked(term)
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()} title={`Match ${item.name}`} from="center" narrow>
      <form onSubmit={submit} className="flex flex-wrap items-end gap-2.5">
        <TextBox
          label="Search MusicBrainz for the artist"
          value={term}
          onChange={(e) => setTerm(e.target.value)}
          className="min-w-[220px] flex-1"
        />
        <Button type="submit" variant="secondary">
          Search
        </Button>
      </form>
      <InlineProblem error={hits.error ?? error} />
      <ul className="m-0 mt-4 flex list-none flex-col gap-2 p-0" aria-busy={hits.isFetching}>
        {(hits.data ?? []).slice(0, 12).map((a) => {
          const facts = artistFacts(a)
          return (
            <li key={a.mbid} className="flex items-center gap-3 rounded-card border border-line p-2">
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="text-sm font-semibold">{a.name}</span>
                {facts ? <span className="t-small">{facts}</span> : null}
              </span>
              {a.artistId ? (
                <span className="t-small whitespace-nowrap">
                  <span aria-hidden="true">● </span>In the library
                </span>
              ) : (
                <Button variant="primary" size="sm" busy={busy} onClick={() => onPick(a.mbid)}>
                  Add as this <span className="sr-only">({a.name})</span>
                </Button>
              )}
            </li>
          )
        })}
        {hits.data && hits.data.length === 0 ? (
          <li className="t-small">MusicBrainz has no artist by that name.</li>
        ) : null}
      </ul>
    </Sheet>
  )
}

function IgnoredRow({ item }: { item: FoundItem }) {
  const ignore = useIgnoreFound()
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <span className="min-w-0 text-sm [overflow-wrap:anywhere]">
        {item.name} <span className="font-mono text-xs text-text-2">{item.path}</span>
      </span>
      <Button
        variant="secondary"
        size="sm"
        busy={ignore.isPending}
        onClick={() => ignore.mutate({ id: item.id, ignore: false })}
      >
        Bring back<span className="sr-only"> {item.name}</span>
      </Button>
      <InlineProblem error={ignore.error} />
    </div>
  )
}
