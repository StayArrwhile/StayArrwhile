-- name: CreateFilm :one
INSERT INTO films (
    tmdb_id, imdb_id, title, original_title, sort_title, clean_title, year, overview, runtime, tmdb_status,
    studio, certification, genres_json, original_language, spoken_languages_json, alt_titles_json, poster_path, backdrop_path,
    rating, popularity, monitored, profile_id, root_folder_id, path, minimum_availability,
    cinema_release, digital_release, physical_release, available_at, added_at, refreshed_at
) VALUES (
    @tmdb_id, @imdb_id, @title, @original_title, @sort_title, @clean_title, @year, @overview, @runtime, @tmdb_status,
    @studio, @certification, @genres_json, @original_language, @spoken_languages_json, @alt_titles_json, @poster_path, @backdrop_path,
    @rating, @popularity, @monitored, @profile_id, @root_folder_id, @path, @minimum_availability,
    @cinema_release, @digital_release, @physical_release, @available_at, @added_at, @refreshed_at
) RETURNING *;

-- name: GetFilm :one
SELECT * FROM films WHERE id = ?;

-- name: GetFilmByTMDB :one
SELECT * FROM films WHERE tmdb_id = ?;

-- name: ListAllFilms :many
SELECT * FROM films ORDER BY sort_title;

-- name: ListFilmTMDBIDs :many
SELECT id, tmdb_id FROM films;

-- name: UpdateFilmMetadata :exec
UPDATE films SET
    imdb_id = @imdb_id, title = @title, original_title = @original_title, sort_title = @sort_title,
    clean_title = @clean_title, year = @year, overview = @overview, runtime = @runtime, tmdb_status = @tmdb_status,
    studio = @studio, certification = @certification, genres_json = @genres_json,
    original_language = @original_language, spoken_languages_json = @spoken_languages_json, alt_titles_json = @alt_titles_json, poster_path = @poster_path,
    backdrop_path = @backdrop_path, rating = @rating, popularity = @popularity, cinema_release = @cinema_release,
    digital_release = @digital_release, physical_release = @physical_release, available_at = @available_at,
    refreshed_at = @refreshed_at
WHERE id = @id;

-- name: UpdateFilmSettings :exec
UPDATE films SET monitored = @monitored, profile_id = @profile_id, minimum_availability = @minimum_availability,
    available_at = @available_at, wanted_edition = @wanted_edition,
    -- Null keeps the folder: a move (item 104) points the film at its new
    -- one itself, once its files are there.
    root_folder_id = coalesce(sqlc.narg(root_folder_id), root_folder_id), path = coalesce(sqlc.narg(path), path)
WHERE id = @id;

-- name: SetFilmFile :exec
UPDATE films SET file_id = @file_id WHERE id = @id;

-- name: SetFilmSearched :exec
UPDATE films SET last_search_at = @at WHERE id = @id;

-- name: SetFilmSearchNote :exec
UPDATE films SET last_search_note = @note WHERE id = @id;

-- name: DeleteFilm :exec
DELETE FROM films WHERE id = ?;

-- name: CountFilms :one
SELECT count(*) FROM films;

-- Film states: downloading (active download), ondisk, unmonitored, wanted
-- (monitored, available, no file) and upcoming (monitored, not yet available).

-- name: FilmStateCounts :many
SELECT CAST(CASE
         WHEN EXISTS (SELECT 1 FROM downloads x WHERE x.item_kind = 'film' AND x.item_id = f.id
             AND x.status IN ('queued', 'downloading', 'paused', 'completed', 'importing', 'blocked')) THEN 'downloading'
         WHEN f.file_id IS NOT NULL THEN 'ondisk'
         WHEN f.monitored = 0 THEN 'unmonitored'
         WHEN f.available_at <= @now THEN 'wanted'
         ELSE 'upcoming' END AS TEXT) AS state,
       count(*) AS n
FROM films f
GROUP BY state;

-- name: ListWantedFilms :many
SELECT f.* FROM films f
WHERE f.monitored = 1 AND f.file_id IS NULL AND f.available_at <= @now
  AND NOT EXISTS (SELECT 1 FROM downloads x WHERE x.item_kind = 'film' AND x.item_id = f.id
      AND x.status IN ('queued', 'downloading', 'paused', 'completed', 'importing', 'blocked'))
ORDER BY f.last_search_at ASC, f.added_at DESC
LIMIT @lim;

-- name: ListFilmsWithFiles :many
SELECT f.*, mf.quality_id AS file_quality_id, mf.cf_score AS file_cf_score, mf.path AS file_path, mf.scene_name AS file_scene_name
FROM films f JOIN media_files mf ON mf.id = f.file_id
WHERE f.monitored = 1
ORDER BY f.last_search_at ASC;

-- name: ListMonitoredFilmsAll :many
SELECT * FROM films WHERE monitored = 1;

-- name: SearchFilmsByTitle :many
SELECT * FROM films WHERE clean_title LIKE '%' || @q || '%' ORDER BY popularity DESC LIMIT @lim;

-- name: FindFilmsByCleanTitle :many
SELECT * FROM films WHERE clean_title = ?;

-- name: FindFilmByIMDB :one
SELECT * FROM films WHERE imdb_id = ? AND imdb_id != '' LIMIT 1;

-- name: ListUpcomingFilms :many
SELECT * FROM films
WHERE (cinema_release BETWEEN @from AND @to) OR (digital_release BETWEEN @from AND @to) OR (physical_release BETWEEN @from AND @to)
ORDER BY sort_title;

-- Media files

-- name: CreateMediaFile :one
INSERT INTO media_files (kind, item_id, path, size, quality_id, revision_version, revision_real, is_repack, cf_score,
    release_group, scene_name, edition, languages_json, mediainfo_json, date_added)
VALUES (@kind, @item_id, @path, @size, @quality_id, @revision_version, @revision_real, @is_repack, @cf_score,
    @release_group, @scene_name, @edition, @languages_json, @mediainfo_json, @date_added)
RETURNING *;

-- name: GetMediaFile :one
SELECT * FROM media_files WHERE id = ?;

-- name: GetMediaFileByPath :one
SELECT * FROM media_files WHERE path = ?;

-- name: CountFileHolders :one
-- The films, episodes and tracks a library file serves: an import never
-- lands on a file another holds (item 150's neighbour).
SELECT (SELECT count(*) FROM films f WHERE f.file_id = @file_id)
     + (SELECT count(*) FROM episodes e WHERE e.file_id = @file_id)
     + (SELECT count(*) FROM tracks t WHERE t.file_id = @file_id) AS holders;

-- name: DeleteMediaFile :exec
DELETE FROM media_files WHERE id = ?;

-- name: ListMediaFiles :many
SELECT * FROM media_files WHERE kind = ? ORDER BY id;

-- name: UpdateMediaFilePath :exec
UPDATE media_files SET path = @path WHERE id = @id;

-- name: UpdateMediaFileScore :exec
UPDATE media_files SET cf_score = @cf_score WHERE id = @id;

-- name: SumMediaFileSizes :one
SELECT CAST(coalesce(sum(size), 0) AS INTEGER) FROM media_files;

-- Tags

-- name: ListTags :many
SELECT * FROM tags ORDER BY label;

-- name: CreateTag :one
INSERT INTO tags (label) VALUES (?) RETURNING *;

-- name: GetTag :one
SELECT * FROM tags WHERE id = ?;

-- name: UpdateTag :exec
UPDATE tags SET label = @label WHERE id = @id;

-- name: DeleteTag :exec
DELETE FROM tags WHERE id = ?;

-- name: ItemTags :many
SELECT tag_id FROM item_tags WHERE item_kind = ? AND item_id = ? ORDER BY tag_id;

-- name: ClearItemTags :exec
DELETE FROM item_tags WHERE item_kind = ? AND item_id = ?;

-- name: AddItemTag :exec
INSERT OR IGNORE INTO item_tags (item_kind, item_id, tag_id) VALUES (?, ?, ?);

-- name: AllItemTags :many
SELECT item_id, tag_id FROM item_tags WHERE item_kind = ?;

-- Root folders

-- name: GetRootFolder :one
SELECT * FROM root_folders WHERE id = ?;

-- name: CreateRootFolderFull :one
INSERT INTO root_folders (path, kind, default_profile_id, created_at) VALUES (@path, @kind, @default_profile_id, @now) RETURNING *;

-- name: DeleteRootFolder :exec
DELETE FROM root_folders WHERE id = ?;

-- name: SetRootFolderProfile :exec
UPDATE root_folders SET default_profile_id = @profile_id WHERE id = @id;

-- name: CountFilmsInRoot :one
SELECT count(*) FROM films WHERE root_folder_id = ?;

-- Metadata cache

-- name: GetCache :one
SELECT value, expires_at FROM metadata_cache WHERE key = ?;

-- name: PutCache :exec
INSERT INTO metadata_cache (key, value, fetched_at, expires_at) VALUES (@key, @value, @now, @expires_at)
ON CONFLICT (key) DO UPDATE SET value = excluded.value, fetched_at = excluded.fetched_at, expires_at = excluded.expires_at;

-- name: PruneCache :execrows
DELETE FROM metadata_cache WHERE expires_at < ?;

-- name: AverageMediaFileSize :one
SELECT CAST(coalesce(avg(size), 0) AS INTEGER) AS avg_size FROM media_files WHERE kind = ?;

-- name: SetFilmAvailability :exec
UPDATE films SET minimum_availability = @minimum_availability, available_at = @available_at WHERE id = @id;

-- name: ListFilmsAwaitingHomeRelease :many
SELECT * FROM films
WHERE monitored = 1 AND file_id IS NULL AND minimum_availability = 'released'
  AND digital_release = '' AND physical_release = '' AND cinema_release != ''
  AND cinema_release >= @from AND cinema_release <= @to
ORDER BY cinema_release, id;

-- name: ListRecentlyAddedFilms :many
-- Newest in the library first (the Films banner fills up with these when
-- few films were imported lately, v0.1.3).
SELECT * FROM films ORDER BY added_at DESC LIMIT @lim;

-- name: ListFilesForScoring :many
-- Every film and episode file with what its custom-format score depends on
-- (audit R1-8: scores are kept current when formats or profiles change).
SELECT mf.id, mf.kind, mf.path, mf.scene_name, mf.quality_id, mf.languages_json, mf.size, mf.cf_score,
       f.profile_id, f.original_language
FROM media_files mf JOIN films f ON f.file_id = mf.id
WHERE mf.kind = 'film'
UNION ALL
SELECT mf.id, mf.kind, mf.path, mf.scene_name, mf.quality_id, mf.languages_json, mf.size, mf.cf_score,
       s.profile_id, s.original_language
FROM media_files mf JOIN series s ON s.id = mf.item_id
WHERE mf.kind = 'episode';

-- name: CountScoredFiles :one
SELECT COUNT(*) FROM media_files WHERE kind IN ('film', 'episode');
