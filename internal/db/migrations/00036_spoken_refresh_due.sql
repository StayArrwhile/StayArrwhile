-- v0.4.4 · field notes item 181a (174's gap): titles from before this
-- release have no spoken languages (migration 00035) until a metadata
-- refresh, and until then an English profile takes untagged releases of a
-- film really in another language, each held by the import's audio check
-- and, in Automatic, blocklisted and searched again: a download each time.
-- So an upgraded library is refreshed once at its next start
-- (App.QueueSpokenRefreshOnce), rather than at the nightly refresh.
--
-- This marks that refresh due, and only where it is: a library that had
-- titles when it was upgraded. A new install, or a library seeded after
-- its migrations (the e2e lanes), is never marked.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
INSERT INTO settings (key, value_json, updated_at)
SELECT 'metadata.spoken_refresh_due', 'true', CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)
WHERE EXISTS (SELECT 1 FROM films WHERE spoken_languages_json = '')
   OR EXISTS (SELECT 1 FROM series WHERE spoken_languages_json = '');

-- +goose Down
DELETE FROM settings WHERE key = 'metadata.spoken_refresh_due';
