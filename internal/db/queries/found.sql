-- Found on disk (v0.4.1, item 97).

-- name: ListOwnedPaths :many
-- Every folder a library title owns, and every file the library knows.
SELECT path FROM films UNION ALL SELECT path FROM series UNION ALL SELECT path FROM artists
UNION ALL SELECT path FROM media_files;

-- name: UpsertFound :one
INSERT INTO found_on_disk (kind, root_folder_id, path, loose, name, title, year, quality_id, size, files, video_path, found_at, seen_at)
VALUES (@kind, @root_folder_id, @path, @loose, @name, @title, @year, @quality_id, @size, @files, @video_path, @now, @now)
ON CONFLICT (path) DO UPDATE SET seen_at = excluded.seen_at, size = excluded.size, files = excluded.files,
    video_path = excluded.video_path, quality_id = excluded.quality_id
RETURNING *;

-- name: SetFoundMatch :exec
UPDATE found_on_disk SET match_tmdb_id = @tmdb_id, match_title = @title, match_year = @year, match_poster = @poster,
    confidence = @confidence, note = @note WHERE id = @id;

-- A music folder's reading, fresh at every scan (item 155): an album
-- folder's title is its artist, as the tags name them, and its note says
-- it is an album.
-- name: SetFoundGuess :exec
UPDATE found_on_disk SET title = @title, year = @year, note = @note WHERE id = @id;

-- name: SetFoundStatus :exec
UPDATE found_on_disk SET status = @status WHERE id = @id;

-- name: GetFound :one
SELECT * FROM found_on_disk WHERE id = ?;

-- name: ListFound :many
SELECT * FROM found_on_disk ORDER BY kind, name COLLATE NOCASE;

-- name: FoundForTitle :many
SELECT * FROM found_on_disk WHERE kind = @kind AND match_tmdb_id = @tmdb_id AND status = 'new' ORDER BY confidence DESC;

-- name: CountFoundNew :one
SELECT count(*) FROM found_on_disk WHERE status = 'new';

-- name: DeleteFound :exec
DELETE FROM found_on_disk WHERE id = ?;

-- name: DeleteFoundNotSeen :execrows
-- Gone from a root folder that was read this scan.
DELETE FROM found_on_disk WHERE root_folder_id = @root_folder_id AND seen_at < @before;

-- name: SetFilmPath :exec
UPDATE films SET path = @path WHERE id = @id;

-- name: ListFoundForRoot :many
SELECT * FROM found_on_disk WHERE root_folder_id = ? AND status = 'new' AND loose = 0 ORDER BY name COLLATE NOCASE;
