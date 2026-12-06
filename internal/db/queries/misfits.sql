-- name: ListFilesForFit :many
-- Every film and episode file with what its score and the fit check read:
-- its title and the title's profile, the runtime it is held to (a film's;
-- an episode file's episodes' together, each the episode's own runtime or
-- else the series', as library.EpisodesRuntime adds them) and the duration
-- read from the file itself (seconds, 0 = not read). GetFileForFit and
-- ListSeriesFilesForFit are the same for one file and one series, by key.
SELECT mf.id, mf.kind, mf.path, mf.scene_name, mf.quality_id, mf.languages_json, mf.size, mf.cf_score,
       f.id AS title_id, f.profile_id, f.original_language,
       f.runtime AS title_runtime, CAST(0 AS INTEGER) AS episodes_runtime, CAST(1 AS INTEGER) AS episodes,
       CAST(CASE WHEN json_valid(mf.mediainfo_json) THEN coalesce(json_extract(mf.mediainfo_json, '$.durationS'), 0) ELSE 0 END AS INTEGER) AS duration_s
FROM media_files mf JOIN films f ON f.file_id = mf.id
WHERE mf.kind = 'film'
UNION ALL
SELECT mf.id, mf.kind, mf.path, mf.scene_name, mf.quality_id, mf.languages_json, mf.size, mf.cf_score,
       s.id AS title_id, s.profile_id, s.original_language,
       s.runtime AS title_runtime,
       CAST((SELECT coalesce(sum(CASE WHEN e.runtime > 0 THEN e.runtime ELSE s.runtime END), 0) FROM episodes e WHERE e.file_id = mf.id) AS INTEGER) AS episodes_runtime,
       CAST((SELECT count(*) FROM episodes e WHERE e.file_id = mf.id) AS INTEGER) AS episodes,
       CAST(CASE WHEN json_valid(mf.mediainfo_json) THEN coalesce(json_extract(mf.mediainfo_json, '$.durationS'), 0) ELSE 0 END AS INTEGER) AS duration_s
FROM media_files mf JOIN series s ON s.id = mf.item_id
WHERE mf.kind = 'episode';

-- name: GetFileForFit :many
SELECT mf.id, mf.kind, mf.path, mf.scene_name, mf.quality_id, mf.languages_json, mf.size, mf.cf_score,
       f.id AS title_id, f.profile_id, f.original_language,
       f.runtime AS title_runtime, CAST(0 AS INTEGER) AS episodes_runtime, CAST(1 AS INTEGER) AS episodes,
       CAST(CASE WHEN json_valid(mf.mediainfo_json) THEN coalesce(json_extract(mf.mediainfo_json, '$.durationS'), 0) ELSE 0 END AS INTEGER) AS duration_s
FROM media_files mf JOIN films f ON f.file_id = mf.id
WHERE mf.id = @file_id AND mf.kind = 'film'
UNION ALL
SELECT mf.id, mf.kind, mf.path, mf.scene_name, mf.quality_id, mf.languages_json, mf.size, mf.cf_score,
       s.id AS title_id, s.profile_id, s.original_language,
       s.runtime AS title_runtime,
       CAST((SELECT coalesce(sum(CASE WHEN e.runtime > 0 THEN e.runtime ELSE s.runtime END), 0) FROM episodes e WHERE e.file_id = mf.id) AS INTEGER) AS episodes_runtime,
       CAST((SELECT count(*) FROM episodes e WHERE e.file_id = mf.id) AS INTEGER) AS episodes,
       CAST(CASE WHEN json_valid(mf.mediainfo_json) THEN coalesce(json_extract(mf.mediainfo_json, '$.durationS'), 0) ELSE 0 END AS INTEGER) AS duration_s
FROM media_files mf JOIN series s ON s.id = mf.item_id
WHERE mf.id = @file_id AND mf.kind = 'episode';

-- name: ListSeriesFilesForFit :many
SELECT mf.id, mf.kind, mf.path, mf.scene_name, mf.quality_id, mf.languages_json, mf.size, mf.cf_score,
       s.id AS title_id, s.profile_id, s.original_language,
       s.runtime AS title_runtime,
       CAST((SELECT coalesce(sum(CASE WHEN e.runtime > 0 THEN e.runtime ELSE s.runtime END), 0) FROM episodes e WHERE e.file_id = mf.id) AS INTEGER) AS episodes_runtime,
       CAST((SELECT count(*) FROM episodes e WHERE e.file_id = mf.id) AS INTEGER) AS episodes,
       CAST(CASE WHEN json_valid(mf.mediainfo_json) THEN coalesce(json_extract(mf.mediainfo_json, '$.durationS'), 0) ELSE 0 END AS INTEGER) AS duration_s
FROM media_files mf JOIN series s ON s.id = mf.item_id
WHERE mf.kind = 'episode' AND mf.item_id = @series_id;

-- name: ListMisfits :many
SELECT file_id, reasons_json, kept FROM misfit_files;

-- name: GetMisfit :one
SELECT * FROM misfit_files WHERE file_id = ?;

-- name: UpsertMisfit :exec
-- A file found not to fit, as it goes in (the import). Kept stays once
-- set; a card's "Not now" holds while the reasons are the same ones.
INSERT INTO misfit_files (file_id, reasons_json, checked_at, kept)
VALUES (@file_id, @reasons_json, @checked_at, @kept)
ON CONFLICT (file_id) DO UPDATE SET
    asked_at = CASE WHEN misfit_files.reasons_json = excluded.reasons_json THEN misfit_files.asked_at ELSE 0 END,
    reasons_json = excluded.reasons_json, checked_at = excluded.checked_at,
    kept = max(misfit_files.kept, excluded.kept);

-- name: UpsertMisfitIf :execrows
-- The check's verdict for a file that doesn't fit, written only while the
-- row is still the file it read (an import may have replaced it since,
-- under the same id, or a person deleted it).
INSERT INTO misfit_files (file_id, reasons_json, checked_at, kept)
SELECT @file_id, @reasons_json, @checked_at, 0
WHERE EXISTS (SELECT 1 FROM media_files WHERE id = @file_id AND path = @path AND size = @size)
ON CONFLICT (file_id) DO UPDATE SET
    asked_at = CASE WHEN misfit_files.reasons_json = excluded.reasons_json THEN misfit_files.asked_at ELSE 0 END,
    reasons_json = excluded.reasons_json, checked_at = excluded.checked_at;

-- name: ClearKeptMisfitIf :execrows
-- A file the owner keeps that fits now, while the row is still the file
-- the check read: its reasons go, the row stays (with none), so the file is
-- still kept if they come back.
UPDATE misfit_files SET reasons_json = '[]', checked_at = @checked_at
WHERE file_id = @file_id AND kept = 1 AND reasons_json <> '[]'
  AND EXISTS (SELECT 1 FROM media_files WHERE id = @file_id AND path = @path AND size = @size);

-- name: DeleteMisfitIf :execrows
-- A file that fits now, while the row is still the file the check read.
DELETE FROM misfit_files
WHERE file_id = @file_id AND kept = 0
  AND EXISTS (SELECT 1 FROM media_files WHERE id = @file_id AND path = @path AND size = @size);

-- name: UpdateMediaFileScoreIf :execrows
-- A file's new score, while the row is still the file it was worked out for.
UPDATE media_files SET cf_score = @cf_score WHERE id = @id AND path = @path AND size = @size;

-- name: SeriesMisfitCounts :many
-- How many episodes of each series have a file that doesn't fit.
SELECT e.series_id, count(*) AS n
FROM episodes e JOIN misfit_files mi ON mi.file_id = e.file_id
WHERE mi.reasons_json <> '[]'
GROUP BY e.series_id;

-- name: ListSeriesMisfits :many
-- A series' episodes whose file doesn't fit, with the verdict.
SELECT e.id AS episode_id, mi.file_id, mi.reasons_json, mi.checked_at, mi.kept, mi.searched_at, mi.search_note
FROM episodes e JOIN misfit_files mi ON mi.file_id = e.file_id
WHERE e.series_id = ? AND mi.reasons_json <> '[]';

-- name: ListMisfitDetails :many
-- Every file that doesn't fit, with its title and what has been done about
-- it: the Needs you card, Select mode and the replace job read it.
SELECT mi.file_id, mi.reasons_json, mi.checked_at, mi.asked_at, mi.kept, mi.searched_at, mi.search_note, mi.replace_wanted,
       mf.kind, mf.size, mf.scene_name, mf.quality_id, mf.item_id,
       CAST(coalesce(f.id, 0) AS INTEGER) AS film_id,
       CAST(coalesce(f.title, s.title, '') AS TEXT) AS title,
       CAST(coalesce(f.year, s.year, 0) AS INTEGER) AS year,
       CAST(coalesce(f.monitored, s.monitored, 0) AS INTEGER) AS monitored,
       CAST(coalesce(f.profile_id, s.profile_id, 0) AS INTEGER) AS profile_id,
       CAST(EXISTS (SELECT 1 FROM fit_replaced fr WHERE fr.file_id = mi.file_id) AS INTEGER) AS came_by_replace
FROM misfit_files mi
JOIN media_files mf ON mf.id = mi.file_id
LEFT JOIN films f ON mf.kind = 'film' AND f.file_id = mf.id
LEFT JOIN series s ON mf.kind = 'episode' AND s.id = mf.item_id
WHERE mi.reasons_json <> '[]'
ORDER BY mi.checked_at, mi.file_id;

-- name: SetMisfitKept :execrows
UPDATE misfit_files SET kept = @kept, replace_wanted = 0 WHERE file_id = @file_id;

-- name: SetMisfitAsked :execrows
UPDATE misfit_files SET asked_at = @asked_at WHERE file_id = @file_id;

-- name: SetReplaceWanted :execrows
-- A person asked for the file to be replaced (2: a lower quality too).
UPDATE misfit_files SET replace_wanted = @replace_wanted WHERE file_id = @file_id AND kept = 0;

-- name: SetMisfitSearched :execrows
-- A search for a copy that fits ran: when, and why it took nothing ('' when
-- it took one). It is no longer wanted either way.
UPDATE misfit_files SET searched_at = @searched_at, search_note = @search_note, replace_wanted = 0 WHERE file_id = @file_id;

-- name: AddFitReplaced :exec
INSERT INTO fit_replaced (file_id, item_kind, item_id, replaced_at, from_release, from_reasons_json)
VALUES (@file_id, @item_kind, @item_id, @replaced_at, @from_release, @from_reasons_json)
ON CONFLICT (file_id) DO NOTHING;

-- name: LatestFitReplaced :one
SELECT * FROM fit_replaced WHERE item_kind = @item_kind AND item_id = @item_id ORDER BY replaced_at DESC, file_id DESC LIMIT 1;

-- name: CountReplacesInFlight :one
-- Downloads grabbed to replace a file that doesn't fit, still on their way.
SELECT count(*) FROM downloads
WHERE status IN ('queued', 'downloading', 'paused', 'completed', 'importing')
  AND json_valid(release_json) AND json_extract(release_json, '$.replace') = 1;
