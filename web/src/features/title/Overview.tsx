import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { urlBase } from '@/api/client'
import { delaysQuery, imageUrl, type FilmDetail } from '@/api/films'
import type { SeriesDetail } from '@/api/series'
import { itemSubtitlesQuery } from '@/api/subtitles'
import type { FileCopy, TitleDetail } from '@/api/titles'
import { buttonClass, SegmentedProgress } from '@/components/primitives'
import {
  CastRow,
  CollectionBanner,
  CopyPanel,
  DetailsList,
  PersonCard,
  QuietGroup,
  Steps,
  type DetailItem,
  flightOfQueue,
} from '@/components/v2'
import { importFraction, importLine } from '@/features/activity/importWords'
import { DiscoverRow } from '@/features/discover/DiscoverRow'
import { FlightView } from '@/features/flight/Flight'
import { TitleTabLink } from '@/features/discover/TitleLink'
import { useClock } from '@/features/library/LibraryRows'
import { seasonPackLabel, seriesTypeLabel } from '@/features/series/seriesStatus'
import { useShell } from '@/features/shell/ShellContext'
import { subtitleSummary } from '@/features/subtitles/words'
import { formatBytes } from '@/lib/format'
import { FallbackLine } from './FallbackLine'
import { fallbackWords } from './fallbackWords'
import { copyChips, copyFacts, copySource, copyVerdict, isFullCopy, longDate, stamp } from './titleWords'

/** A section of a title's page: a sentence-case heading and what is under it. */
export function Section({
  title,
  aside,
  children,
  id,
}: {
  title: string
  /** After the heading: a short note or a link. */
  aside?: ReactNode
  children: ReactNode
  id?: string
}) {
  return (
    <section aria-labelledby={id} className="flex min-w-0 flex-col gap-3">
      <div className="flex min-h-7 flex-wrap items-baseline gap-x-3.5 gap-y-1">
        <h2 id={id} className="t-section m-0">
          {title}
        </h2>
        {aside ? <span className="t-small">{aside}</span> : null}
      </div>
      {children}
    </section>
  )
}

/**
 * "Your copy": what the film's file is. The household gets the watching
 * facts (the server leaves the rest out); owners and admins also get the
 * verdict against the profile, the score, where it came from, the file's
 * name and its folder.
 */
export function CopySection({
  copy,
  cutoff,
  profileScore,
  kind,
  itemId,
  admin,
}: {
  copy: FileCopy
  /** The quality the profile upgrades until. */
  cutoff?: string
  /** The custom-format score the profile upgrades until (0 or none: no dial). */
  profileScore?: number
  kind: 'film' | 'series'
  itemId: number
  admin: boolean
}) {
  const clock = useClock()
  const subs = useQuery(itemSubtitlesQuery(kind, itemId, admin && kind === 'film'))
  const wanted = [
    ...new Set(
      (subs.data?.files ?? [])
        .flatMap((f) => f.tracks)
        .filter((t) => t.wanted && t.state !== 'have' && !t.forced)
        .map((t) => t.langName || t.lang),
    ),
  ]
  const full = admin && isFullCopy(copy)
  const { verdict, note } = copyVerdict(copy, cutoff)
  const scoreOf = profileScore ?? 0
  const facts = copyFacts(copy, clock)
  // Without a score to reach there is no dial: the score is one more fact.
  if (full && scoreOf <= 0)
    facts.splice(Math.min(2, facts.length), 0, { label: 'Score', value: String(copy.score) })
  return (
    <Section title="Your copy" id="copy-h">
      <CopyPanel
        heading={copy.quality}
        verdict={full ? verdict : undefined}
        note={full ? note : undefined}
        score={full && scoreOf > 0 ? { value: copy.score, of: scoreOf } : undefined}
        chips={copyChips(copy, wanted)}
        facts={facts}
        source={copySource(copy)}
      />
    </Section>
  )
}

/**
 * Where a title stands when there is no copy of it: not out yet, asked for
 * (with the request's steps), being looked for, or at sea with its
 * progress. The same place on the page "Your copy" takes once it is here.
 */
export function StandingSection({ t, film, sheet }: { t: TitleDetail; film?: FilmDetail; sheet: boolean }) {
  const { admin } = useShell()
  const d = film?.download
  const importing = d?.status === 'importing' || d?.status === 'completed'
  let body: ReactNode = null
  // v0.3.3: a download in flight is the same Flight as on Home, the tray,
  // Activity and Requests (live: the queue's copy wins while it is open).
  const live = d ? flightOfQueue({ ...d, href: t.flight?.href ?? d.href }) : undefined
  const flight = live && live.state !== 'landed' ? live : t.flight
  if (flight) {
    body = (
      <>
        <FlightView flight={{ ...flight, title: t.title }} size="row" />
        {t.request ? <Steps step={Math.max(t.request.step, 3)} title={t.title} /> : null}
      </>
    )
  } else if (d && t.state === 'downloading') {
    const value = importing ? (importFraction(d) ?? 0) : d.progress
    body = (
      <>
        <p className="m-0 text-[15px] font-semibold" role="status">
          {importing
            ? importLine(d)
            : d.note
              ? d.note
              : `At sea: ${Math.round(d.progress * 100)}% of ${formatBytes(d.size)}`}
        </p>
        <SegmentedProgress value={value} segments={24} height={6} label={`${t.title} download`} />
        <p className="t-small m-0">
          {[d.quality, d.client, d.speedBps > 0 ? `${formatBytes(d.speedBps)}/s` : '']
            .filter(Boolean)
            .join(' · ')}
        </p>
      </>
    )
  } else if (t.state === 'downloading') {
    body = (
      <>
        <p className="m-0 text-[15px] font-semibold">At sea: {Math.round((t.progress || 0) * 100)}% done</p>
        <SegmentedProgress value={t.progress || 0} segments={24} height={6} label={`${t.title} download`} />
      </>
    )
  } else if (t.request) {
    body = (
      <>
        <Steps step={t.request.step} title={t.title} />
        <p className="m-0 text-sm text-text-2">{t.request.next}</p>
        {t.request.addedBy ? (
          <p className="t-small m-0">
            {t.request.addedBy} added this for {t.request.mine ? 'you' : t.request.user.name}.
          </p>
        ) : null}
      </>
    )
  } else if (t.state === 'coming') {
    body = (
      <p className="m-0 text-sm text-text-2">
        It is in the library and being looked for. It arrives here by itself when a release that fits is
        found.
      </p>
    )
  } else if (t.action === 'none' && t.note) {
    body = <p className="m-0 text-sm text-text-2">{t.note}</p>
  }
  const why =
    t.searchNote && t.state !== 'available' && t.state !== 'downloading' ? (
      <p className="m-0 text-sm text-text-2">
        <span className="text-warn">
          <span aria-hidden="true">▲ </span>Nothing grabbed yet: {t.searchNote}.
        </span>{' '}
        The search for wanted titles tries again on its schedule
        {admin && t.library ? (
          <>
            ; to take a weaker release now, use Override on the{' '}
            <TitleTabLink
              kind={t.kind}
              tmdbId={t.tmdbId}
              tab="releases"
              base={false}
              sheet={sheet}
              // A link inside a sentence is underlined: colour alone doesn't mark it.
              className="underline underline-offset-2"
            >
              Releases tab
            </TitleTabLink>
            .
          </>
        ) : (
          '.'
        )}
      </p>
    ) : null
  if (!body && !why) return null
  return (
    <Section title="Where it stands" id="standing-h">
      <div
        data-standing=""
        className="flex flex-col gap-3 rounded-card border border-line bg-panel p-4 phone:p-5"
      >
        {body}
        {why}
      </div>
    </Section>
  )
}

/**
 * Cast and crew: the director (or a series' creators) first, then the
 * cast, then the writers, in the order the server gives. A face opens that
 * person's page.
 */
export function CastSection({ t }: { t: TitleDetail }) {
  const base = urlBase()
  if (t.people.length === 0) {
    return (
      <Section title="Cast and crew" id="cast-h">
        <p className="t-small m-0">Cast and trailer aren't available right now.</p>
      </Section>
    )
  }
  return (
    <Section title="Cast and crew" id="cast-h">
      <CastRow
        people={t.people}
        personKey={(p) => p.id}
        render={(p, rail) => (
          <PersonCard
            name={p.name}
            role={p.role}
            image={imageUrl(base, 'w185', p.profilePath)}
            rail={rail}
            renderLink={(props, children) => (
              <Link to="/person/$id" params={{ id: String(p.id) }} {...props}>
                {children}
              </Link>
            )}
          />
        )}
      />
    </Section>
  )
}

const ext = { target: '_blank', rel: 'noopener noreferrer' } as const

function minutes(n: number): string {
  if (n % 1440 === 0) return n === 1440 ? 'a day' : `${n / 1440} days`
  if (n % 60 === 0) return n === 60 ? 'an hour' : `${n / 60} hours`
  return `${n} minutes`
}

/** "Usenet first, torrents after an hour". */
function delayWords(d: {
  preferredProtocol: string
  usenetDelayMin: number
  torrentDelayMin: number
}): string {
  const name = (p: string) => (p === 'usenet' ? 'Usenet' : 'Torrents')
  const other = d.preferredProtocol === 'usenet' ? 'torrent' : 'usenet'
  const wait = (p: string) => (p === 'usenet' ? d.usenetDelayMin : d.torrentDelayMin)
  const first = wait(d.preferredProtocol)
  const second = wait(other)
  return (
    `${name(d.preferredProtocol)} first${first > 0 ? ` (after ${minutes(first)})` : ''}, ` +
    `${name(other).toLowerCase()} ${second > 0 ? `after ${minutes(second)}` : 'at once'}`
  )
}

const availability: Record<string, string> = {
  announced: 'As soon as it is announced',
  inCinemas: 'Once it is in cinemas',
  released: 'Once it is out on digital or disc',
}

/**
 * Details: a list you can read, the title's facts first. How the app
 * handles it is a quieter group underneath, for owners and admins.
 */
export function DetailsSection({
  t,
  film,
  series,
  onEdit,
}: {
  t: TitleDetail
  film?: FilmDetail
  series?: SeriesDetail
  onEdit?: () => void
}) {
  const { admin, canSee } = useShell()
  const clock = useClock()
  const isSeries = t.kind === 'series'
  const lib = admin && (film ?? series)
  const { data: delays } = useQuery({ ...delaysQuery, enabled: !!lib })
  const { data: subs } = useQuery(itemSubtitlesQuery(t.kind, t.itemId, !!lib && t.itemId > 0))
  const delay = delays?.find((d) => d.tags.length === 0)
  const studio =
    t.network && t.studioId > 0 && canSee('discover') ? (
      isSeries ? (
        <Link to="/discover/network/$id" params={{ id: String(t.studioId) }} className="tap">
          {t.network}
        </Link>
      ) : (
        <Link to="/discover/studio/$id" params={{ id: String(t.studioId) }} className="tap">
          {t.network}
        </Link>
      )
    ) : (
      t.network
    )
  const facts: Array<DetailItem | false> = [
    !isSeries && { label: 'In cinemas', value: longDate(t.cinema) },
    !isSeries && { label: 'Digital', value: longDate(t.digital) },
    !isSeries && { label: 'On disc', value: longDate(t.physical) },
    isSeries && { label: 'First aired', value: longDate(t.date) },
    isSeries && { label: 'Last aired', value: longDate(t.lastAired) },
    isSeries && { label: 'Status', value: t.status },
    !!series?.airTime && {
      label: 'Airs',
      value: `${series.airTime}${series.timezone ? ` · ${series.timezone.replace(/_/g, ' ')}` : ''}`,
    },
    { label: isSeries ? 'Network' : 'Studio', value: studio },
    { label: 'Language', value: t.originalLanguage },
    {
      label: 'Links',
      value: (
        // Two links side by side, each a full target on a phone.
        <span className="flex flex-wrap gap-x-5">
          <a
            href={`https://www.themoviedb.org/${isSeries ? 'tv' : 'movie'}/${t.tmdbId}`}
            className="tap"
            {...ext}
          >
            TMDB <span aria-hidden="true">↗</span>
          </a>
          {t.imdbId ? (
            <a href={`https://www.imdb.com/title/${t.imdbId}/`} className="tap" {...ext}>
              IMDb <span aria-hidden="true">↗</span>
            </a>
          ) : null}
        </span>
      ),
    },
  ]
  const subtitles = subs ? subtitleSummary(subs.files, subs.assignment.profile?.name) : ''
  const handling: Array<DetailItem | false> = film
    ? [
        { label: 'Quality', value: `${film.profileName}, until ${film.cutoff}` },
        {
          label: 'Watching for',
          value: !film.monitored
            ? "Nothing: it isn't followed"
            : !film.file
              ? 'A first copy'
              : film.cutoffMet
                ? 'Upgrades: none needed'
                : `An upgrade, until ${film.cutoff}`,
        },
        !!film.fallback &&
          !!fallbackWords(film.fallback, !!film.file) && {
            label: 'Lower the bar',
            value: <FallbackLine kind="film" id={film.id} fallback={film.fallback} complete={!!film.file} />,
          },
        !!delay && { label: 'New releases', value: delayWords(delay) },
        { label: 'Looked for', value: availability[film.minimumAvailability] ?? film.minimumAvailability },
        !!film.wantedEdition && { label: 'Edition', value: film.wantedEdition },
        !!subtitles && { label: 'Subtitles', value: subtitles },
        !!film.path && { label: 'Folder', value: <FolderValue path={film.path} movingTo={film.movingTo} /> },
        { label: 'Last search', value: film.lastSearchAt ? stamp(film.lastSearchAt, clock) : 'Never' },
      ]
    : series
      ? [
          {
            label: 'Quality',
            value: `${series.profileName}${series.profileCutoff ? `, until ${series.profileCutoff}` : ''}`,
          },
          {
            label: 'Following',
            value: !series.monitored
              ? "Nothing: it isn't followed"
              : series.monitorNew === 'all'
                ? 'The seasons switched on, and new ones as they come'
                : 'The seasons switched on; new ones are not added',
          },
          !!series.fallback &&
            !!fallbackWords(series.fallback, false) && {
              label: 'Lower the bar',
              value: (
                <FallbackLine kind="series" id={series.id} fallback={series.fallback} complete={false} />
              ),
            },
          { label: 'Season packs', value: seasonPackLabel[series.seasonPack] },
          { label: 'Type', value: seriesTypeLabel[series.seriesType] },
          !!delay && { label: 'New releases', value: delayWords(delay) },
          !!subtitles && { label: 'Subtitles', value: subtitles },
          {
            label: 'On disk',
            value: `${formatBytes(series.sizeOnDisk)} in ${series.files} file${series.files === 1 ? '' : 's'}`,
          },
          {
            label: 'Folder',
            value: <FolderValue path={series.path} movingTo={series.movingTo} />,
          },
          { label: 'Last search', value: series.lastSearchAt ? stamp(series.lastSearchAt, clock) : 'Never' },
        ]
      : []
  return (
    <div className="flex min-w-0 flex-col gap-6">
      <Section title="Details" id="details-h">
        <DetailsList items={facts} />
      </Section>
      {lib ? (
        <QuietGroup
          title="How StayArrwhile handles it"
          action={
            onEdit ? (
              <button
                type="button"
                onClick={onEdit}
                aria-label={`Edit ${t.title}`}
                className={buttonClass('secondary', 'sm', 'rounded-control')}
              >
                Edit
              </button>
            ) : undefined
          }
        >
          <DetailsList items={handling} quiet />
        </QuietGroup>
      ) : null}
    </div>
  )
}

/** A film's collection, as a banner linking to its list. */
export function CollectionSection({ t }: { t: TitleDetail }) {
  const c = t.collection
  if (!c) return null
  return (
    <CollectionBanner
      name={c.name}
      here={c.here}
      total={c.total}
      renderLink={(props, children) => (
        <Link to="/collection/$id" params={{ id: String(c.id) }} {...props}>
          {children}
        </Link>
      )}
    />
  )
}

/** "More like this", for those who have Discover: the row loads when it comes near. */
export function MoreLikeThis({ t }: { t: TitleDetail }) {
  const { canSee } = useShell()
  if (!canSee('discover')) return null
  return <DiscoverRow id={`like-${t.kind}-${t.tmdbId}`} title="More like this" extra />
}

/** A title's folder, and where its files are going while a move runs (item 104). */
function FolderValue({ path, movingTo }: { path: string; movingTo?: string }) {
  return (
    <span className="flex flex-col gap-0.5">
      <span className="font-mono text-[13px] text-text [overflow-wrap:anywhere]">{path}</span>
      {movingTo ? (
        <span className="text-[13px]">
          <span aria-hidden="true">◐ </span>Moving to{' '}
          <span className="font-mono [overflow-wrap:anywhere]">{movingTo}</span>
        </span>
      ) : null}
    </span>
  )
}
