import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import {
  albumQuery,
  albumReleasesQuery,
  musicKeys,
  useGrabAlbum,
  type AlbumCard,
  type ArtistDetail,
} from '@/api/music'
import { SelectBox } from '@/components/v2'
import { ReleaseSearch } from '@/features/title/Tools'
import { albumYear } from './artistWords'

/**
 * An artist's Releases tab (v0.3.3): the interactive search for one album,
 * the same frame a film's and a series' Releases tab use, with every
 * verdict, Grab and Override. Opened from an album's Manual search (or
 * Music · Missing albums) it is already searching.
 */
export function AlbumReleases({
  artist,
  albumId,
  start,
}: {
  artist: ArtistDetail
  albumId: number | null
  /** Search at once (?manual=true). */
  start: boolean
}) {
  const navigate = useNavigate()
  const top = useRef<HTMLDivElement>(null)
  // From Manual search lower down the page: the search is the tab's
  // content now, so bring it into view if it starts above the screen.
  useEffect(() => {
    const el = top.current
    if (start && el && el.getBoundingClientRect().top < 0) el.scrollIntoView({ block: 'start' })
  }, [start])
  const card = artist.albums.find((a) => a.id === albumId)
  if (!card) {
    return (
      <p className="t-body m-0 text-text-2">
        {artist.name} has no albums to search for yet. They appear as MusicBrainz sends them.
      </p>
    )
  }
  return (
    <div
      ref={top}
      className="flex min-w-0 scroll-mt-[calc(var(--topbar-h)+var(--safe-top)+16px)] flex-col gap-5"
    >
      {artist.albums.length > 1 ? (
        <SelectBox
          label="Album"
          className="max-w-[440px]"
          value={String(card.id)}
          // Picking an album doesn't search: the arrows step through the list.
          onChange={(e) =>
            void navigate({
              to: '/music/$id',
              params: { id: String(artist.id) },
              search: { album: Number(e.target.value), tab: 'releases' },
              replace: true,
              resetScroll: false,
            })
          }
          options={artist.albums.map((a) => ({
            value: String(a.id),
            label: [a.title, albumYear(a)].filter(Boolean).join(' · '),
          }))}
        />
      ) : null}
      <AlbumSearch key={card.id} artist={artist} card={card} start={start} />
    </div>
  )
}

function AlbumSearch({ artist, card, start }: { artist: ArtistDetail; card: AlbumCard; start: boolean }) {
  const qc = useQueryClient()
  const [searching, setSearching] = useState(start)
  const [grabbedGuid, setGrabbedGuid] = useState<string | null>(null)
  const releases = useQuery(albumReleasesQuery(searching ? card.id : null))
  const { data: album } = useQuery(albumQuery(card.id))
  const grab = useGrabAlbum(card.id, artist.id)
  const folder = album?.facts.find((f) => f.k === 'path')?.v || artist.path
  return (
    <ReleaseSearch
      headingId="album-search-h"
      what={`${card.title}${card.year ? ` (${card.year})` : ''}`}
      data={releases.data}
      searching={searching}
      fetching={searching && (releases.isPending || releases.isFetching)}
      error={grab.error ?? releases.error}
      onSearch={() => {
        if (searching) void qc.invalidateQueries({ queryKey: musicKeys.releases(card.id) })
        setSearching(true)
        setGrabbedGuid(null)
      }}
      grabbing={grab.isPending ? grab.variables?.guid : undefined}
      grabbedGuid={grabbedGuid}
      onGrab={(d) =>
        grab.mutate(
          { guid: d.candidate.guid, indexerId: d.candidate.indexerId },
          { onSuccess: () => setGrabbedGuid(d.candidate.guid) },
        )
      }
      into={folder}
      profile={{ id: artist.profileId, name: artist.profileName, kind: 'music' }}
      idle="Search every indexer for this album and see why each release would be grabbed or rejected."
    />
  )
}
