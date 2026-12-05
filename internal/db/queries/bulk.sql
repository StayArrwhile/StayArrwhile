-- Bulk changes (v0.4.1, F29): select many titles and change them together.

-- name: ListFilmBulkRows :many
SELECT f.id, f.title, f.year, f.profile_id, f.monitored, CAST(coalesce(mf.size, 0) AS INTEGER) AS file_size, f.path, f.root_folder_id
FROM films f LEFT JOIN media_files mf ON mf.id = f.file_id
ORDER BY f.sort_title, f.id;

-- name: ListSeriesBulkRows :many
SELECT s.id, s.title, s.year, s.profile_id, s.monitored, s.path, s.root_folder_id,
    CAST(coalesce((SELECT sum(mf.size) FROM media_files mf WHERE mf.id IN (SELECT e.file_id FROM episodes e WHERE e.series_id = s.id)), 0) AS INTEGER) AS file_size
FROM series s ORDER BY s.sort_title, s.id;

-- name: ListArtistBulkRows :many
SELECT ar.id, ar.name, ar.profile_id, ar.monitored, ar.path, ar.root_folder_id,
    CAST(coalesce((SELECT sum(mf.size) FROM media_files mf WHERE mf.id IN (SELECT t.file_id FROM tracks t JOIN albums a ON a.id = t.album_id WHERE a.artist_id = ar.id)), 0) AS INTEGER) AS file_size
FROM artists ar ORDER BY ar.sort_name, ar.id;

-- name: SetFilmProfileBulk :exec
UPDATE films SET profile_id = @profile_id WHERE id = @id;

-- name: SetSeriesProfileBulk :exec
UPDATE series SET profile_id = @profile_id WHERE id = @id;

-- name: SetArtistProfileBulk :exec
UPDATE artists SET profile_id = @profile_id WHERE id = @id;

-- name: SetFilmMonitoredBulk :exec
UPDATE films SET monitored = @monitored WHERE id = @id;

-- name: SetSeriesMonitoredBulk :exec
UPDATE series SET monitored = @monitored WHERE id = @id;

-- name: SetArtistMonitoredBulk :exec
UPDATE artists SET monitored = @monitored WHERE id = @id;

-- name: ResetFilmLastSearch :exec
-- First in line for the next upgrade search (after a profile change).
UPDATE films SET last_search_at = 0 WHERE id = ?;

-- Moving titles to another root folder (item 104): the title points at
-- its new folder, and every file under the old one at the same place
-- under the new, in one transaction once the files are there.

-- name: SetFilmFolder :execrows
UPDATE films SET root_folder_id = @root_folder_id, path = @path WHERE id = @id;

-- name: SetSeriesFolder :execrows
UPDATE series SET root_folder_id = @root_folder_id, path = @path WHERE id = @id;

-- name: SetArtistFolder :execrows
UPDATE artists SET root_folder_id = @root_folder_id, path = @path WHERE id = @id;

-- name: MoveMediaFilePaths :exec
-- Points the file records under @old_dir at @new_dir (item 104). "Under"
-- is the range from "old/" to "old0" ('0' follows '/'), which the path
-- index serves: every path that starts with "old/" and no other.
UPDATE media_files SET path = CAST(@new_dir AS TEXT) || substr(path, length(CAST(@old_dir AS TEXT)) + 1)
WHERE path > CAST(@old_dir AS TEXT) || '/' AND path < CAST(@old_dir AS TEXT) || '0';

-- name: MoveSubtitleFilePaths :exec
-- The subtitle files under @old_dir, found through their video's record:
-- run it before MoveMediaFilePaths, while the videos still have the old
-- paths.
UPDATE subtitle_files SET path = CAST(@new_dir AS TEXT) || substr(path, length(CAST(@old_dir AS TEXT)) + 1)
WHERE media_file_id IN (SELECT id FROM media_files WHERE path > CAST(@old_dir AS TEXT) || '/' AND path < CAST(@old_dir AS TEXT) || '0')
  AND path > CAST(@old_dir AS TEXT) || '/' AND path < CAST(@old_dir AS TEXT) || '0';

-- name: HasMediaFilesUnder :one
-- Whether any file record is under @dir (item 156 M-1): a title whose
-- folder isn't there but has records here is on a disk or share that
-- isn't mounted, and is never pointed anywhere else.
SELECT EXISTS (SELECT 1 FROM media_files WHERE path > CAST(@dir AS TEXT) || '/' AND path < CAST(@dir AS TEXT) || '0');
