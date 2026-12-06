-- The music inbox (migration 00038).

-- name: UpsertInboxUnit :one
-- A look found it: new, or seen again. A unit whose files changed since
-- (its stamp) is looked at again, unless it is being filed, was filed, is
-- being undone, failed (its journal says where files it couldn't put back
-- are) or is ignored.
INSERT INTO music_inbox (root_folder_id, unit_key, path, name, loose, files, size, stamp, found_at, seen_at)
VALUES (@root_folder_id, @unit_key, @path, @name, @loose, @files, @size, @stamp, @now, @now)
ON CONFLICT (unit_key) DO UPDATE SET
    seen_at = excluded.seen_at, path = excluded.path, name = excluded.name, loose = excluded.loose,
    files = excluded.files, size = excluded.size,
    state = CASE WHEN music_inbox.stamp <> excluded.stamp AND music_inbox.state NOT IN ('filing', 'filed', 'undoing', 'failed', 'ignored')
                 THEN 'new' ELSE music_inbox.state END,
    stamp = CASE WHEN music_inbox.state IN ('filing', 'filed', 'undoing', 'failed') THEN music_inbox.stamp ELSE excluded.stamp END
RETURNING *;

-- name: SetInboxVerdict :execrows
-- What a look found, only while the unit is still new or waiting: one the
-- owner ignored (or changed) meanwhile keeps the owner's word.
UPDATE music_inbox SET state = @state, note = @note, artist = @artist, album = @album, year = @year, found_from = @found_from,
    guesses_json = @guesses_json, plan_json = @plan_json, looked_at = @now
WHERE id = @id AND state IN ('new', 'waiting');

-- name: SetInboxState :exec
UPDATE music_inbox SET state = @state, note = @note WHERE id = @id;

-- name: GetInboxUnit :one
SELECT * FROM music_inbox WHERE id = ?;

-- name: ListInbox :many
SELECT * FROM music_inbox ORDER BY root_folder_id, name COLLATE NOCASE, id;

-- name: DeleteInboxNotSeen :execrows
-- Gone from an inbox that was read this look. A unit being filed, filed
-- (kept for its Undo), being undone or failed (its journal names files of
-- it elsewhere) stays.
DELETE FROM music_inbox
WHERE root_folder_id = @root_folder_id AND seen_at < @before AND state NOT IN ('filing', 'filed', 'undoing', 'failed');

-- name: SetInboxJournal :exec
-- A filing's state with its journal: every old and new path, saved before
-- the first file moves.
UPDATE music_inbox SET state = @state, note = @note, plan_json = @plan_json WHERE id = @id;

-- name: SetInboxJournalIf :execrows
-- The same, only while the unit is still in the state it was read in: an
-- Undo that finished meanwhile is never turned back into "filed".
UPDATE music_inbox SET state = @state, note = @note, plan_json = @plan_json WHERE id = @id AND state = @was;

-- name: ListInboxInState :many
SELECT * FROM music_inbox WHERE state = ? ORDER BY id;

-- name: SetInboxStateIf :execrows
-- Only while it is still in the state it was read in: a filing that
-- finished meanwhile is never undone by a stale answer.
UPDATE music_inbox SET state = @state, note = @note WHERE id = @id AND state = @was;

-- name: ClaimInboxFiling :execrows
-- One filing at a time: it goes ahead only while the unit is still a
-- match to file and its files are still as the look read them.
UPDATE music_inbox SET state = 'filing', note = @note
WHERE id = @id AND state IN ('sure', 'unsure') AND stamp = @stamp;

-- name: ClaimInboxUndo :execrows
-- One Undo at a time, and only of a filed unit. It takes its key back
-- while no unit dropped since has it, so a look while its files come back
-- sees them as this unit, being undone, never as an album of their own.
UPDATE music_inbox SET state = 'undoing', note = @note,
    unit_key = CASE WHEN EXISTS (SELECT 1 FROM music_inbox AS o WHERE o.unit_key = @unit_key AND o.id <> @id)
                    THEN music_inbox.unit_key ELSE @unit_key END
WHERE id = @id AND state = 'filed';

-- name: SetInboxUnitKey :execrows
-- A filed unit gives its key up, so an album dropped again under the same
-- name is a unit of its own; an Undo takes it back while it is free.
UPDATE music_inbox SET unit_key = @unit_key
WHERE music_inbox.id = @id
    AND NOT EXISTS (SELECT 1 FROM music_inbox AS o WHERE o.unit_key = @unit_key AND o.id <> @id);

-- name: CountAlbumRecordedFiles :one
-- The track files recorded against an album, joined to its tracks or not
-- yet (an artist's refresh joins a filing's files to their tracks later).
SELECT count(*) FROM media_files WHERE kind = 'track' AND item_id = @album_id;

-- name: SetInboxSeen :exec
-- A unit leaving filing, filed or undoing counts as seen now, so a look
-- under way never forgets it.
UPDATE music_inbox SET seen_at = @now WHERE id = @id;

-- name: TakeInboxKeyFrom :execrows
-- An undone unit takes its key back from a unit a look made of what its
-- filing left in the folder (a file matching no track, one that couldn't
-- be read): that one goes, as the undone unit is that folder again. Never
-- from a unit being filed, filed, being undone or failed.
DELETE FROM music_inbox
WHERE unit_key = @unit_key AND id <> @id AND state NOT IN ('filing', 'filed', 'undoing', 'failed');

-- name: SetInboxStamp :exec
-- The unit's files as they are now, so a look doesn't take them for a
-- change.
UPDATE music_inbox SET stamp = @stamp WHERE id = @id;
