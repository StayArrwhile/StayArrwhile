-- Phase 7 - Subtitles

-- Profiles

-- name: ListSubtitleProfiles :many
SELECT * FROM subtitle_profiles ORDER BY id;

-- name: GetSubtitleProfile :one
SELECT * FROM subtitle_profiles WHERE id = ?;

-- name: GetSubtitleProfileByName :one
SELECT * FROM subtitle_profiles WHERE name = ?;

-- name: CreateSubtitleProfile :one
INSERT INTO subtitle_profiles (name, languages_json, forced, by_audio, hearing_impaired, min_score, created_at, updated_at)
VALUES (@name, @languages_json, @forced, @by_audio, @hearing_impaired, @min_score, @now, @now)
RETURNING *;

-- name: UpdateSubtitleProfile :exec
UPDATE subtitle_profiles SET name = @name, languages_json = @languages_json, forced = @forced, by_audio = @by_audio,
    hearing_impaired = @hearing_impaired, min_score = @min_score, updated_at = @now
WHERE id = @id;

-- name: DeleteSubtitleProfile :exec
DELETE FROM subtitle_profiles WHERE id = ?;

-- name: CountSubtitleProfiles :one
SELECT count(*) FROM subtitle_profiles;

-- Assignments

-- name: GetSubtitleAssignment :one
SELECT * FROM subtitle_assignments WHERE target_kind = ? AND target_id = ?;

-- name: ListSubtitleAssignments :many
SELECT * FROM subtitle_assignments WHERE target_kind = ? ORDER BY target_id;

-- name: SetSubtitleAssignment :exec
INSERT INTO subtitle_assignments (target_kind, target_id, profile_id) VALUES (@target_kind, @target_id, @profile_id)
ON CONFLICT (target_kind, target_id) DO UPDATE SET profile_id = excluded.profile_id;

-- name: ClearSubtitleAssignment :exec
DELETE FROM subtitle_assignments WHERE target_kind = ? AND target_id = ?;

-- name: CountSubtitleAssignmentsForProfile :one
SELECT count(*) FROM subtitle_assignments WHERE profile_id = ?;

-- Subtitle files

-- name: ListSubtitleFiles :many
SELECT * FROM subtitle_files WHERE media_file_id = ? ORDER BY lang, forced, hi, source, id;

-- name: ListSubtitleFilesFor :many
SELECT * FROM subtitle_files WHERE media_file_id IN (sqlc.slice(ids)) ORDER BY media_file_id, lang, forced, hi, id;

-- name: GetSubtitleFile :one
SELECT * FROM subtitle_files WHERE id = ?;

-- name: UpsertSubtitleFile :one
INSERT INTO subtitle_files (media_file_id, lang, forced, hi, source, path, stream_index, codec, provider, provider_id,
    release_name, score, hash_match, sync, offset_ms, problem, resolved, added_at, updated_at)
VALUES (@media_file_id, @lang, @forced, @hi, @source, @path, @stream_index, @codec, @provider, @provider_id,
    @release_name, @score, @hash_match, @sync, @offset_ms, @problem, @resolved, @now, @now)
ON CONFLICT (media_file_id, source, path, stream_index) DO UPDATE SET
    lang = excluded.lang, forced = excluded.forced, hi = excluded.hi, codec = excluded.codec,
    provider = excluded.provider, provider_id = excluded.provider_id, release_name = excluded.release_name,
    score = excluded.score, hash_match = excluded.hash_match, sync = excluded.sync, offset_ms = excluded.offset_ms,
    problem = excluded.problem, resolved = excluded.resolved, updated_at = excluded.updated_at
RETURNING *;

-- name: SetSubtitleSync :exec
UPDATE subtitle_files SET sync = @sync, offset_ms = @offset_ms, problem = @problem, resolved = @resolved, updated_at = @now
WHERE id = @id;

-- name: SetSubtitleFileSource :exec
UPDATE subtitle_files SET source = @source, updated_at = @now WHERE id = @id;

-- name: DeleteSubtitleFile :exec
DELETE FROM subtitle_files WHERE id = ?;

-- Problems are counted the way Needs you lists them: only a file that
-- still belongs to a film or an episode (field notes item 129, R5-5).
-- Needs you also lists a subtitle synced with a large shift, for a look
-- (item 115); System health counts the unsynced ones.
-- name: ListSubtitleProblems :many
SELECT * FROM subtitle_files WHERE (sync = 'failed' OR (sync = 'synced' AND problem != '')) AND resolved = 0
  AND (EXISTS (SELECT 1 FROM films f WHERE f.file_id = subtitle_files.media_file_id)
    OR EXISTS (SELECT 1 FROM episodes e WHERE e.file_id = subtitle_files.media_file_id))
ORDER BY updated_at DESC LIMIT ?;

-- name: CountSubtitleProblems :one
SELECT count(*) FROM subtitle_files WHERE sync = 'failed' AND resolved = 0
  AND (EXISTS (SELECT 1 FROM films f WHERE f.file_id = subtitle_files.media_file_id)
    OR EXISTS (SELECT 1 FROM episodes e WHERE e.file_id = subtitle_files.media_file_id));

-- name: ListUpgradableSubtitles :many
-- Downloads that weren't a hash match, fetched since @since, oldest check first.
SELECT * FROM subtitle_files WHERE source = 'download' AND hash_match = 0 AND added_at >= @since
ORDER BY updated_at LIMIT @lim;

-- Searches

-- name: GetSubtitleSearch :one
SELECT * FROM subtitle_searches WHERE media_file_id = ? AND lang = ? AND forced = ?;

-- name: ListSubtitleSearchesFor :many
SELECT * FROM subtitle_searches WHERE media_file_id IN (sqlc.slice(ids));

-- name: RecordSubtitleSearch :exec
INSERT INTO subtitle_searches (media_file_id, lang, forced, searched_at, searches, result, detail, best_score)
VALUES (@media_file_id, @lang, @forced, @now, 1, @result, @detail, @best_score)
ON CONFLICT (media_file_id, lang, forced) DO UPDATE SET searched_at = excluded.searched_at,
    searches = subtitle_searches.searches + 1, result = excluded.result, detail = excluded.detail,
    best_score = excluded.best_score;

-- ResumeStoppedSubtitleSearches puts searches stopped after repeated
-- refusals back on the schedule (v0.4.0, item 68).
-- name: ResumeStoppedSubtitleSearches :execrows
UPDATE subtitle_searches SET result = 'failed', searched_at = 0 WHERE result = 'stopped';

-- name: ClearSubtitleSearch :exec
DELETE FROM subtitle_searches WHERE media_file_id = ? AND lang = ? AND forced = ?;

-- Blocklist

-- name: BlockSubtitle :exec
INSERT INTO subtitle_blocklist (media_file_id, provider, provider_id, reason, added_at)
VALUES (@media_file_id, @provider, @provider_id, @reason, @now)
ON CONFLICT (media_file_id, provider, provider_id) DO NOTHING;

-- name: ListSubtitleBlocklist :many
SELECT * FROM subtitle_blocklist WHERE media_file_id = ?;

-- Providers

-- name: GetSubtitleProvider :one
SELECT * FROM subtitle_providers WHERE name = ?;

-- name: ListSubtitleProviders :many
SELECT * FROM subtitle_providers ORDER BY priority, name;

-- name: SaveSubtitleProvider :exec
INSERT INTO subtitle_providers (name, enabled, settings_json, secret_ref, secret_last4, priority, updated_at)
VALUES (@name, @enabled, @settings_json, @secret_ref, @secret_last4, @priority, @now)
ON CONFLICT (name) DO UPDATE SET enabled = excluded.enabled, settings_json = excluded.settings_json,
    secret_ref = excluded.secret_ref, secret_last4 = excluded.secret_last4, priority = excluded.priority,
    updated_at = excluded.updated_at;

-- name: SetSubtitleProviderStatus :exec
UPDATE subtitle_providers SET status = @status, last_error = @last_error, checked_at = @now WHERE name = @name;

-- name: SetSubtitleProviderQuota :exec
UPDATE subtitle_providers SET quota_total = @quota_total, quota_remaining = @quota_remaining,
    quota_reset_at = @quota_reset_at, checked_at = @now WHERE name = @name;

-- name: CountSubtitleProviderDownload :exec
UPDATE subtitle_providers SET downloads = downloads + 1 WHERE name = ?;

-- name: DeleteSubtitleProvider :exec
DELETE FROM subtitle_providers WHERE name = ?;

-- Library files the subtitle search walks

-- name: ListFilmMediaFiles :many
-- Every film file with its film (for the scheduled search).
SELECT mf.id AS media_file_id, mf.path, mf.size, mf.release_group, mf.scene_name, mf.quality_id, mf.mediainfo_json,
    f.id AS film_id, f.profile_id, f.title, f.year, f.tmdb_id, f.imdb_id, f.path AS item_path, f.original_language
FROM media_files mf JOIN films f ON f.file_id = mf.id
WHERE mf.id > @after ORDER BY mf.id LIMIT @lim;

-- name: ListEpisodeMediaFiles :many
-- Every episode file with its series and first episode.
SELECT mf.id AS media_file_id, mf.path, mf.size, mf.release_group, mf.scene_name, mf.quality_id, mf.mediainfo_json,
    s.id AS series_id, s.profile_id, s.title, s.year, s.tmdb_id, s.imdb_id, s.path AS item_path, s.original_language,
    CAST(min(e.season_number) AS INTEGER) AS season_number, CAST(min(e.episode_number) AS INTEGER) AS episode_number,
    CAST(min(e.id) AS INTEGER) AS episode_id
FROM media_files mf JOIN episodes e ON e.file_id = mf.id JOIN series s ON s.id = e.series_id
WHERE mf.id > @after GROUP BY mf.id ORDER BY mf.id LIMIT @lim;

-- name: GetFilmFileRef :one
SELECT mf.id AS media_file_id, mf.path, mf.size, mf.release_group, mf.scene_name, mf.quality_id, mf.mediainfo_json,
    f.id AS film_id, f.profile_id, f.title, f.year, f.tmdb_id, f.imdb_id, f.path AS item_path, f.original_language
FROM media_files mf JOIN films f ON f.file_id = mf.id WHERE mf.id = @id;

-- name: GetEpisodeFileRef :one
SELECT mf.id AS media_file_id, mf.path, mf.size, mf.release_group, mf.scene_name, mf.quality_id, mf.mediainfo_json,
    s.id AS series_id, s.profile_id, s.title, s.year, s.tmdb_id, s.imdb_id, s.path AS item_path, s.original_language,
    CAST(min(e.season_number) AS INTEGER) AS season_number, CAST(min(e.episode_number) AS INTEGER) AS episode_number,
    CAST(min(e.id) AS INTEGER) AS episode_id
FROM media_files mf JOIN episodes e ON e.file_id = mf.id JOIN series s ON s.id = e.series_id
WHERE mf.id = @id GROUP BY mf.id;

-- name: ListSeriesMediaFileIDs :many
SELECT DISTINCT file_id FROM episodes WHERE series_id = ? AND file_id IS NOT NULL ORDER BY file_id;

-- name: FindMigratedTarget :one
-- What an item from an old app became (a Radarr film, a Sonarr series).
SELECT CAST(target_id AS INTEGER) FROM migrate_items
WHERE app = @app AND kind = @kind AND source_id = @source_id AND target_id IS NOT NULL
ORDER BY at DESC LIMIT 1;

-- name: CountFilmFiles :one
SELECT count(*) FROM films WHERE file_id IS NOT NULL;

-- name: CountEpisodeFiles :one
SELECT count(DISTINCT file_id) FROM episodes WHERE file_id IS NOT NULL;

-- name: RenameSubtitleFile :exec
-- A sidecar renamed with its video (an episode file TMDB renumbered).
UPDATE subtitle_files SET path = @new_path, updated_at = @now WHERE media_file_id = @media_file_id AND path = @old_path;
