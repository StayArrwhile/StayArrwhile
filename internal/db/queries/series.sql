-- Series

-- name: CreateSeries :one
INSERT INTO series (
    tmdb_id, tvdb_id, imdb_id, title, original_title, sort_title, clean_title, year, overview, tmdb_status, network,
    certification, genres_json, original_language, spoken_languages_json, alt_titles_json, poster_path, backdrop_path, rating, popularity,
    runtime, series_type, monitored, monitor_new, profile_id, root_folder_id, path, season_folder, air_time, timezone,
    season_pack, include_specials, added_at, refreshed_at
) VALUES (
    @tmdb_id, @tvdb_id, @imdb_id, @title, @original_title, @sort_title, @clean_title, @year, @overview, @tmdb_status, @network,
    @certification, @genres_json, @original_language, @spoken_languages_json, @alt_titles_json, @poster_path, @backdrop_path, @rating, @popularity,
    @runtime, @series_type, @monitored, @monitor_new, @profile_id, @root_folder_id, @path, @season_folder, @air_time, @timezone,
    @season_pack, @include_specials, @added_at, @refreshed_at
) RETURNING *;

-- name: GetSeries :one
SELECT * FROM series WHERE id = ?;

-- name: GetSeriesByTMDB :one
SELECT * FROM series WHERE tmdb_id = ?;

-- name: GetSeriesByTVDB :one
SELECT * FROM series WHERE tvdb_id = ? AND tvdb_id != 0 LIMIT 1;

-- name: GetSeriesByIMDB :one
SELECT * FROM series WHERE imdb_id = ? AND imdb_id != '' LIMIT 1;

-- name: ListAllSeries :many
SELECT * FROM series ORDER BY sort_title;

-- name: ListSeriesTMDBIDs :many
SELECT id, tmdb_id FROM series;

-- name: FindSeriesByCleanTitle :many
SELECT * FROM series WHERE clean_title = ?;

-- name: SearchSeriesByTitle :many
SELECT * FROM series WHERE clean_title LIKE '%' || @q || '%' ORDER BY popularity DESC LIMIT @lim;

-- name: CountSeries :one
SELECT count(*) FROM series;

-- name: UpdateSeriesMetadata :exec
UPDATE series SET
    tvdb_id = @tvdb_id, imdb_id = @imdb_id, title = @title, original_title = @original_title, sort_title = @sort_title,
    clean_title = @clean_title, year = @year, overview = @overview, tmdb_status = @tmdb_status, network = @network,
    certification = @certification, genres_json = @genres_json, original_language = @original_language, spoken_languages_json = @spoken_languages_json,
    alt_titles_json = @alt_titles_json, poster_path = @poster_path, backdrop_path = @backdrop_path, rating = @rating,
    popularity = @popularity, runtime = @runtime, refreshed_at = @refreshed_at
WHERE id = @id;

-- name: UpdateSeriesSettings :exec
UPDATE series SET monitored = @monitored, monitor_new = @monitor_new, profile_id = @profile_id, series_type = @series_type,
    season_folder = @season_folder, air_time = @air_time, timezone = @timezone, season_pack = @season_pack,
    include_specials = @include_specials,
    -- Null keeps the folder (item 104, as UpdateFilmSettings).
    root_folder_id = coalesce(sqlc.narg(root_folder_id), root_folder_id), path = coalesce(sqlc.narg(path), path)
WHERE id = @id;

-- name: SetSeriesEpisodesThenPack :exec
UPDATE series SET episodes_then_pack = @season WHERE id = @id;

-- name: SetSeriesSearched :exec
UPDATE series SET last_search_at = @at WHERE id = @id;

-- name: SetSeriesSearchNote :exec
UPDATE series SET last_search_note = @note WHERE id = @id;

-- name: DeleteSeries :exec
DELETE FROM series WHERE id = ?;

-- Per-series counts for the Series grid and the series page.
-- name: SeriesStats :many
SELECT s.id AS series_id,
       CAST(count(e.id) AS INTEGER) AS episodes,
       CAST(coalesce(sum(CASE WHEN e.file_id IS NOT NULL THEN 1 ELSE 0 END), 0) AS INTEGER) AS on_disk,
       CAST(coalesce(sum(CASE WHEN e.monitored = 1 AND e.season_number > 0 AND e.file_id IS NULL
                AND e.air_date_utc > 0 AND e.air_date_utc <= @now THEN 1 ELSE 0 END), 0) AS INTEGER) AS missing,
       CAST(coalesce(sum(CASE WHEN e.season_number > 0 AND (e.air_date_utc = 0 OR e.air_date_utc > @now) THEN 1 ELSE 0 END), 0) AS INTEGER) AS unaired,
       CAST(coalesce(max(e.season_number), 0) AS INTEGER) AS seasons,
       CAST(coalesce(min(CASE WHEN e.air_date_utc > @now THEN e.air_date_utc END), 0) AS INTEGER) AS next_air
FROM series s LEFT JOIN episodes e ON e.series_id = s.id
GROUP BY s.id;

-- name: NextEpisodes :many
-- Episodes still to air, soonest first (Series as rows, v0.3.0).
SELECT series_id, season_number, episode_number, title, air_date_utc FROM episodes
WHERE season_number > 0 AND air_date_utc > @now
ORDER BY air_date_utc, series_id, episode_number LIMIT @lim;

-- name: SeriesFileSizes :many
SELECT item_id AS series_id, CAST(count(*) AS INTEGER) AS files, CAST(coalesce(sum(size), 0) AS INTEGER) AS bytes
FROM media_files WHERE kind = 'episode' GROUP BY item_id;

-- Seasons

-- name: UpsertSeason :exec
INSERT INTO seasons (series_id, number, monitored) VALUES (@series_id, @number, @monitored)
ON CONFLICT (series_id, number) DO NOTHING;

-- name: ListSeasons :many
SELECT * FROM seasons WHERE series_id = ? ORDER BY number;

-- name: SetSeasonMonitored :exec
UPDATE seasons SET monitored = @monitored WHERE series_id = @series_id AND number = @number;

-- Episodes

-- name: UpsertEpisode :one
-- still_path (v0.3.2) is only ever replaced by a still, never emptied: the
-- *arr import upserts episodes without one.
INSERT INTO episodes (series_id, tmdb_id, season_number, episode_number, absolute_number, title, overview, air_date,
    air_date_utc, runtime, finale, monitored, still_path)
VALUES (@series_id, @tmdb_id, @season_number, @episode_number, @absolute_number, @title, @overview, @air_date,
    @air_date_utc, @runtime, @finale, @monitored, @still_path)
ON CONFLICT (series_id, season_number, episode_number) DO UPDATE SET tmdb_id = excluded.tmdb_id,
    absolute_number = excluded.absolute_number, title = excluded.title, overview = excluded.overview,
    air_date = excluded.air_date, air_date_utc = excluded.air_date_utc, runtime = excluded.runtime, finale = excluded.finale,
    still_path = CASE WHEN excluded.still_path != '' THEN excluded.still_path ELSE episodes.still_path END
RETURNING *;

-- name: GetEpisode :one
SELECT * FROM episodes WHERE id = ?;

-- name: ListEpisodes :many
SELECT * FROM episodes WHERE series_id = ? ORDER BY season_number, episode_number;

-- An episode TMDB renumbered keeps its row, and with it its file (item
-- 150): parked at a number of its own (-id) while the others move, then put
-- at its new season and number.
-- name: SetEpisodeNumber :exec
UPDATE episodes SET season_number = @season_number, episode_number = @episode_number WHERE id = @id;

-- name: ListAllEpisodes :many
SELECT * FROM episodes ORDER BY series_id, season_number, episode_number;

-- name: GetEpisodeByNumber :one
SELECT * FROM episodes WHERE series_id = ? AND season_number = ? AND episode_number = ?;

-- name: FindEpisodesByAbsolute :many
SELECT * FROM episodes WHERE series_id = ? AND absolute_number = ? AND absolute_number > 0;

-- name: FindEpisodesByAirDate :many
SELECT * FROM episodes WHERE series_id = ? AND air_date = ? ORDER BY season_number, episode_number;

-- name: SetEpisodeMonitored :exec
UPDATE episodes SET monitored = @monitored WHERE id = @id;

-- name: SetSeasonEpisodesMonitored :exec
UPDATE episodes SET monitored = @monitored WHERE series_id = @series_id AND season_number = @season_number;

-- name: SetEpisodeFile :exec
UPDATE episodes SET file_id = @file_id WHERE id = @id;

-- name: ListEpisodesByFile :many
SELECT * FROM episodes WHERE file_id = ? ORDER BY season_number, episode_number;

-- name: SetEpisodeSearched :exec
UPDATE episodes SET last_search_at = @at WHERE id = @id;

-- name: DeleteEpisode :exec
DELETE FROM episodes WHERE id = ?;

-- Episodes airing in a window, with their series (Forecast, calendar, iCal).
-- name: ListEpisodesAiring :many
SELECT sqlc.embed(e), s.title AS series_title, s.year AS series_year, s.network, s.monitored AS series_monitored,
       s.profile_id, s.season_pack, s.episodes_then_pack, s.poster_path, s.tmdb_id AS series_tmdb_id, s.tvdb_id,
       s.imdb_id, s.runtime AS series_runtime, s.series_type, s.include_specials
FROM episodes e JOIN series s ON s.id = e.series_id
WHERE e.air_date_utc >= @from AND e.air_date_utc < @to
ORDER BY e.air_date_utc, s.sort_title, e.season_number, e.episode_number;

-- Aired, monitored, wanted episodes of monitored series with nothing in the queue.
-- name: ListWantedEpisodes :many
SELECT e.* FROM episodes e JOIN series s ON s.id = e.series_id
WHERE s.monitored = 1 AND e.monitored = 1 AND e.file_id IS NULL AND e.air_date_utc > 0 AND e.air_date_utc <= @now
  AND (e.season_number > 0 OR s.include_specials = 1)
  -- Not one already downloading or held in Needs you, alone or in a pack
  -- (audit D1-2).
  AND NOT EXISTS (SELECT 1 FROM downloads x WHERE x.status IN ('queued', 'downloading', 'paused', 'completed', 'importing', 'blocked')
      AND ((x.item_kind = 'episode' AND x.item_id = e.id)
        OR (x.item_kind = 'series' AND x.item_id = e.series_id AND EXISTS (SELECT 1 FROM json_each(x.item_ids_json) j WHERE j.value = e.id))))
ORDER BY e.last_search_at ASC, e.air_date_utc DESC
LIMIT @lim;

-- name: CountWantedEpisodes :one
SELECT count(*) FROM episodes e JOIN series s ON s.id = e.series_id
WHERE s.monitored = 1 AND e.monitored = 1 AND e.file_id IS NULL AND e.air_date_utc > 0 AND e.air_date_utc <= @now
  AND (e.season_number > 0 OR s.include_specials = 1);

-- name: ListWantedEpisodesPage :many
SELECT sqlc.embed(e), s.title AS series_title FROM episodes e JOIN series s ON s.id = e.series_id
WHERE s.monitored = 1 AND e.monitored = 1 AND e.file_id IS NULL AND e.air_date_utc > 0 AND e.air_date_utc <= @now
  AND (e.season_number > 0 OR s.include_specials = 1)
ORDER BY e.air_date_utc DESC
LIMIT @lim OFFSET @off;

-- Episode files (media_files kind 'episode'; item_id is the series).
-- name: ListSeriesFiles :many
SELECT * FROM media_files WHERE kind = 'episode' AND item_id = ? ORDER BY path;

-- Scene numbering

-- name: AddSceneMapping :exec
INSERT INTO scene_mappings (series_id, source, scene_season, scene_episode, scene_absolute, season_number, episode_number)
VALUES (@series_id, @source, @scene_season, @scene_episode, @scene_absolute, @season_number, @episode_number);

-- name: ListSceneMappings :many
SELECT * FROM scene_mappings WHERE series_id = ? ORDER BY scene_absolute, scene_season, scene_episode;

-- name: ClearSceneMappings :exec
DELETE FROM scene_mappings WHERE series_id = @series_id AND source = @source;

-- Series quality sizes

-- name: ListTVQualityDefinitions :many
SELECT * FROM tv_quality_definitions ORDER BY quality_id;

-- name: UpsertTVQualityDefinition :exec
INSERT INTO tv_quality_definitions (quality_id, title, min_size, preferred_size, max_size)
VALUES (@quality_id, @title, @min_size, @preferred_size, @max_size)
ON CONFLICT (quality_id) DO UPDATE SET title = excluded.title, min_size = excluded.min_size,
    preferred_size = excluded.preferred_size, max_size = excluded.max_size;

-- History for a series (episode rows and series-level rows).
-- name: ListSeriesHistory :many
SELECT * FROM history WHERE series_id = @series_id OR (item_kind = 'series' AND item_id = @series_id)
ORDER BY at DESC, id DESC LIMIT @lim;

-- name: ListEpisodeHistory :many
SELECT * FROM history WHERE item_kind = 'episode' AND item_id = ? ORDER BY at DESC, id DESC;

-- Profile overrides

-- name: UpsertProfileOverride :exec
INSERT INTO profile_overrides (item_kind, item_id, allow_json, reason, created_at, expires_at)
VALUES (@item_kind, @item_id, @allow_json, @reason, @created_at, @expires_at)
ON CONFLICT (item_kind, item_id) DO UPDATE SET allow_json = excluded.allow_json, reason = excluded.reason,
    created_at = excluded.created_at, expires_at = excluded.expires_at;

-- name: GetProfileOverride :one
SELECT * FROM profile_overrides WHERE item_kind = ? AND item_id = ?;

-- name: DeleteProfileOverride :exec
DELETE FROM profile_overrides WHERE item_kind = ? AND item_id = ?;

-- name: ListProfileOverrides :many
SELECT * FROM profile_overrides ORDER BY id;

-- Storm warnings

-- name: UpsertStormWarning :one
INSERT INTO storm_warnings (key, rule, item_kind, item_id, severity, status, due_at, data_json, created_at, updated_at)
VALUES (@key, @rule, @item_kind, @item_id, @severity, 'open', @due_at, @data_json, @now, @now)
ON CONFLICT (key) DO UPDATE SET severity = excluded.severity, due_at = excluded.due_at, data_json = excluded.data_json,
    updated_at = excluded.updated_at,
    status = CASE WHEN storm_warnings.status = 'cleared' THEN 'open' ELSE storm_warnings.status END
RETURNING *;

-- name: GetStormWarning :one
SELECT * FROM storm_warnings WHERE id = ?;

-- name: ListStormWarnings :many
SELECT * FROM storm_warnings WHERE status != 'cleared' ORDER BY due_at, id;

-- name: ListAllStormWarnings :many
SELECT * FROM storm_warnings ORDER BY due_at, id;

-- name: SetStormStatus :exec
UPDATE storm_warnings SET status = @status, undo_json = @undo_json, fixed_at = @fixed_at, snoozed_until = 0, updated_at = @now WHERE id = @id;

-- name: SnoozeStormWarning :exec
UPDATE storm_warnings SET status = 'dismissed', undo_json = @undo_json, fixed_at = @now, snoozed_until = @snoozed_until, updated_at = @now
WHERE id = @id;

-- name: WakeSnoozedStormWarnings :many
UPDATE storm_warnings SET status = 'open', snoozed_until = 0, undo_json = '', fixed_at = 0, updated_at = @now
WHERE status = 'dismissed' AND snoozed_until > 0 AND snoozed_until <= @now
RETURNING *;

-- name: ClearStormWarning :exec
UPDATE storm_warnings SET status = 'cleared', updated_at = @now WHERE id = @id AND status IN ('open', 'dismissed');

-- name: DeleteOldStormWarnings :exec
DELETE FROM storm_warnings WHERE due_at < @before;

-- name: GetStormWarningByKey :one
SELECT * FROM storm_warnings WHERE key = ?;

-- name: SetSeriesTMDB :exec
UPDATE series SET tmdb_id = @tmdb_id WHERE id = @id;

-- name: SetSeriesZone :exec
UPDATE series SET timezone = @timezone WHERE id = @id;

-- name: EpisodePressure :one
-- Monitored, aired episodes of monitored series and how many are on disk
-- (the Overview's barometer; phase 9 replaced a per-series loop).
SELECT count(*) AS monitored,
       CAST(coalesce(sum(CASE WHEN e.file_id IS NOT NULL THEN 1 ELSE 0 END), 0) AS INTEGER) AS on_disk
FROM episodes e JOIN series s ON s.id = e.series_id
WHERE s.monitored = 1 AND e.monitored = 1 AND e.season_number > 0 AND e.air_date_utc > 0 AND e.air_date_utc <= @now;

-- name: MarkRenumberedFile :exec
-- An episode file whose episode TMDB renumbered: its name still says the
-- old number until it's renamed (migration 00037).
INSERT INTO renumbered_files (media_file_id, marked_at) VALUES (@media_file_id, @now)
ON CONFLICT (media_file_id) DO NOTHING;

-- name: ListRenumberedFiles :many
-- A series' episode files marked as renumbered.
SELECT DISTINCT rf.media_file_id FROM renumbered_files rf
JOIN episodes e ON e.file_id = rf.media_file_id
WHERE e.series_id = ?
ORDER BY rf.media_file_id;

-- name: ClearRenumberedFile :exec
DELETE FROM renumbered_files WHERE media_file_id = ?;
