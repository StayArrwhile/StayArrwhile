-- F16 quality fallback over time (v0.4.3): which titles settle for their
-- profile's fallback, and the titles that have waited long enough.

-- name: GetQualityFallback :one
SELECT * FROM quality_fallbacks WHERE item_kind = @item_kind AND item_id = @item_id;

-- name: ListQualityFallbacks :many
SELECT * FROM quality_fallbacks ORDER BY since;

-- name: SetQualityFallback :exec
INSERT INTO quality_fallbacks (item_kind, item_id, state, decided_by, since)
VALUES (@item_kind, @item_id, @state, @decided_by, @since)
ON CONFLICT (item_kind, item_id) DO UPDATE SET state = excluded.state, decided_by = excluded.decided_by, since = excluded.since;

-- name: DeleteQualityFallback :exec
DELETE FROM quality_fallbacks WHERE item_kind = @item_kind AND item_id = @item_id;

-- name: SetQualityProfileFallback :exec
UPDATE quality_profiles SET fallback_json = @fallback_json WHERE id = @id;

-- A film's fallback ends once it has a file, or when it is gone. The
-- owner's "no" stays while the film is there.
-- name: EndFilmFallbacks :execrows
DELETE FROM quality_fallbacks
WHERE item_kind = 'film' AND NOT EXISTS (SELECT 1 FROM films f WHERE f.id = quality_fallbacks.item_id
    AND (f.file_id IS NULL OR (quality_fallbacks.state = 'off' AND quality_fallbacks.decided_by = 'owner')));

-- A series' ends once no aired, monitored episode is missing.
-- name: EndSeriesFallbacks :execrows
DELETE FROM quality_fallbacks
WHERE item_kind = 'series' AND NOT EXISTS (SELECT 1 FROM series s WHERE s.id = quality_fallbacks.item_id
    AND ((quality_fallbacks.state = 'off' AND quality_fallbacks.decided_by = 'owner')
      OR EXISTS (SELECT 1 FROM episodes e WHERE e.series_id = s.id AND e.monitored = 1 AND e.file_id IS NULL
          AND e.air_date_utc > 0 AND e.air_date_utc <= @now AND (e.season_number > 0 OR s.include_specials = 1))));

-- An album's ends once any of its tracks has a file.
-- name: EndAlbumFallbacks :execrows
DELETE FROM quality_fallbacks
WHERE item_kind = 'album' AND NOT EXISTS (SELECT 1 FROM albums a WHERE a.id = quality_fallbacks.item_id
    AND ((quality_fallbacks.state = 'off' AND quality_fallbacks.decided_by = 'owner')
      OR NOT EXISTS (SELECT 1 FROM tracks t WHERE t.album_id = a.id AND t.file_id IS NOT NULL)));

-- Films of a profile that have waited since before @before: monitored, no
-- file, available, in the library and without a file since then (a film
-- that has just lost its file has waited no time: item 157 D-7).
-- name: ListFallbackFilms :many
SELECT f.id, f.title, f.year, CAST(max(f.added_at, f.available_at, f.missing_since) AS INTEGER) AS waiting_since
FROM films f
WHERE f.profile_id = @profile_id AND f.monitored = 1 AND f.file_id IS NULL
  AND f.available_at <= @before AND f.added_at <= @before AND f.missing_since <= @before
ORDER BY waiting_since;

-- Series of a profile with an aired, monitored episode missing since before
-- @before (and in the library since then): aired, and without a file, since
-- then (item 157 D-7).
-- name: ListFallbackSeries :many
SELECT s.id, s.title, s.year, CAST(count(*) AS INTEGER) AS missing,
       CAST(min(max(s.added_at, e.air_date_utc, e.missing_since)) AS INTEGER) AS waiting_since
FROM series s JOIN episodes e ON e.series_id = s.id
WHERE s.profile_id = @profile_id AND s.monitored = 1 AND s.added_at <= @before
  AND e.monitored = 1 AND e.file_id IS NULL AND e.air_date_utc > 0 AND e.air_date_utc <= @before
  AND e.missing_since <= @before
  AND (e.season_number > 0 OR s.include_specials = 1)
GROUP BY s.id
ORDER BY waiting_since;

-- Albums of a profile's artists that have waited since before @before:
-- monitored, released, with no track on disk, and none lost since then
-- (item 157 D-7).
-- name: ListFallbackAlbums :many
SELECT a.id, a.title, a.year, ar.name AS artist_name,
       CAST(max(a.added_at, a.release_at, (SELECT coalesce(max(t.missing_since), 0) FROM tracks t WHERE t.album_id = a.id)) AS INTEGER) AS waiting_since
FROM artists ar JOIN albums a ON a.artist_id = ar.id
WHERE ar.profile_id = @profile_id AND ar.monitored = 1 AND a.monitored = 1
  AND a.release_at <= @before AND a.added_at <= @before AND a.selected_release_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM tracks t WHERE t.album_id = a.id AND (t.file_id IS NOT NULL OR t.missing_since > @before))
ORDER BY waiting_since;

-- A series' episodes its fallback may take (item 157 D-7): aired and
-- without a file, and either each has waited itself since before @before,
-- or it was already missing at @lowered, when the owner lowered the bar (0
-- when the autopilot did, which waits for each episode).
-- name: ListFallbackEpisodes :many
SELECT e.id FROM episodes e JOIN series s ON s.id = e.series_id
WHERE e.series_id = @series_id AND e.file_id IS NULL AND e.air_date_utc > 0
  AND (max(s.added_at, e.air_date_utc, e.missing_since) <= @before
    OR (e.air_date_utc <= @lowered AND e.missing_since <= @lowered));
