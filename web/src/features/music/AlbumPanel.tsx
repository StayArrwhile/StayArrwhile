import { Link } from '@tanstack/react-router'
import type { Schemas } from '@/api/client'
import { trackLength, useSearchAlbum, useUpdateAlbum, type AlbumDetail, type ArtistDetail } from '@/api/music'
import { Button, buttonClass, cx, SegmentedProgress } from '@/components/primitives'
import { DetailsList, flightOfQueue, Pill, QuietGroup, SelectBox, SwitchLine } from '@/components/v2'
import { FlightView } from '@/features/flight/Flight'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { useShell } from '@/features/shell/ShellContext'
import { FallbackLine } from '@/features/title/FallbackLine'
import { fallbackWords } from '@/features/title/fallbackWords'
import { formatBytes } from '@/lib/format'
import { albumFacts, albumSentence, albumStanding, followNote, trackStanding } from './artistWords'

type QueueItem = Schemas['QueueItem']

/**
 * The chosen album (v0.3.3, on the title-page skeleton): its name and a
 * line of facts; where it stands (its flight while it is at sea) with the
 * owner's two searches; its tracks as rows; and beside them from 1120 px
 * its details and, for owners and admins, how StayArrwhile handles it.
 */
export function AlbumPanel({
  album,
  artist,
  admin,
  flight,
  onManual,
}: {
  album: AlbumDetail
  artist: Pick<ArtistDetail, 'id' | 'monitored'>
  admin: boolean
  /** Its download in the live queue (owners and admins), whose progress arrives over SSE. */
  flight?: QueueItem
  /** Opens the Releases tab with this album's search running. */
  onManual: () => void
}) {
  const { now } = useShell()
  const update = useUpdateAlbum(artist.id)
  const searchNow = useSearchAlbum()
  const standing = albumStanding(album, now, admin)
  const live = flight ? flightOfQueue(flight) : undefined
  const editions = admin && album.releases.length > 1
  const facts = albumFacts(album, { owner: admin, edition: !editions })
  return (
    <section aria-label="Selected album" className="flex min-w-0 flex-col gap-6">
      <div className="flex min-w-0 flex-col gap-1">
        <h2 className="t-section m-0 [overflow-wrap:anywhere]">{album.title}</h2>
        <p className="t-small m-0">{album.meta}</p>
      </div>
      <div className="grid min-w-0 grid-cols-1 gap-x-14 gap-y-8 bar:grid-cols-[minmax(0,1fr)_348px]">
        <div className="flex min-w-0 flex-col gap-6">
          <div className="flex min-w-0 flex-col gap-3">
            {live ? (
              <FlightView flight={{ ...live, title: album.title }} size="row" />
            ) : (
              <Pill tone={standing.tone} live={album.state === 'downloading'} className="self-start">
                {standing.text}
              </Pill>
            )}
            {admin ? <p className="t-body m-0 max-w-[62ch] text-text-2">{albumSentence(album)}</p> : null}
            {admin ? (
              <div className="flex flex-wrap gap-2.5">
                {album.primaryAction === 'activity' ? (
                  <Link to="/activity" className={buttonClass('primary', 'md', 'rounded-control')}>
                    {album.primary}
                  </Link>
                ) : (
                  <Button
                    // Nothing to find for an album that is here: the search is quiet.
                    variant={album.state === 'ondisk' ? 'secondary' : 'primary'}
                    busy={searchNow.isPending}
                    onClick={() => searchNow.mutate(album.id)}
                    className="rounded-control"
                  >
                    {searchNow.isSuccess ? '● Search queued' : album.primary}
                  </Button>
                )}
                <Button variant="secondary" onClick={onManual} className="rounded-control">
                  Manual search
                </Button>
              </div>
            ) : null}
            <InlineProblem error={searchNow.error} />
          </div>
          <Tracks album={album} />
        </div>

        <div className="flex min-w-0 flex-col gap-6">
          {facts.length > 0 ? (
            <section aria-labelledby="album-facts-h" className="flex min-w-0 flex-col gap-1">
              <h3 id="album-facts-h" className="t-section m-0">
                Details
              </h3>
              <DetailsList
                items={facts.map((f) => ({
                  label: f.label,
                  value: f.mono ? <span className="font-mono text-[13px]">{f.value}</span> : f.value,
                }))}
              />
            </section>
          ) : null}
          {admin ? (
            <QuietGroup title="How StayArrwhile handles it">
              <SwitchLine
                checked={album.monitored}
                onCheckedChange={(on) => update.mutate({ id: album.id, monitored: on })}
                title="Follow this album"
                note={followNote(album, artist.monitored)}
              />
              {editions ? (
                <SelectBox
                  label="Edition"
                  className="pt-2"
                  help={
                    album.releaseLocked
                      ? 'You picked this edition; imports keep it.'
                      : 'Chosen by StayArrwhile; pick one to keep it.'
                  }
                  value={String(album.releases.find((r) => r.selected)?.id ?? '')}
                  onChange={(e) => update.mutate({ id: album.id, releaseId: Number(e.target.value) })}
                  options={album.releases.map((r) => ({ value: String(r.id), label: r.label }))}
                />
              ) : null}
              {album.fallback && fallbackWords(album.fallback, album.trackFiles > 0) ? (
                <DetailsList
                  quiet
                  items={[
                    {
                      label: 'Lower the bar',
                      value: (
                        <FallbackLine
                          kind="album"
                          id={album.id}
                          fallback={album.fallback}
                          complete={album.trackFiles > 0}
                        />
                      ),
                    },
                  ]}
                />
              ) : null}
              <InlineProblem error={update.error} />
            </QuietGroup>
          ) : null}
        </div>
      </div>
    </section>
  )
}

const th = 'border-b border-line px-3.5 py-2.5 font-semibold'
const td = 'border-b border-row-rule px-3.5 py-2.5'

/**
 * The album's tracks as rows: number, title, length, format, size and
 * where each stands. Below 640 px the format, size and status go under the
 * title, so nothing scrolls sideways.
 */
function Tracks({ album }: { album: AlbumDetail }) {
  const n = album.tracks
  const discs = album.releases.length > 0 && album.trackRows.some((x) => x.disc > 1)
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <div className="flex flex-col gap-2">
        <span className="t-small">
          {n > 0 ? `${album.trackFiles} of ${n} ${n === 1 ? 'track' : 'tracks'} here` : 'No track list yet'}
        </span>
        <SegmentedProgress
          value={n > 0 ? album.trackFiles / n : 0}
          segments={Math.min(Math.max(n, 8), 24)}
          height={6}
          tone={album.state === 'cutoff' ? 'warn' : 'progress'}
          label="Tracks on disk"
          valueText={`${album.trackFiles} of ${n} tracks on disk`}
        />
      </div>
      <div
        className="relative overflow-x-auto rounded-card border border-line"
        tabIndex={0}
        role="region"
        aria-label={`${album.title} tracks`}
      >
        <table className="w-full border-collapse text-[14.5px] phone:min-w-[560px] [&_tbody_tr:last-child_td]:border-b-0">
          <thead>
            <tr className="text-left text-xs text-text-2">
              <th scope="col" className={cx(th, 'w-12')}>
                No.
              </th>
              <th scope="col" className={th}>
                Track
              </th>
              <th scope="col" className={cx(th, 'text-right')}>
                Length
              </th>
              <th scope="col" className={cx(th, 'max-phone:hidden')}>
                Format
              </th>
              <th scope="col" className={cx(th, 'text-right max-phone:hidden')}>
                Size
              </th>
              <th scope="col" className={cx(th, 'max-phone:hidden')}>
                Status
              </th>
            </tr>
          </thead>
          <tbody>
            {album.trackRows.length === 0 ? (
              <tr>
                <td colSpan={6} className="t-small px-3.5 py-6">
                  {album.state === 'unreleased'
                    ? 'MusicBrainz has no track list for this album yet.'
                    : 'The track list is on its way from MusicBrainz.'}
                </td>
              </tr>
            ) : (
              album.trackRows.map((t) => {
                const st = trackStanding(t)
                // Every track wanted (or all not out yet): the album's pill says it,
                // so each row shows a dash rather than eight of the same (v0.3.3).
                const quiet =
                  t.state !== 'ondisk' && album.trackRows.every((x) => x.state === album.trackRows[0]!.state)
                const line = [t.format !== '—' ? t.format : '', t.size > 0 ? formatBytes(t.size) : '']
                  .filter(Boolean)
                  .join(' · ')
                return (
                  <tr key={t.id}>
                    <td className={cx(td, 'h-12 tabular-nums text-text-2')}>
                      {discs ? `${t.disc}-` : ''}
                      {String(t.number).padStart(2, '0')}
                    </td>
                    <td className={td}>
                      <span className="block font-semibold leading-snug [overflow-wrap:anywhere]">
                        {t.title}
                      </span>
                      <span className="mt-1.5 flex flex-wrap items-center gap-x-2.5 gap-y-1 phone:hidden">
                        {quiet ? null : <Pill tone={st.tone}>{st.text}</Pill>}
                        {line ? <span className="t-small">{line}</span> : null}
                      </span>
                    </td>
                    <td className={cx(td, 'text-right tabular-nums')}>
                      {t.durationMs > 0 ? trackLength(t.durationMs) : '—'}
                    </td>
                    <td className={cx(td, 'whitespace-nowrap max-phone:hidden')}>{t.format}</td>
                    <td className={cx(td, 'whitespace-nowrap text-right tabular-nums max-phone:hidden')}>
                      {t.size > 0 ? formatBytes(t.size) : '—'}
                    </td>
                    <td className={cx(td, 'max-phone:hidden')}>
                      {quiet ? (
                        <span className="text-text-2">
                          <span aria-hidden="true">—</span>
                          <span className="sr-only">As the album</span>
                        </span>
                      ) : (
                        <Pill tone={st.tone} className="whitespace-nowrap">
                          {st.text}
                        </Pill>
                      )}
                    </td>
                  </tr>
                )
              })
            )}
          </tbody>
        </table>
      </div>
    </div>
  )
}
