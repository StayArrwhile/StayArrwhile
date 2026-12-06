-- Episodes TMDB renumbered (migration 00043): the files whose names still
-- say their old numbers, and the episodes that can't follow yet.

-- name: MarkRenumberedFile :exec
-- An episode file whose episodes TMDB renumbered. Marked again (they moved
-- again), it keeps the numbers its name says and its time starts again.
INSERT INTO renumbered_files (media_file_id, marked_at, named_json) VALUES (@media_file_id, @now, @named_json)
ON CONFLICT (media_file_id) DO UPDATE SET marked_at = excluded.marked_at;

-- name: ListRenumberedFiles :many
-- A series' episode files marked as renumbered.
SELECT * FROM renumbered_files
WHERE media_file_id IN (SELECT e.file_id FROM episodes e WHERE e.series_id = @series_id AND e.file_id IS NOT NULL)
ORDER BY media_file_id;

-- name: GetRenumberedFile :one
SELECT * FROM renumbered_files WHERE media_file_id = ?;

-- name: SetRenumberedRenaming :exec
-- Where a marked file is going ('' once its new name is recorded, or it
-- went back).
UPDATE renumbered_files SET renaming_to = @renaming_to WHERE media_file_id = @media_file_id;

-- name: SetRenumberedProblem :exec
UPDATE renumbered_files SET problem = @problem, problem_at = @at WHERE media_file_id = @media_file_id;

-- name: ClearRenumberedFile :exec
DELETE FROM renumbered_files WHERE media_file_id = ?;

-- name: ListRenumberedProblems :many
-- Marked files the last try left under their old names, with why, for the
-- System screen: their series, and the episodes they hold.
SELECT rf.media_file_id, rf.problem, rf.problem_at, s.id AS series_id, s.title AS series_title
FROM renumbered_files rf
JOIN media_files mf ON mf.id = rf.media_file_id AND mf.kind = 'episode'
JOIN series s ON s.id = mf.item_id
WHERE rf.problem != ''
ORDER BY s.sort_title, rf.problem_at DESC;

-- name: EpisodeQueued :one
-- Whether a download in the queue or in Needs you is for this episode,
-- alone or in a pack (as ListWantedEpisodes leaves them out).
SELECT count(*) FROM downloads x
WHERE x.status IN ('queued', 'downloading', 'paused', 'completed', 'importing', 'blocked')
  AND ((x.item_kind = 'episode' AND x.item_id = @episode_id)
    OR (x.item_kind = 'series' AND x.item_id = @series_id AND EXISTS (SELECT 1 FROM json_each(x.item_ids_json) j WHERE j.value = @episode_id)));

-- name: CountRenumberHeld :one
SELECT count(*) FROM renumber_held WHERE series_id = ?;

-- name: ClearRenumberHeld :exec
DELETE FROM renumber_held WHERE series_id = ?;

-- name: HoldRenumbered :exec
INSERT INTO renumber_held (episode_id, series_id, problem, at) VALUES (@episode_id, @series_id, @problem, @at)
ON CONFLICT (episode_id) DO UPDATE SET problem = excluded.problem, at = excluded.at;

-- name: ListRenumberHeld :many
-- Episodes TMDB renumbered that can't follow yet, for the System screen.
SELECT h.episode_id, h.problem, h.at, s.id AS series_id, s.title AS series_title
FROM renumber_held h JOIN series s ON s.id = h.series_id
ORDER BY s.sort_title, h.at DESC;

-- name: DeleteEpisodeWithoutFile :execrows
-- A row TMDB no longer lists, giving its place to an episode TMDB moved
-- there: only while it still holds no file (an import may have finished
-- since the refresh looked).
DELETE FROM episodes WHERE id = ? AND file_id IS NULL;

-- name: FindSeriesFileFolded :one
-- A series' episode file at a path, ignoring case, as the disks and shares
-- libraries sit on do ("season 01" on record, "Season 01" by the pattern).
SELECT * FROM media_files
WHERE kind = 'episode' AND item_id = @series_id AND lower(path) = lower(@path)
ORDER BY id LIMIT 1;
