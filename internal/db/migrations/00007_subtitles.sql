-- Phase 7 · Subtitles (the Bazarr replacement): subtitle profiles and which
-- quality profile, film or series uses them; the subtitles each library file
-- has (embedded tracks seen by ffprobe, sidecars on disk, downloads) with
-- their score and sync state; what was searched for and found; subtitles the
-- owner turned down; and the providers with their download quota.
-- Forward-only: never edit this file once released; add a new migration instead.
-- Timestamps are UTC unix milliseconds.

-- +goose Up
-- languages_json: ISO 639-1 codes in order, e.g. ["en","cy"].
-- forced: no | also (a forced track as well) | only (forced tracks only).
-- hearing_impaired: avoid (take HI only when nothing else reaches the
-- minimum) | prefer (HI first) | only.
-- min_score: a downloaded subtitle must score at least this (0–100).
CREATE TABLE subtitle_profiles (
    id               INTEGER PRIMARY KEY,
    name             TEXT    NOT NULL UNIQUE,
    languages_json   TEXT    NOT NULL DEFAULT '[]',
    forced           TEXT    NOT NULL DEFAULT 'no' CHECK (forced IN ('no', 'also', 'only')),
    hearing_impaired TEXT    NOT NULL DEFAULT 'avoid' CHECK (hearing_impaired IN ('avoid', 'prefer', 'only')),
    min_score        INTEGER NOT NULL DEFAULT 40,
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL DEFAULT 0
);

-- Which subtitle profile a quality profile, a film or a series uses. A film
-- or series without a row uses its quality profile's; a quality profile
-- without a row uses the default from the "subtitles" settings. profile_id
-- NULL means "no subtitles wanted".
CREATE TABLE subtitle_assignments (
    target_kind TEXT    NOT NULL CHECK (target_kind IN ('quality_profile', 'film', 'series')),
    target_id   INTEGER NOT NULL,
    profile_id  INTEGER REFERENCES subtitle_profiles (id) ON DELETE CASCADE,
    PRIMARY KEY (target_kind, target_id)
);

-- One row per subtitle a library file has.
-- source: embedded (a track inside the file, from ffprobe) | sidecar (a file
-- next to the video StayArrwhile didn't fetch) | download (fetched here).
-- sync: none | synced | failed (kept unsynced) | skipped (sync turned off
-- or no tool). problem: plain words when the sync failed; resolved = 1
-- when the owner chose to keep it as it is.
CREATE TABLE subtitle_files (
    id            INTEGER PRIMARY KEY,
    media_file_id INTEGER NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    lang          TEXT    NOT NULL,
    forced        INTEGER NOT NULL DEFAULT 0,
    hi            INTEGER NOT NULL DEFAULT 0,
    source        TEXT    NOT NULL CHECK (source IN ('embedded', 'sidecar', 'download')),
    path          TEXT    NOT NULL DEFAULT '',
    stream_index  INTEGER NOT NULL DEFAULT -1,
    codec         TEXT    NOT NULL DEFAULT '',
    provider      TEXT    NOT NULL DEFAULT '',
    provider_id   TEXT    NOT NULL DEFAULT '',
    release_name  TEXT    NOT NULL DEFAULT '',
    score         INTEGER NOT NULL DEFAULT 0,
    hash_match    INTEGER NOT NULL DEFAULT 0,
    sync          TEXT    NOT NULL DEFAULT 'none' CHECK (sync IN ('none', 'synced', 'failed', 'skipped')),
    offset_ms     INTEGER NOT NULL DEFAULT 0,
    problem       TEXT    NOT NULL DEFAULT '',
    resolved      INTEGER NOT NULL DEFAULT 0,
    added_at      INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
);
CREATE INDEX subtitle_files_media ON subtitle_files (media_file_id);
CREATE UNIQUE INDEX subtitle_files_where ON subtitle_files (media_file_id, source, path, stream_index);

-- What the last search for one wanted subtitle found (forced 0/1).
-- result: found | none | below_minimum | quota | failed | no_provider.
CREATE TABLE subtitle_searches (
    media_file_id INTEGER NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    lang          TEXT    NOT NULL,
    forced        INTEGER NOT NULL DEFAULT 0,
    searched_at   INTEGER NOT NULL DEFAULT 0,
    searches      INTEGER NOT NULL DEFAULT 0,
    result        TEXT    NOT NULL DEFAULT '',
    detail        TEXT    NOT NULL DEFAULT '',
    best_score    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (media_file_id, lang, forced)
);

-- Subtitles turned down for a file ("find another"); never downloaded again.
CREATE TABLE subtitle_blocklist (
    media_file_id INTEGER NOT NULL REFERENCES media_files (id) ON DELETE CASCADE,
    provider      TEXT    NOT NULL,
    provider_id   TEXT    NOT NULL,
    reason        TEXT    NOT NULL DEFAULT '',
    added_at      INTEGER NOT NULL,
    PRIMARY KEY (media_file_id, provider, provider_id)
);

-- Providers (opensubtitles first). settings_json: non-secret settings
-- (the username); the API key and password live in secrets under
-- secret_ref. status: unknown | ok | quota | login | error.
-- quota_remaining -1 = not known yet.
CREATE TABLE subtitle_providers (
    name            TEXT    PRIMARY KEY,
    enabled         INTEGER NOT NULL DEFAULT 1,
    settings_json   TEXT    NOT NULL DEFAULT '{}',
    secret_ref      TEXT    NOT NULL DEFAULT '',
    secret_last4    TEXT    NOT NULL DEFAULT '',
    priority        INTEGER NOT NULL DEFAULT 1,
    status          TEXT    NOT NULL DEFAULT 'unknown',
    last_error      TEXT    NOT NULL DEFAULT '',
    quota_total     INTEGER NOT NULL DEFAULT 0,
    quota_remaining INTEGER NOT NULL DEFAULT -1,
    quota_reset_at  INTEGER NOT NULL DEFAULT 0,
    downloads       INTEGER NOT NULL DEFAULT 0,
    checked_at      INTEGER NOT NULL DEFAULT 0,
    updated_at      INTEGER NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE subtitle_providers;
DROP TABLE subtitle_blocklist;
DROP TABLE subtitle_searches;
DROP TABLE subtitle_files;
DROP TABLE subtitle_assignments;
DROP TABLE subtitle_profiles;
