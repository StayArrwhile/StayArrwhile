-- Phase 6 · Requests, users, media servers and notifications (the Seerr
-- replacement): household accounts with roles, permissions, allowed
-- profiles, quotas and a certification limit; Jellyfin, Plex and Emby
-- connections with library mapping and linked accounts; requests with
-- "Me too" votes and the Plex watchlist ledger; notification channels, the
-- event × channel matrix and the delivery outbox (quiet hours hold here).
-- Forward-only: never edit this file once released; add a new migration instead.
-- Timestamps are UTC unix milliseconds.

-- +goose Up
-- Household accounts.
ALTER TABLE users ADD COLUMN auto_approve INTEGER NOT NULL DEFAULT 0;
-- The highest certification a kids account may see ('' = no limit), in
-- the certification country of Settings · General (e.g. PG).
ALTER TABLE users ADD COLUMN max_certification TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN last_seen_at INTEGER NOT NULL DEFAULT 0;
-- Per-user notifications: which events (approved, available, declined,
-- upgraded) and which ways (jellyfin, plex, email, ntfy topic).
ALTER TABLE users ADD COLUMN notify_json TEXT NOT NULL DEFAULT '{}';

-- perm: request_film | request_series | request_music | see_others | report | manage_requests.
-- A row means the permission is on; the role supplies defaults when the
-- user has no rows at all (perms_set = 0).
CREATE TABLE user_permissions (
    user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    perm    TEXT    NOT NULL,
    PRIMARY KEY (user_id, perm)
);
ALTER TABLE users ADD COLUMN perms_set INTEGER NOT NULL DEFAULT 0;

-- The quality profiles a user may request with; the lowest position is the default.
CREATE TABLE user_profiles (
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    profile_id INTEGER NOT NULL REFERENCES quality_profiles (id) ON DELETE CASCADE,
    position   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, profile_id)
);

-- kind: film | series | music. period_days: 7 = calendar week from Monday,
-- 30 = calendar month, anything else a rolling window. lim 0 blocks new
-- requests of that kind; no row means no limit.
CREATE TABLE quotas (
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN ('film', 'series', 'music')),
    lim         INTEGER NOT NULL CHECK (lim >= 0),
    period_days INTEGER NOT NULL DEFAULT 7 CHECK (period_days > 0),
    PRIMARY KEY (user_id, kind)
);

-- Media servers: Jellyfin, Plex, Emby. The token (API key, or the Plex
-- server's access token from plex.tv) is a secret.
CREATE TABLE media_servers (
    id                INTEGER PRIMARY KEY,
    kind              TEXT    NOT NULL CHECK (kind IN ('jellyfin', 'plex', 'emby')),
    name              TEXT    NOT NULL,
    url               TEXT    NOT NULL,
    -- machine_id: Plex machineIdentifier / Jellyfin server Id.
    machine_id        TEXT    NOT NULL DEFAULT '',
    version           TEXT    NOT NULL DEFAULT '',
    -- auth: apikey | user (Jellyfin) | plextv (Plex).
    auth              TEXT    NOT NULL DEFAULT 'apikey',
    token_secret_ref  TEXT    NOT NULL DEFAULT '',
    token_last4       TEXT    NOT NULL DEFAULT '',
    enabled           INTEGER NOT NULL DEFAULT 1,
    refresh_on_import INTEGER NOT NULL DEFAULT 1,
    -- sign_in: household members may sign in with their account on this server.
    sign_in           INTEGER NOT NULL DEFAULT 1,
    watchlist_sync    INTEGER NOT NULL DEFAULT 0,
    -- connections_json: the Plex connections plex.tv offered (local first).
    connections_json  TEXT    NOT NULL DEFAULT '[]',
    last_checked_at   INTEGER NOT NULL DEFAULT 0,
    last_ok           INTEGER NOT NULL DEFAULT 0,
    last_latency_ms   INTEGER NOT NULL DEFAULT 0,
    last_error        TEXT    NOT NULL DEFAULT '',
    last_refresh_at   INTEGER NOT NULL DEFAULT 0,
    last_refresh_note TEXT    NOT NULL DEFAULT '',
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL
);

-- One row per library the server reported; root_folder_id maps it, and
-- server_path is the folder of that library that matches the root folder
-- (the server's view of the same files, for path-scoped refreshes).
CREATE TABLE media_server_libraries (
    server_id      INTEGER NOT NULL REFERENCES media_servers (id) ON DELETE CASCADE,
    library_key    TEXT    NOT NULL,
    title          TEXT    NOT NULL,
    kind           TEXT    NOT NULL DEFAULT '',
    locations_json TEXT    NOT NULL DEFAULT '[]',
    root_folder_id INTEGER REFERENCES root_folders (id) ON DELETE SET NULL,
    server_path    TEXT    NOT NULL DEFAULT '',
    item_count     INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (server_id, library_key)
);

-- A StayArrwhile user's account on a media server (sign-in and watchlist).
-- token_secret_ref holds a linked Plex user's plex.tv token (for the
-- watchlist); Jellyfin links keep no token.
CREATE TABLE user_links (
    user_id          INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    server_id        INTEGER NOT NULL REFERENCES media_servers (id) ON DELETE CASCADE,
    external_id      TEXT    NOT NULL,
    display_name     TEXT    NOT NULL DEFAULT '',
    email            TEXT    NOT NULL DEFAULT '',
    token_secret_ref TEXT    NOT NULL DEFAULT '',
    watchlist_sync   INTEGER NOT NULL DEFAULT 1,
    last_sign_in_at  INTEGER NOT NULL DEFAULT 0,
    last_sync_at     INTEGER NOT NULL DEFAULT 0,
    last_sync_note   TEXT    NOT NULL DEFAULT '',
    created_at       INTEGER NOT NULL,
    PRIMARY KEY (user_id, server_id)
);
CREATE UNIQUE INDEX user_links_external ON user_links (server_id, external_id);

-- Where a library title is on each server (for "Play" links), cached.
CREATE TABLE media_server_items (
    server_id   INTEGER NOT NULL REFERENCES media_servers (id) ON DELETE CASCADE,
    item_kind   TEXT    NOT NULL,
    item_id     INTEGER NOT NULL,
    external_id TEXT    NOT NULL,
    checked_at  INTEGER NOT NULL,
    PRIMARY KEY (server_id, item_kind, item_id)
);

-- Requests. status: pending | approved | declined | searching | available | failed.
-- source: web | phone | palette | watchlist | seerr.
CREATE TABLE requests (
    id             INTEGER PRIMARY KEY,
    user_id        INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind           TEXT    NOT NULL CHECK (kind IN ('film', 'series', 'music')),
    tmdb_id        INTEGER NOT NULL DEFAULT 0,
    mbid           TEXT    NOT NULL DEFAULT '',
    title          TEXT    NOT NULL,
    year           INTEGER NOT NULL DEFAULT 0,
    poster_path    TEXT    NOT NULL DEFAULT '',
    certification  TEXT    NOT NULL DEFAULT '',
    -- seasons_json: requested season numbers for series ([] = the whole series).
    seasons_json   TEXT    NOT NULL DEFAULT '[]',
    item_id        INTEGER,
    -- added_item: this request's approval added the title to the library
    -- (so Undo may remove it again).
    added_item     INTEGER NOT NULL DEFAULT 0,
    profile_id     INTEGER REFERENCES quality_profiles (id) ON DELETE SET NULL,
    status         TEXT    NOT NULL DEFAULT 'pending'
                   CHECK (status IN ('pending', 'approved', 'declined', 'searching', 'available', 'failed')),
    source         TEXT    NOT NULL DEFAULT 'web',
    note           TEXT    NOT NULL DEFAULT '',
    reason         TEXT    NOT NULL DEFAULT '',
    decided_by     INTEGER REFERENCES users (id) ON DELETE SET NULL,
    decided_at     INTEGER NOT NULL DEFAULT 0,
    available_at   INTEGER NOT NULL DEFAULT 0,
    -- seerr_id: the Seerr request this came from (phase 3 carry-over).
    seerr_id       INTEGER NOT NULL DEFAULT 0,
    created_at     INTEGER NOT NULL,
    updated_at     INTEGER NOT NULL
);
CREATE INDEX requests_user ON requests (user_id, created_at);
CREATE INDEX requests_status ON requests (status, created_at);
CREATE INDEX requests_item ON requests (kind, item_id);
CREATE INDEX requests_tmdb ON requests (kind, tmdb_id);

-- "Me too": other people who asked for the same thing. They are told too,
-- and a vote never uses quota.
CREATE TABLE request_votes (
    request_id INTEGER NOT NULL REFERENCES requests (id) ON DELETE CASCADE,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    source     TEXT    NOT NULL DEFAULT 'web',
    created_at INTEGER NOT NULL,
    PRIMARY KEY (request_id, user_id)
);

-- What the Plex watchlist sync has seen per user. outcome: requested |
-- voted | in_library | quota | not_allowed | no_match | declined. Items
-- with outcome quota are tried again on the next sync.
CREATE TABLE watchlist_items (
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    server_id  INTEGER NOT NULL REFERENCES media_servers (id) ON DELETE CASCADE,
    guid       TEXT    NOT NULL,
    kind       TEXT    NOT NULL,
    tmdb_id    INTEGER NOT NULL DEFAULT 0,
    title      TEXT    NOT NULL,
    year       INTEGER NOT NULL DEFAULT 0,
    outcome    TEXT    NOT NULL,
    request_id INTEGER REFERENCES requests (id) ON DELETE SET NULL,
    first_seen INTEGER NOT NULL,
    last_seen  INTEGER NOT NULL,
    PRIMARY KEY (user_id, server_id, guid)
);

-- Notification channels: one per kind (discord | ntfy | email | webhook).
-- settings_json holds the non-secret settings; the webhook URL, ntfy
-- token, SMTP password and webhook secret header live in secrets.
CREATE TABLE notify_channels (
    id            INTEGER PRIMARY KEY,
    kind          TEXT    NOT NULL UNIQUE CHECK (kind IN ('discord', 'ntfy', 'email', 'webhook')),
    name          TEXT    NOT NULL,
    settings_json TEXT    NOT NULL DEFAULT '{}',
    secret_ref    TEXT    NOT NULL DEFAULT '',
    secret_last4  TEXT    NOT NULL DEFAULT '',
    enabled       INTEGER NOT NULL DEFAULT 1,
    last_sent_at  INTEGER NOT NULL DEFAULT 0,
    last_error    TEXT    NOT NULL DEFAULT '',
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
);

-- The event × channel matrix. A row means "send this event to this channel".
CREATE TABLE notify_routes (
    event      TEXT    NOT NULL,
    channel_id INTEGER NOT NULL REFERENCES notify_channels (id) ON DELETE CASCADE,
    PRIMARY KEY (event, channel_id)
);

-- Every message, owner's and per-user. status: held (quiet hours) | queued |
-- sent | failed | skipped. Held messages go out at release_at.
-- target: channel (an owner channel) | user_email | user_jellyfin | user_plex | user_ntfy.
CREATE TABLE notify_outbox (
    id          INTEGER PRIMARY KEY,
    event       TEXT    NOT NULL,
    channel_id  INTEGER REFERENCES notify_channels (id) ON DELETE CASCADE,
    user_id     INTEGER REFERENCES users (id) ON DELETE CASCADE,
    target      TEXT    NOT NULL DEFAULT 'channel',
    title       TEXT    NOT NULL,
    body        TEXT    NOT NULL DEFAULT '',
    payload_json TEXT   NOT NULL DEFAULT '{}',
    status      TEXT    NOT NULL DEFAULT 'queued' CHECK (status IN ('held', 'queued', 'sent', 'failed', 'skipped')),
    release_at  INTEGER NOT NULL DEFAULT 0,
    attempts    INTEGER NOT NULL DEFAULT 0,
    error       TEXT    NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    sent_at     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX notify_outbox_status ON notify_outbox (status, release_at);
CREATE INDEX notify_outbox_created ON notify_outbox (created_at);

-- +goose Down
DROP TABLE notify_outbox;
DROP TABLE notify_routes;
DROP TABLE notify_channels;
DROP TABLE watchlist_items;
DROP TABLE request_votes;
DROP TABLE requests;
DROP TABLE media_server_items;
DROP TABLE user_links;
DROP TABLE media_server_libraries;
DROP TABLE media_servers;
DROP TABLE quotas;
DROP TABLE user_profiles;
DROP TABLE user_permissions;
ALTER TABLE users DROP COLUMN perms_set;
ALTER TABLE users DROP COLUMN notify_json;
ALTER TABLE users DROP COLUMN last_seen_at;
ALTER TABLE users DROP COLUMN max_certification;
ALTER TABLE users DROP COLUMN auto_approve;
