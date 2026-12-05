-- Music (phase 8)

-- name: ListMetadataProfiles :many
SELECT * FROM metadata_profiles ORDER BY id;

-- name: GetMetadataProfile :one
SELECT * FROM metadata_profiles WHERE id = ?;

-- name: GetMetadataProfileByName :one
SELECT * FROM metadata_profiles WHERE name = ?;

-- name: CreateMetadataProfile :one
INSERT INTO metadata_profiles (name, types_json, created_at) VALUES (@name, @types_json, @now) RETURNING *;

-- name: UpdateMetadataProfile :exec
UPDATE metadata_profiles SET name = @name, types_json = @types_json WHERE id = @id;

-- name: DeleteMetadataProfile :exec
DELETE FROM metadata_profiles WHERE id = ?;

-- name: CountArtistsWithMetadataProfile :one
SELECT count(*) FROM artists WHERE metadata_profile_id = ?;

-- Artists

-- name: CreateArtist :one
INSERT INTO artists (
    mbid, name, sort_name, clean_name, disambiguation, artist_type, country, overview, genres_json, alt_names_json, ended,
    monitored, monitor_new, profile_id, metadata_profile_id, root_folder_id, path, allow_discography, added_at, refreshed_at
) VALUES (
    @mbid, @name, @sort_name, @clean_name, @disambiguation, @artist_type, @country, @overview, @genres_json, @alt_names_json, @ended,
    @monitored, @monitor_new, @profile_id, @metadata_profile_id, @root_folder_id, @path, @allow_discography, @added_at, @refreshed_at
) RETURNING *;

-- name: GetArtist :one
SELECT * FROM artists WHERE id = ?;

-- name: GetArtistByMBID :one
SELECT * FROM artists WHERE mbid = ?;

-- name: ListArtists :many
SELECT * FROM artists ORDER BY sort_name;

-- name: ListArtistMBIDs :many
SELECT id, mbid FROM artists;

-- name: CountArtists :one
SELECT count(*) FROM artists;

-- name: FindArtistsByCleanName :many
SELECT * FROM artists WHERE clean_name = ?;

-- name: SearchArtistsByName :many
SELECT * FROM artists WHERE clean_name LIKE '%' || @q || '%' ORDER BY sort_name LIMIT @lim;

-- name: UpdateArtistMetadata :exec
UPDATE artists SET name = @name, sort_name = @sort_name, clean_name = @clean_name, disambiguation = @disambiguation,
    artist_type = @artist_type, country = @country, overview = @overview, genres_json = @genres_json,
    alt_names_json = @alt_names_json, ended = @ended, refreshed_at = @refreshed_at
WHERE id = @id;

-- name: UpdateArtistSettings :exec
UPDATE artists SET monitored = @monitored, monitor_new = @monitor_new, profile_id = @profile_id,
    metadata_profile_id = @metadata_profile_id, allow_discography = @allow_discography
WHERE id = @id;

-- name: SetArtistSearched :exec
UPDATE artists SET last_search_at = @at WHERE id = @id;

-- name: DeleteArtist :exec
DELETE FROM artists WHERE id = ?;

-- name: CountArtistsWithProfile :one
SELECT count(*) FROM artists WHERE profile_id = ?;

-- Albums

-- name: CreateAlbum :one
INSERT INTO albums (
    artist_id, mbid, title, clean_title, disambiguation, primary_type, secondary_types_json, release_date, release_at, year,
    monitored, added_at
) VALUES (
    @artist_id, @mbid, @title, @clean_title, @disambiguation, @primary_type, @secondary_types_json, @release_date, @release_at, @year,
    @monitored, @added_at
) RETURNING *;

-- name: GetAlbum :one
SELECT * FROM albums WHERE id = ?;

-- name: GetAlbumByMBID :one
SELECT * FROM albums WHERE mbid = ?;

-- name: ListAlbumsForArtist :many
SELECT * FROM albums WHERE artist_id = ? ORDER BY release_date, title;

-- name: ListAllAlbums :many
SELECT * FROM albums ORDER BY artist_id, release_date;

-- name: UpdateAlbumMetadata :exec
UPDATE albums SET title = @title, clean_title = @clean_title, disambiguation = @disambiguation, primary_type = @primary_type,
    secondary_types_json = @secondary_types_json, release_date = @release_date, release_at = @release_at, year = @year
WHERE id = @id;

-- name: SetAlbumMonitored :exec
UPDATE albums SET monitored = @monitored WHERE id = @id;

-- name: SetAlbumRelease :exec
UPDATE albums SET selected_release_id = @release_id, release_locked = @locked WHERE id = @id;

-- name: SetAlbumCover :exec
UPDATE albums SET cover_state = @state, cover_checked_at = @at WHERE id = @id;

-- name: SetAlbumSearched :exec
UPDATE albums SET last_search_at = @at WHERE id = @id;

-- name: SetAlbumReleaseSearched :exec
UPDATE albums SET release_searched_at = @at WHERE id = @id;

-- name: DeleteAlbum :exec
DELETE FROM albums WHERE id = ?;

-- Albums in a window of release days (the Forecast's music lane).
-- name: ListAlbumsReleasing :many
SELECT sqlc.embed(a), ar.name AS artist_name, ar.monitored AS artist_monitored FROM albums a JOIN artists ar ON ar.id = a.artist_id
WHERE a.release_at >= @from AND a.release_at < @until ORDER BY a.release_at, a.title;

-- Monitored albums released on or before now that have no complete set of
-- files and haven't had their release-day search yet.
-- name: ListAlbumsDueReleaseSearch :many
SELECT a.* FROM albums a JOIN artists ar ON ar.id = a.artist_id
WHERE a.monitored = 1 AND ar.monitored = 1 AND a.release_at > 0 AND a.release_at <= @now AND a.release_at > @since
  AND a.release_searched_at < a.release_at
ORDER BY a.release_at;

-- Wanted albums: monitored, released, with tracks missing files. An album
-- MusicBrainz gives no date counts as released (audit R4-7).
-- name: ListWantedAlbums :many
SELECT a.* FROM albums a JOIN artists ar ON ar.id = a.artist_id
WHERE a.monitored = 1 AND ar.monitored = 1 AND a.release_at <= @now
  AND a.selected_release_id IS NOT NULL
  AND EXISTS (SELECT 1 FROM tracks t WHERE t.release_id = a.selected_release_id AND t.file_id IS NULL)
  -- Not one already downloading or held in Needs you: those filled the
  -- batch and were skipped unmarked, run after run (audit D1-3).
  AND NOT EXISTS (SELECT 1 FROM downloads x WHERE x.item_kind = 'album' AND x.item_id = a.id
      AND x.status IN ('queued', 'downloading', 'paused', 'completed', 'importing', 'blocked'))
ORDER BY a.last_search_at, a.release_at DESC LIMIT @lim;

-- Albums with files, for the upgrade search.
-- name: ListAlbumsWithFiles :many
SELECT a.* FROM albums a
WHERE a.monitored = 1 AND EXISTS (SELECT 1 FROM tracks t WHERE t.album_id = a.id AND t.file_id IS NOT NULL)
ORDER BY a.last_search_at LIMIT @lim;

-- Per-album counts for the artist page: tracks of the selected release,
-- how many have files, their total size and the lowest file quality.
-- name: AlbumStats :many
SELECT a.id AS album_id,
       CAST(count(t.id) AS INTEGER) AS tracks,
       CAST(coalesce(sum(CASE WHEN t.file_id IS NOT NULL THEN 1 ELSE 0 END), 0) AS INTEGER) AS on_disk,
       CAST(coalesce(sum(t.duration_ms), 0) AS INTEGER) AS duration_ms,
       CAST(coalesce(sum(mf.size), 0) AS INTEGER) AS size
FROM albums a
LEFT JOIN tracks t ON t.release_id = a.selected_release_id
LEFT JOIN media_files mf ON mf.id = t.file_id
WHERE a.artist_id = ?
GROUP BY a.id;

-- name: WantedAlbumIDs :many
-- Every monitored, released album of a monitored artist that isn't fully on
-- disk, by artist then date: the ids only. A page that shows the first few
-- (Music as rows, v0.3.0) builds cards for those and counts the rest.
SELECT a.id AS album_id, a.artist_id
FROM albums a
JOIN artists ar ON ar.id = a.artist_id
LEFT JOIN tracks t ON t.release_id = a.selected_release_id
WHERE ar.monitored = 1 AND a.monitored = 1 AND a.release_at <= sqlc.arg(now)
GROUP BY a.id
HAVING count(t.id) = 0 OR sum(CASE WHEN t.file_id IS NOT NULL THEN 1 ELSE 0 END) < count(t.id)
ORDER BY ar.sort_name, a.release_date, a.title;

-- Per-artist counts for the Music grid.
-- name: ArtistStats :many
SELECT ar.id AS artist_id,
       CAST(count(DISTINCT a.id) AS INTEGER) AS albums,
       CAST(count(DISTINCT CASE WHEN t.file_id IS NOT NULL THEN a.id END) AS INTEGER) AS albums_with_files,
       CAST(count(t.id) AS INTEGER) AS tracks,
       CAST(coalesce(sum(CASE WHEN t.file_id IS NOT NULL THEN 1 ELSE 0 END), 0) AS INTEGER) AS track_files
FROM artists ar
LEFT JOIN albums a ON a.artist_id = ar.id
LEFT JOIN tracks t ON t.release_id = a.selected_release_id
GROUP BY ar.id;

-- Releases

-- name: UpsertAlbumRelease :one
INSERT INTO album_releases (album_id, mbid, title, disambiguation, status, country, date, formats, label, track_count, disc_count, duration_ms)
VALUES (@album_id, @mbid, @title, @disambiguation, @status, @country, @date, @formats, @label, @track_count, @disc_count, @duration_ms)
ON CONFLICT (album_id, mbid) DO UPDATE SET title = excluded.title, disambiguation = excluded.disambiguation,
    status = excluded.status, country = excluded.country, date = excluded.date, formats = excluded.formats, label = excluded.label,
    track_count = excluded.track_count, disc_count = excluded.disc_count, duration_ms = excluded.duration_ms
RETURNING *;

-- name: GetAlbumRelease :one
SELECT * FROM album_releases WHERE id = ?;

-- name: ListAlbumReleases :many
SELECT * FROM album_releases WHERE album_id = ? ORDER BY date, id;

-- name: DeleteAlbumRelease :exec
DELETE FROM album_releases WHERE id = ?;

-- Tracks

-- name: UpsertTrack :one
INSERT INTO tracks (album_id, release_id, mbid, recording_mbid, disc, number, position, title, duration_ms)
VALUES (@album_id, @release_id, @mbid, @recording_mbid, @disc, @number, @position, @title, @duration_ms)
ON CONFLICT (release_id, disc, number) DO UPDATE SET mbid = excluded.mbid, recording_mbid = excluded.recording_mbid,
    position = excluded.position, title = excluded.title, duration_ms = excluded.duration_ms
RETURNING *;

-- name: ListReleaseTracks :many
SELECT * FROM tracks WHERE release_id = ? ORDER BY disc, number;

-- name: ListAlbumTrackFiles :many
SELECT * FROM tracks WHERE album_id = ? AND file_id IS NOT NULL ORDER BY disc, number;

-- name: ListAlbumTracks :many
-- Every track of every edition of an album (fitting an edition to the
-- files on disk, field notes item 93).
SELECT * FROM tracks WHERE album_id = ? ORDER BY release_id, disc, number;

-- name: GetTrack :one
SELECT * FROM tracks WHERE id = ?;

-- name: SetTrackFile :exec
UPDATE tracks SET file_id = @file_id WHERE id = @id;

-- name: ClearAlbumTrackFiles :exec
UPDATE tracks SET file_id = NULL WHERE album_id = ? AND file_id IS NOT NULL;

-- name: DeleteReleaseTracksAbove :exec
DELETE FROM tracks WHERE release_id = @release_id AND (disc > @discs OR (disc = @disc AND number > @number)) AND file_id IS NULL;

-- name: ListTrackFilesForAlbum :many
SELECT mf.* FROM media_files mf WHERE mf.kind = 'track' AND mf.item_id = ? ORDER BY mf.path;

-- Music size limits

-- name: ListMusicQualityDefinitions :many
SELECT * FROM music_quality_definitions ORDER BY quality_id;

-- name: UpsertMusicQualityDefinition :exec
INSERT INTO music_quality_definitions (quality_id, title, min_size, preferred_size, max_size)
VALUES (@quality_id, @title, @min_size, @preferred_size, @max_size)
ON CONFLICT (quality_id) DO UPDATE SET title = excluded.title, min_size = excluded.min_size,
    preferred_size = excluded.preferred_size, max_size = excluded.max_size;

-- Profiles of one kind

-- name: ListQualityProfilesByKind :many
SELECT * FROM quality_profiles WHERE kind = ? ORDER BY name;

-- Indexers and clients

-- name: SetIndexerMusicCategories :exec
UPDATE indexers SET music_categories_json = @music_categories_json WHERE id = @id;

-- name: SetClientMusicCategory :exec
UPDATE download_clients SET music_category = @music_category WHERE id = @id;

-- History

-- name: ListArtistHistory :many
SELECT * FROM history WHERE artist_id = ? ORDER BY at DESC, id DESC LIMIT @lim;

-- name: SetHistoryArtist :exec
UPDATE history SET artist_id = @artist_id WHERE id = @id;

-- name: ListCachedCoverAlbums :many
-- Albums with a cached cover, in each artist's album order (the Music
-- grid takes the newest per artist in one read; phase 9).
SELECT artist_id, id FROM albums WHERE cover_state = 'cached' ORDER BY artist_id, release_date, title;

-- name: CountWantedAlbums :one
-- The albums ListWantedAlbums would search, counted (the Overview's Wanted
-- rail, v0.1.3).
SELECT count(*) FROM albums a JOIN artists ar ON ar.id = a.artist_id
WHERE a.monitored = 1 AND ar.monitored = 1 AND a.release_at <= @now
  AND a.selected_release_id IS NOT NULL
  AND EXISTS (SELECT 1 FROM tracks t WHERE t.release_id = a.selected_release_id AND t.file_id IS NULL);

-- name: DeleteTrack :exec
-- A track MusicBrainz no longer lists on its release (audit R4-2).
DELETE FROM tracks WHERE id = ?;

-- name: SetArtistFirstMonitor :exec
-- How the artist's albums are monitored when first created; '' once they
-- are (audit R4-1).
UPDATE artists SET first_monitor = @first_monitor WHERE id = @id;

-- name: ArtistsBehind :one
-- Artists added before @before whose metadata hasn't been refreshed since
-- then, and the oldest refresh among them (0: never), for System health
-- (item 114).
SELECT count(*) AS behind, CAST(coalesce(min(refreshed_at), 0) AS INTEGER) AS oldest
FROM artists WHERE refreshed_at < @before AND added_at < @before;
