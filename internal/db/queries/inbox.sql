-- The music inbox (migration 00038).

-- name: UpsertInboxUnit :one
-- A look found it: new, or seen again. A unit whose files changed since
-- (its stamp) is looked at again, unless it is being filed, was filed or
-- is ignored.
INSERT INTO music_inbox (root_folder_id, unit_key, path, name, loose, files, size, stamp, found_at, seen_at)
VALUES (@root_folder_id, @unit_key, @path, @name, @loose, @files, @size, @stamp, @now, @now)
ON CONFLICT (unit_key) DO UPDATE SET
    seen_at = excluded.seen_at, path = excluded.path, name = excluded.name, loose = excluded.loose,
    files = excluded.files, size = excluded.size,
    state = CASE WHEN music_inbox.stamp <> excluded.stamp AND music_inbox.state NOT IN ('filing', 'filed', 'ignored')
                 THEN 'new' ELSE music_inbox.state END,
    stamp = CASE WHEN music_inbox.state IN ('filing', 'filed') THEN music_inbox.stamp ELSE excluded.stamp END
RETURNING *;

-- name: SetInboxVerdict :exec
UPDATE music_inbox SET state = @state, note = @note, artist = @artist, album = @album, year = @year, found_from = @found_from,
    guesses_json = @guesses_json, plan_json = @plan_json, looked_at = @now
WHERE id = @id;

-- name: SetInboxState :exec
UPDATE music_inbox SET state = @state, note = @note WHERE id = @id;

-- name: GetInboxUnit :one
SELECT * FROM music_inbox WHERE id = ?;

-- name: ListInbox :many
SELECT * FROM music_inbox ORDER BY root_folder_id, name COLLATE NOCASE, id;

-- name: DeleteInboxNotSeen :execrows
-- Gone from an inbox that was read this look. A unit being filed, or filed
-- (kept for its Undo), stays.
DELETE FROM music_inbox
WHERE root_folder_id = @root_folder_id AND seen_at < @before AND state NOT IN ('filing', 'filed');

-- name: SetInboxJournal :exec
-- A filing's state with its journal: every old and new path, saved before
-- the first file moves.
UPDATE music_inbox SET state = @state, note = @note, plan_json = @plan_json WHERE id = @id;

-- name: ListInboxInState :many
SELECT * FROM music_inbox WHERE state = ? ORDER BY id;

-- name: SetInboxStateIf :execrows
-- Only while it is still in the state it was read in: a filing that
-- finished meanwhile is never undone by a stale answer.
UPDATE music_inbox SET state = @state, note = @note WHERE id = @id AND state = @was;
