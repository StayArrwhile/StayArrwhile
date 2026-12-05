-- Phase 1 · Foundation: identity, settings, secrets, jobs, schedules, root folders.
-- Forward-only: never edit this file once released; add a new migration instead.
-- Timestamps are UTC unix milliseconds.

-- +goose Up
CREATE TABLE users (
    id               INTEGER PRIMARY KEY,
    username         TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    display_name     TEXT    NOT NULL,
    email            TEXT    NOT NULL DEFAULT '',
    role             TEXT    NOT NULL CHECK (role IN ('owner', 'admin', 'member', 'kids')),
    auth_source      TEXT    NOT NULL DEFAULT 'local' CHECK (auth_source IN ('local', 'jellyfin', 'plex')),
    external_id      TEXT    NOT NULL DEFAULT '',
    password_hash    TEXT    NOT NULL DEFAULT '',
    failed_logins    INTEGER NOT NULL DEFAULT 0,
    locked_until     INTEGER NOT NULL DEFAULT 0,
    suspended        INTEGER NOT NULL DEFAULT 0,
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL
);
-- Exactly one owner.
CREATE UNIQUE INDEX users_one_owner ON users (role) WHERE role = 'owner';

CREATE TABLE sessions (
    id           INTEGER PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash   BLOB    NOT NULL UNIQUE,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    ua           TEXT    NOT NULL DEFAULT '',
    ip           TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX sessions_user ON sessions (user_id);
CREATE INDEX sessions_expiry ON sessions (expires_at);

CREATE TABLE api_keys (
    id           INTEGER PRIMARY KEY,
    name         TEXT    NOT NULL UNIQUE,
    key_hash     BLOB    NOT NULL UNIQUE,
    last4        TEXT    NOT NULL,
    scopes       TEXT    NOT NULL DEFAULT 'all',
    -- secret_ref points at the encrypted copy for keys the UI can reveal.
    secret_ref   TEXT    NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER NOT NULL DEFAULT 0
);

-- Per-IP sign-in failures, so one address can't lock the owner out forever.
CREATE TABLE login_failures (
    ip           TEXT    PRIMARY KEY,
    failures     INTEGER NOT NULL DEFAULT 0,
    first_at     INTEGER NOT NULL,
    locked_until INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE settings (
    key        TEXT    PRIMARY KEY,
    value_json TEXT    NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE secrets (
    id         INTEGER PRIMARY KEY,
    ref        TEXT    NOT NULL UNIQUE,
    ciphertext BLOB    NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE jobs (
    id          INTEGER PRIMARY KEY,
    kind        TEXT    NOT NULL,
    args_json   TEXT    NOT NULL DEFAULT '{}',
    status      TEXT    NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed', 'cancelled')),
    priority    INTEGER NOT NULL DEFAULT 0,
    run_after   INTEGER NOT NULL DEFAULT 0,
    attempts    INTEGER NOT NULL DEFAULT 0,
    progress    REAL    NOT NULL DEFAULT 0,
    message     TEXT    NOT NULL DEFAULT '',
    trigger     TEXT    NOT NULL DEFAULT 'manual' CHECK (trigger IN ('manual', 'schedule', 'system')),
    created_at  INTEGER NOT NULL,
    started_at  INTEGER NOT NULL DEFAULT 0,
    finished_at INTEGER NOT NULL DEFAULT 0,
    parent_id   INTEGER REFERENCES jobs (id) ON DELETE SET NULL
);
CREATE INDEX jobs_pending ON jobs (status, run_after, priority);
CREATE INDEX jobs_kind ON jobs (kind, id);
-- Duplicate guard: the same kind with the same args is never queued or running twice.
CREATE UNIQUE INDEX jobs_dedupe ON jobs (kind, args_json) WHERE status IN ('queued', 'running');

CREATE TABLE schedules (
    kind        TEXT    PRIMARY KEY,
    interval_s  INTEGER NOT NULL CHECK (interval_s > 0),
    -- at_minute anchors daily-or-longer schedules to a local time of day
    -- (minutes after midnight); -1 means "interval after the last run".
    at_minute   INTEGER NOT NULL DEFAULT -1,
    enabled     INTEGER NOT NULL DEFAULT 1,
    last_run    INTEGER NOT NULL DEFAULT 0,
    next_run    INTEGER NOT NULL DEFAULT 0,
    last_job_id INTEGER REFERENCES jobs (id) ON DELETE SET NULL
);

CREATE TABLE root_folders (
    id                 INTEGER PRIMARY KEY,
    path               TEXT    NOT NULL UNIQUE,
    kind               TEXT    NOT NULL CHECK (kind IN ('film', 'tv', 'music')),
    default_profile_id INTEGER,
    created_at         INTEGER NOT NULL
);

-- +goose Down
DROP TABLE root_folders;
DROP TABLE schedules;
DROP TABLE jobs;
DROP TABLE secrets;
DROP TABLE settings;
DROP TABLE login_failures;
DROP TABLE api_keys;
DROP TABLE sessions;
DROP TABLE users;
