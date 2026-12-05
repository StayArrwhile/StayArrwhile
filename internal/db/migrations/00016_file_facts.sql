-- v0.3.2 · The file facts ("your copy", F25 phase 2): when StayArrwhile last
-- read a film or episode file itself (ffprobe), what the file was then, and
-- why a read failed.
-- Forward-only: never edit this file once released; add a new migration instead.
--
-- The facts themselves stay in mediainfo_json, in one shape from now on
-- (internal/mediainfo). These columns are the bookkeeping of the "Read file
-- details" job, so it can carry on where it stopped after a restart, skip a
-- file that hasn't changed since its last read (size and modified time),
-- and not try a broken file for ever:
--
--   probed_at    when the file was last read, Unix ms (0 = never)
--   probe_size   the file's size at that read
--   probe_mtime  the file's modified time at that read, Unix ms
--   probe_error  why that read failed, in plain words ('' = it worked)
--   probe_tries  how many reads in a row have failed (0 after one works)
--
-- Every row starts unread (0, 0, 0, '', 0): rows the subtitle service or
-- the Radarr import filled keep their mediainfo_json as it is, and the job
-- reads their files in its own time. Nothing here touches a media file.

-- +goose Up
ALTER TABLE media_files ADD COLUMN probed_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_files ADD COLUMN probe_size INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_files ADD COLUMN probe_mtime INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_files ADD COLUMN probe_error TEXT NOT NULL DEFAULT '';
ALTER TABLE media_files ADD COLUMN probe_tries INTEGER NOT NULL DEFAULT 0;
CREATE INDEX media_files_probe ON media_files (kind, probed_at, probe_error);

-- +goose Down
DROP INDEX media_files_probe;
ALTER TABLE media_files DROP COLUMN probe_tries;
ALTER TABLE media_files DROP COLUMN probe_error;
ALTER TABLE media_files DROP COLUMN probe_mtime;
ALTER TABLE media_files DROP COLUMN probe_size;
ALTER TABLE media_files DROP COLUMN probed_at;
