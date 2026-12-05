-- Phase 9: indexes from the query-plan review (internal/db/plan_test.go).
-- Each one turns a full table scan on a hot or growing path into a search.

-- +goose Up
-- Profile and root-folder use counts (Profiles, Media management) and the
-- foreign-key checks when a profile or root folder is deleted.
CREATE INDEX films_profile ON films (profile_id);
CREATE INDEX films_root ON films (root_folder_id);
CREATE INDEX series_profile ON series (profile_id);
CREATE INDEX series_root ON series (root_folder_id);
CREATE INDEX series_imdb ON series (imdb_id);
CREATE INDEX artists_profile ON artists (profile_id);
CREATE INDEX artists_metadata_profile ON artists (metadata_profile_id);
CREATE INDEX artists_root ON artists (root_folder_id);
CREATE INDEX requests_profile ON requests (profile_id);
-- The Requests list, newest first.
CREATE INDEX requests_created ON requests (created_at, id);
-- Deleting a request or a user's open requests checks the watchlist ledger.
CREATE INDEX watchlist_items_request ON watchlist_items (request_id);
-- A household member's notifications (Account).
CREATE INDEX notify_outbox_user ON notify_outbox (user_id, id);
-- Settings · Blocklist, newest first.
CREATE INDEX blocklist_added ON blocklist (added_at);
-- System's "Running now" and jobs by status, newest first.
CREATE INDEX jobs_status_id ON jobs (status, id);
-- Subtitles kept unsynced (Activity's Needs you, the Overview).
CREATE INDEX subtitle_files_problems ON subtitle_files (updated_at) WHERE sync = 'failed' AND resolved = 0;

-- +goose Down
DROP INDEX subtitle_files_problems;
DROP INDEX jobs_status_id;
DROP INDEX blocklist_added;
DROP INDEX notify_outbox_user;
DROP INDEX watchlist_items_request;
DROP INDEX requests_created;
DROP INDEX requests_profile;
DROP INDEX artists_root;
DROP INDEX artists_metadata_profile;
DROP INDEX artists_profile;
DROP INDEX series_imdb;
DROP INDEX series_root;
DROP INDEX series_profile;
DROP INDEX films_root;
DROP INDEX films_profile;
