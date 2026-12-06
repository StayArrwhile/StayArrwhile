-- name: ListFilesForFit :many
-- Every film and episode file (or the one file_id names) with what its
-- score and the fit check read: its title and the title's profile, the
-- runtime it is held to (a film's; an episode file's episodes' together,
-- each the episode's own runtime or else the series', as
-- library.EpisodesRuntime adds them) and the duration read from the file
-- itself (seconds, 0 = not read).
SELECT mf.id, mf.kind, mf.path, mf.scene_name, mf.quality_id, mf.languages_json, mf.size, mf.cf_score,
       f.id AS title_id, f.profile_id, f.original_language,
       f.runtime AS title_runtime, CAST(0 AS INTEGER) AS episodes_runtime, CAST(1 AS INTEGER) AS episodes,
       CAST(CASE WHEN json_valid(mf.mediainfo_json) THEN coalesce(json_extract(mf.mediainfo_json, '$.durationS'), 0) ELSE 0 END AS INTEGER) AS duration_s
FROM media_files mf JOIN films f ON f.file_id = mf.id
WHERE mf.kind = 'film' AND (CAST(@file_id AS INTEGER) = 0 OR mf.id = @file_id)
UNION ALL
SELECT mf.id, mf.kind, mf.path, mf.scene_name, mf.quality_id, mf.languages_json, mf.size, mf.cf_score,
       s.id AS title_id, s.profile_id, s.original_language,
       s.runtime AS title_runtime,
       CAST((SELECT coalesce(sum(CASE WHEN e.runtime > 0 THEN e.runtime ELSE s.runtime END), 0) FROM episodes e WHERE e.file_id = mf.id) AS INTEGER) AS episodes_runtime,
       CAST((SELECT count(*) FROM episodes e WHERE e.file_id = mf.id) AS INTEGER) AS episodes,
       CAST(CASE WHEN json_valid(mf.mediainfo_json) THEN coalesce(json_extract(mf.mediainfo_json, '$.durationS'), 0) ELSE 0 END AS INTEGER) AS duration_s
FROM media_files mf JOIN series s ON s.id = mf.item_id
WHERE mf.kind = 'episode' AND (CAST(@file_id AS INTEGER) = 0 OR mf.id = @file_id);

-- name: ListMisfits :many
SELECT file_id, reasons_json, kept FROM misfit_files;

-- name: GetMisfit :one
SELECT * FROM misfit_files WHERE file_id = ?;

-- name: UpsertMisfit :exec
-- A file found not to fit. Kept stays once set; a card's "Not now" holds
-- while the reasons are the same ones.
INSERT INTO misfit_files (file_id, reasons_json, checked_at, kept)
VALUES (@file_id, @reasons_json, @checked_at, @kept)
ON CONFLICT (file_id) DO UPDATE SET
    asked_at = CASE WHEN misfit_files.reasons_json = excluded.reasons_json THEN misfit_files.asked_at ELSE 0 END,
    reasons_json = excluded.reasons_json, checked_at = excluded.checked_at,
    kept = max(misfit_files.kept, excluded.kept);

-- name: DeleteMisfit :execrows
DELETE FROM misfit_files WHERE file_id = ?;

-- name: SeriesMisfitCounts :many
-- How many episodes of each series have a file that doesn't fit.
SELECT e.series_id, count(*) AS n
FROM episodes e JOIN misfit_files mi ON mi.file_id = e.file_id
GROUP BY e.series_id;

-- name: ListSeriesMisfits :many
-- A series' episodes whose file doesn't fit, with the verdict.
SELECT e.id AS episode_id, mi.file_id, mi.reasons_json, mi.checked_at, mi.kept, mi.searched_at, mi.search_note
FROM episodes e JOIN misfit_files mi ON mi.file_id = e.file_id
WHERE e.series_id = ?;
