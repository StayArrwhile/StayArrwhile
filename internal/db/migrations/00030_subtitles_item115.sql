-- v0.4.3 · Subtitles only for what you can't understand (field notes item
-- 115).
--
-- subtitle_files_look: Needs you lists unsynced subtitles and, now, ones
-- synced with a large shift (a problem on a synced row), newest first; the
-- index from 00010 covers only the unsynced ones.
--
-- subtitle_profiles.by_audio = 1 is the profile mode "Only what I can't
-- understand": forced is 'only', and a file whose speech isn't in one of
-- the profile's languages (its audio tracks, else TMDB's original
-- language) wants full subtitles instead. A column, not a new forced value:
-- changing forced's CHECK would mean rebuilding subtitle_profiles, which
-- subtitle_assignments cascades from.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
CREATE INDEX subtitle_files_look ON subtitle_files (updated_at)
    WHERE (sync = 'failed' OR (sync = 'synced' AND problem != '')) AND resolved = 0;
ALTER TABLE subtitle_profiles ADD COLUMN by_audio INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE subtitle_profiles DROP COLUMN by_audio;
DROP INDEX subtitle_files_look;
