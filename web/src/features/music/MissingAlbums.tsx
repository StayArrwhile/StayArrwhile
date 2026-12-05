import { Link } from '@tanstack/react-router'
import type { WantedAlbum } from '@/api/music'
import { buttonClass, StatusPill } from '@/components/primitives'
import { SearchAllWanted, SearchOneButton } from '@/features/library/SearchWanted'
import { AlbumArt } from './AlbumArt'
import { splitTag, toneOf } from './words'

/**
 * Music · Missing albums (field-notes item 18): the albums themselves,
 * each with its artist, year, the edition it wants and its state, and
 * Search and Manual search. It used to keep the artists with any missing
 * album, which changed nothing when every artist had one.
 */
export function MissingAlbums({ albums, admin }: { albums: WantedAlbum[]; admin: boolean }) {
  // Downloading albums are on their way: "Search all" leaves them alone.
  const searchable = albums.filter((a) => a.state !== 'downloading')
  return (
    <section aria-labelledby="missing-albums-h" className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 id="missing-albums-h" className="t-label m-0">
          {albums.length} {albums.length === 1 ? 'album' : 'albums'} missing
        </h2>
        {admin ? (
          <SearchAllWanted
            label="Search all missing"
            count={searchable.length}
            body={{ kind: 'album', ids: searchable.map((a) => a.id) }}
          />
        ) : null}
      </div>
      {albums.length === 0 ? (
        <p className="m-0 text-sm text-text-2">
          <span aria-hidden="true">● </span>Nothing wanted: every followed album that’s out is here.
        </p>
      ) : (
        <ul
          aria-label="Missing albums"
          className="m-0 grid list-none grid-cols-[repeat(auto-fill,minmax(184px,1fr))] gap-x-4 gap-y-6 p-0"
        >
          {albums.map((a, i) => {
            const tag = splitTag(a.tag)
            return (
              <li key={a.id} className="flex min-w-0 flex-col gap-2">
                <Link
                  to="/music/$id"
                  params={{ id: String(a.artistId) }}
                  search={{ album: a.id }}
                  className="relative block aspect-square overflow-hidden rounded-md border border-line text-text no-underline"
                >
                  {/* The name comes from the content, pill included (axe
                      label-content-name-mismatch). */}
                  <span className="sr-only">
                    {a.title} by {a.artistName},{' '}
                  </span>
                  <AlbumArt albumId={a.id} hasCover={a.cover} index={i} />
                  <span className="absolute left-2 top-2">
                    <StatusPill tone={toneOf(a.tone)} symbol={tag.symbol} className="bg-glass text-[11px]">
                      {tag.text}
                    </StatusPill>
                  </span>
                </Link>
                <span
                  className="type-display break-words text-[15px] leading-[1.1]"
                  style={{ fontStretch: '112%' }}
                >
                  {a.title}
                </span>
                <span className="font-mono text-xs text-text-2">
                  <Link
                    to="/music/$id"
                    params={{ id: String(a.artistId) }}
                    className="text-teal underline underline-offset-2"
                  >
                    {a.artistName}
                  </Link>
                  {a.year ? ` · ${a.year}` : ''}
                </span>
                {a.edition ? (
                  <span className="font-mono text-[11px] leading-snug text-muted">Wants {a.edition}</span>
                ) : null}
                <span className="font-mono text-xs leading-snug text-text-2">{a.status}</span>
                {admin && a.state !== 'downloading' ? (
                  <div className="flex flex-wrap gap-2">
                    <SearchOneButton kind="album" id={a.id} title={`${a.title} by ${a.artistName}`} />
                    <Link
                      to="/music/$id"
                      params={{ id: String(a.artistId) }}
                      search={{ album: a.id, manual: true }}
                      className={buttonClass('quiet', 'sm')}
                      aria-label={`Manual search for ${a.title}`}
                    >
                      Manual search
                    </Link>
                  </div>
                ) : null}
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}
