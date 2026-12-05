-- v0.4.4 · field notes item 157 D-7: Lower the bar counted a title's wait
-- from when it was added, or aired, so a title that had only just lost its
-- file (deleted to fetch a better copy, or gone from disk) was lowered at
-- once, and a series' fallback took episodes that had waited no time.
-- missing_since is when a film, an episode or a track lost its file (ms;
-- 0: it never had one, or lost it before v0.4.4), and a wait counts from
-- the latest of added, aired and missing.
--
-- Triggers set it, so every way a file goes counts: the disk scan, an
-- owner's delete, and a media_files row deleted under an episode or a track
-- (ON DELETE SET NULL fires them too). They read SQLite's clock, which is
-- the box's own, as the app's is.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
ALTER TABLE films ADD COLUMN missing_since INTEGER NOT NULL DEFAULT 0;
ALTER TABLE episodes ADD COLUMN missing_since INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tracks ADD COLUMN missing_since INTEGER NOT NULL DEFAULT 0;

-- +goose StatementBegin
CREATE TRIGGER films_missing_since AFTER UPDATE OF file_id ON films
WHEN OLD.file_id IS NOT NULL AND NEW.file_id IS NULL
BEGIN
    UPDATE films SET missing_since = CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER) WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER episodes_missing_since AFTER UPDATE OF file_id ON episodes
WHEN OLD.file_id IS NOT NULL AND NEW.file_id IS NULL
BEGIN
    UPDATE episodes SET missing_since = CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER) WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER tracks_missing_since AFTER UPDATE OF file_id ON tracks
WHEN OLD.file_id IS NOT NULL AND NEW.file_id IS NULL
BEGIN
    UPDATE tracks SET missing_since = CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER) WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER tracks_missing_since;
DROP TRIGGER episodes_missing_since;
DROP TRIGGER films_missing_since;
ALTER TABLE tracks DROP COLUMN missing_since;
ALTER TABLE episodes DROP COLUMN missing_since;
ALTER TABLE films DROP COLUMN missing_since;
