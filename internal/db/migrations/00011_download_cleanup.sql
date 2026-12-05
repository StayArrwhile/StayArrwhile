-- v0.1.3 · "Remove after import" clean-up (field notes item 14).
-- Forward-only: never edit this file once released; add a new migration instead.
--
-- A torrent that was still seeding when it was imported used to be skipped
-- for good. cleanup records what is left to do for an imported download:
--   ''        nothing (the client keeps it, or "Remove after import" is off)
--   'waiting' remove it from the client, with its files, once seeding stops
--   'removed' done (or the client no longer lists it)
--   'kept'    left alone for safety; cleanup_note says why

-- +goose Up
ALTER TABLE downloads ADD COLUMN cleanup TEXT NOT NULL DEFAULT ''
    CHECK (cleanup IN ('', 'waiting', 'removed', 'kept'));
ALTER TABLE downloads ADD COLUMN cleanup_note TEXT NOT NULL DEFAULT '';
CREATE INDEX downloads_cleanup ON downloads (cleanup) WHERE cleanup = 'waiting';

-- Downloads imported before this version, for clients with "Remove after
-- import" on, are looked at again: removed once their seeding stops, after
-- the same safety checks.
UPDATE downloads SET cleanup = 'waiting'
WHERE status = 'imported'
  AND client_id IN (SELECT id FROM download_clients WHERE remove_completed = 1);

-- +goose Down
DROP INDEX downloads_cleanup;
ALTER TABLE downloads DROP COLUMN cleanup_note;
ALTER TABLE downloads DROP COLUMN cleanup;
