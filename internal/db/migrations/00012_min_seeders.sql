-- v0.2.1 · Minimum seeders per quality profile (field notes item 24), and
-- the reason the last automatic search grabbed nothing, so Discover can
-- say "needs 20+ seeders".
-- Forward-only: never edit this file once released; add a new migration instead.
--
-- min_seeders 0 means the profile adds nothing: the indexer's and the
-- Media management minimums still apply. The v0.2.1 default profiles are
-- added by the app at start-up (library.Profiles.EnsureDefaults), by name,
-- once; existing profiles are never changed or removed here.

-- +goose Up
ALTER TABLE quality_profiles ADD COLUMN min_seeders INTEGER NOT NULL DEFAULT 0 CHECK (min_seeders >= 0);
ALTER TABLE films ADD COLUMN last_search_note TEXT NOT NULL DEFAULT '';
ALTER TABLE series ADD COLUMN last_search_note TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE series DROP COLUMN last_search_note;
ALTER TABLE films DROP COLUMN last_search_note;
ALTER TABLE quality_profiles DROP COLUMN min_seeders;
