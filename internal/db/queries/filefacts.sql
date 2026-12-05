-- The file facts (v0.3.2): what a film or episode file is, read from the
-- file itself. See internal/mediainfo and internal/filefacts.

-- name: SetFileFacts :exec
-- The one place mediainfo_json is written for a file that is already in the
-- library, with the bookkeeping of the read that produced it.
UPDATE media_files SET mediainfo_json = @mediainfo_json, probed_at = @probed_at, probe_size = @probe_size,
    probe_mtime = @probe_mtime, probe_error = @probe_error, probe_tries = @probe_tries
WHERE id = @id;

-- name: ListVideoFilesAfter :many
-- Film and episode files in id order, a page at a time, for "Read file details".
SELECT id, kind, path, probed_at, probe_size, probe_mtime, probe_error, probe_tries
FROM media_files
WHERE kind IN ('film', 'episode') AND id > @after
ORDER BY id LIMIT @lim;

-- name: CountFileFacts :one
-- How many film and episode files there are, how many have been read, and
-- how many couldn't be.
SELECT COUNT(*) AS total,
    CAST(COALESCE(SUM(CASE WHEN probed_at > 0 AND probe_error = '' THEN 1 ELSE 0 END), 0) AS INTEGER) AS read_ok,
    CAST(COALESCE(SUM(CASE WHEN probed_at > 0 AND probe_error <> '' THEN 1 ELSE 0 END), 0) AS INTEGER) AS failed
FROM media_files
WHERE kind IN ('film', 'episode');

-- "Your copy": what goes with a file.

-- name: ListSeriesSubtitleFiles :many
-- Every subtitle of every episode file of a series (embedded tracks,
-- sidecars and downloads), in one read.
SELECT sf.* FROM subtitle_files sf JOIN media_files mf ON mf.id = sf.media_file_id
WHERE mf.kind = 'episode' AND mf.item_id = @series_id
ORDER BY sf.media_file_id, sf.id;

-- name: ListItemGrabs :many
-- The releases grabbed for a film (newest first), with the indexer each came from.
SELECT source_title, CAST(COALESCE(json_extract(data_json, '$.indexer'), '') AS TEXT) AS indexer
FROM history
WHERE item_kind = @item_kind AND item_id = @item_id AND event = 'grabbed'
ORDER BY at DESC, id DESC;

-- name: ListSeriesGrabs :many
-- The releases grabbed for a series' episodes (newest first), with the indexer each came from.
SELECT source_title, CAST(COALESCE(json_extract(data_json, '$.indexer'), '') AS TEXT) AS indexer
FROM history
WHERE series_id = @series_id AND event = 'grabbed'
ORDER BY at DESC, id DESC;

-- name: MigratedAt :one
-- When the import from Radarr or Sonarr brought an item over (0 = it didn't).
SELECT CAST(COALESCE(MAX(MAX(at, consumed_at)), 0) AS INTEGER) FROM migrate_items
WHERE app = @app AND kind = @kind AND target_id = @target_id AND outcome IN ('imported', 'carried');
