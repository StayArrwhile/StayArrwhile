-- Phase 2 · Films end to end: library, decisions, indexers, clients, downloads, history.
-- Forward-only: never edit this file once released; add a new migration instead.
-- Timestamps are UTC unix milliseconds; dates are YYYY-MM-DD text.

-- +goose Up
CREATE TABLE tags (
    id    INTEGER PRIMARY KEY,
    label TEXT    NOT NULL COLLATE NOCASE UNIQUE
);

CREATE TABLE item_tags (
    item_kind TEXT    NOT NULL,
    item_id   INTEGER NOT NULL,
    tag_id    INTEGER NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
    PRIMARY KEY (item_kind, item_id, tag_id)
);
CREATE INDEX item_tags_tag ON item_tags (tag_id);

CREATE TABLE quality_definitions (
    quality_id     INTEGER PRIMARY KEY,
    title          TEXT    NOT NULL,
    min_size       REAL    NOT NULL DEFAULT 0,
    preferred_size REAL    NOT NULL DEFAULT 0,
    max_size       REAL    NOT NULL DEFAULT 0
);

CREATE TABLE quality_profiles (
    id                       INTEGER PRIMARY KEY,
    name                     TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    kind                     TEXT    NOT NULL DEFAULT 'film' CHECK (kind IN ('film', 'tv', 'music')),
    upgrade_allowed          INTEGER NOT NULL DEFAULT 1,
    cutoff                   INTEGER NOT NULL,
    items_json               TEXT    NOT NULL,
    min_format_score         INTEGER NOT NULL DEFAULT 0,
    cutoff_format_score      INTEGER NOT NULL DEFAULT 0,
    min_upgrade_format_score INTEGER NOT NULL DEFAULT 1,
    language                 TEXT    NOT NULL DEFAULT 'original',
    required_formats_json    TEXT    NOT NULL DEFAULT '[]',
    created_at               INTEGER NOT NULL,
    updated_at               INTEGER NOT NULL
);

CREATE TABLE custom_formats (
    id                    INTEGER PRIMARY KEY,
    name                  TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    include_when_renaming INTEGER NOT NULL DEFAULT 0,
    specs_json            TEXT    NOT NULL,
    created_at            INTEGER NOT NULL,
    updated_at            INTEGER NOT NULL
);

CREATE TABLE profile_format_scores (
    profile_id       INTEGER NOT NULL REFERENCES quality_profiles (id) ON DELETE CASCADE,
    custom_format_id INTEGER NOT NULL REFERENCES custom_formats (id) ON DELETE CASCADE,
    score            INTEGER NOT NULL,
    PRIMARY KEY (profile_id, custom_format_id)
);

CREATE TABLE delay_profiles (
    id                        INTEGER PRIMARY KEY,
    ord                       INTEGER NOT NULL,
    preferred_protocol        TEXT    NOT NULL DEFAULT 'usenet' CHECK (preferred_protocol IN ('usenet', 'torrent')),
    usenet_delay_min          INTEGER NOT NULL DEFAULT 0,
    torrent_delay_min         INTEGER NOT NULL DEFAULT 0,
    bypass_if_highest_quality INTEGER NOT NULL DEFAULT 1,
    bypass_if_score_above     INTEGER NOT NULL DEFAULT 0,
    tags_json                 TEXT    NOT NULL DEFAULT '[]'
);

CREATE TABLE films (
    id                   INTEGER PRIMARY KEY,
    tmdb_id              INTEGER NOT NULL UNIQUE,
    imdb_id              TEXT    NOT NULL DEFAULT '',
    title                TEXT    NOT NULL,
    original_title       TEXT    NOT NULL DEFAULT '',
    sort_title           TEXT    NOT NULL,
    clean_title          TEXT    NOT NULL,
    year                 INTEGER NOT NULL DEFAULT 0,
    overview             TEXT    NOT NULL DEFAULT '',
    runtime              INTEGER NOT NULL DEFAULT 0,
    tmdb_status          TEXT    NOT NULL DEFAULT '',
    studio               TEXT    NOT NULL DEFAULT '',
    certification        TEXT    NOT NULL DEFAULT '',
    genres_json          TEXT    NOT NULL DEFAULT '[]',
    original_language    TEXT    NOT NULL DEFAULT '',
    alt_titles_json      TEXT    NOT NULL DEFAULT '[]',
    poster_path          TEXT    NOT NULL DEFAULT '',
    backdrop_path        TEXT    NOT NULL DEFAULT '',
    rating               REAL    NOT NULL DEFAULT 0,
    popularity           REAL    NOT NULL DEFAULT 0,
    monitored            INTEGER NOT NULL DEFAULT 1,
    profile_id           INTEGER NOT NULL REFERENCES quality_profiles (id),
    root_folder_id       INTEGER REFERENCES root_folders (id) ON DELETE SET NULL,
    path                 TEXT    NOT NULL,
    minimum_availability TEXT    NOT NULL DEFAULT 'released' CHECK (minimum_availability IN ('announced', 'inCinemas', 'released')),
    cinema_release       TEXT    NOT NULL DEFAULT '',
    digital_release      TEXT    NOT NULL DEFAULT '',
    physical_release     TEXT    NOT NULL DEFAULT '',
    -- available_at: when the film counts as released for searching (ms, 0 = now).
    available_at         INTEGER NOT NULL DEFAULT 0,
    wanted_edition       TEXT    NOT NULL DEFAULT '',
    file_id              INTEGER,
    added_at             INTEGER NOT NULL,
    last_search_at       INTEGER NOT NULL DEFAULT 0,
    refreshed_at         INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX films_sort ON films (sort_title);
CREATE INDEX films_added ON films (added_at);
CREATE INDEX films_year ON films (year);
CREATE INDEX films_clean ON films (clean_title);
CREATE INDEX films_imdb ON films (imdb_id);
CREATE UNIQUE INDEX films_path ON films (path);

CREATE TABLE media_files (
    id               INTEGER PRIMARY KEY,
    kind             TEXT    NOT NULL CHECK (kind IN ('film', 'episode', 'track')),
    item_id          INTEGER NOT NULL,
    path             TEXT    NOT NULL UNIQUE,
    size             INTEGER NOT NULL,
    quality_id       INTEGER NOT NULL,
    revision_version INTEGER NOT NULL DEFAULT 1,
    revision_real    INTEGER NOT NULL DEFAULT 0,
    is_repack        INTEGER NOT NULL DEFAULT 0,
    cf_score         INTEGER NOT NULL DEFAULT 0,
    release_group    TEXT    NOT NULL DEFAULT '',
    scene_name       TEXT    NOT NULL DEFAULT '',
    edition          TEXT    NOT NULL DEFAULT '',
    languages_json   TEXT    NOT NULL DEFAULT '[]',
    mediainfo_json   TEXT    NOT NULL DEFAULT '{}',
    date_added       INTEGER NOT NULL
);
CREATE INDEX media_files_item ON media_files (kind, item_id);

CREATE TABLE blocklist (
    id           INTEGER PRIMARY KEY,
    item_kind    TEXT    NOT NULL,
    item_id      INTEGER NOT NULL,
    source_title TEXT    NOT NULL,
    indexer_id   INTEGER NOT NULL DEFAULT 0,
    indexer      TEXT    NOT NULL DEFAULT '',
    protocol     TEXT    NOT NULL DEFAULT '',
    quality_id   INTEGER NOT NULL DEFAULT 0,
    size         INTEGER NOT NULL DEFAULT 0,
    guid         TEXT    NOT NULL DEFAULT '',
    reason       TEXT    NOT NULL DEFAULT '',
    added_at     INTEGER NOT NULL
);
CREATE INDEX blocklist_item ON blocklist (item_kind, item_id);

CREATE TABLE indexers (
    id          INTEGER PRIMARY KEY,
    name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    kind        TEXT    NOT NULL CHECK (kind IN ('newznab', 'torznab', 'cardigann')),
    url         TEXT    NOT NULL,
    api_path    TEXT    NOT NULL DEFAULT '/api',
    -- secret_ref holds the API key, encrypted (see secrets).
    secret_ref  TEXT    NOT NULL DEFAULT '',
    categories_json TEXT NOT NULL DEFAULT '[2000]',
    priority    INTEGER NOT NULL DEFAULT 25,
    enabled     INTEGER NOT NULL DEFAULT 1,
    enable_rss  INTEGER NOT NULL DEFAULT 1,
    enable_search INTEGER NOT NULL DEFAULT 1,
    protocol    TEXT    NOT NULL CHECK (protocol IN ('usenet', 'torrent')),
    min_seeders INTEGER NOT NULL DEFAULT 1,
    tags_json   TEXT    NOT NULL DEFAULT '[]',
    caps_json   TEXT    NOT NULL DEFAULT '{}',
    created_at  INTEGER NOT NULL
);

CREATE TABLE indexer_status (
    indexer_id     INTEGER PRIMARY KEY REFERENCES indexers (id) ON DELETE CASCADE,
    disabled_until INTEGER NOT NULL DEFAULT 0,
    failure_count  INTEGER NOT NULL DEFAULT 0,
    last_error     TEXT    NOT NULL DEFAULT '',
    avg_ms         INTEGER NOT NULL DEFAULT 0,
    last_rss_at    INTEGER NOT NULL DEFAULT 0,
    last_rss_guid  TEXT    NOT NULL DEFAULT '',
    updated_at     INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE download_clients (
    id               INTEGER PRIMARY KEY,
    kind             TEXT    NOT NULL CHECK (kind IN ('qbittorrent', 'sabnzbd')),
    name             TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    host             TEXT    NOT NULL,
    port             INTEGER NOT NULL,
    use_ssl          INTEGER NOT NULL DEFAULT 0,
    url_base         TEXT    NOT NULL DEFAULT '',
    username         TEXT    NOT NULL DEFAULT '',
    -- secret_ref holds the password or API key, encrypted.
    secret_ref       TEXT    NOT NULL DEFAULT '',
    category         TEXT    NOT NULL DEFAULT 'stayarr-films',
    priority         INTEGER NOT NULL DEFAULT 1,
    enabled          INTEGER NOT NULL DEFAULT 1,
    remove_completed INTEGER NOT NULL DEFAULT 1,
    created_at       INTEGER NOT NULL
);

CREATE TABLE remote_path_mappings (
    id          INTEGER PRIMARY KEY,
    host        TEXT    NOT NULL,
    remote_path TEXT    NOT NULL,
    local_path  TEXT    NOT NULL,
    UNIQUE (host, remote_path)
);

CREATE TABLE downloads (
    id            INTEGER PRIMARY KEY,
    client_id     INTEGER NOT NULL REFERENCES download_clients (id) ON DELETE CASCADE,
    download_id   TEXT    NOT NULL,
    protocol      TEXT    NOT NULL,
    item_kind     TEXT    NOT NULL,
    item_id       INTEGER NOT NULL,
    item_ids_json TEXT    NOT NULL DEFAULT '[]',
    title         TEXT    NOT NULL,
    indexer       TEXT    NOT NULL DEFAULT '',
    indexer_id    INTEGER NOT NULL DEFAULT 0,
    release_json  TEXT    NOT NULL DEFAULT '{}',
    quality_id    INTEGER NOT NULL DEFAULT 0,
    cf_score      INTEGER NOT NULL DEFAULT 0,
    status        TEXT    NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'downloading', 'paused', 'completed', 'importing', 'imported', 'failed', 'blocked', 'removed')),
    progress      REAL    NOT NULL DEFAULT 0,
    size          INTEGER NOT NULL DEFAULT 0,
    size_left     INTEGER NOT NULL DEFAULT 0,
    eta_s         INTEGER NOT NULL DEFAULT 0,
    speed_bps     INTEGER NOT NULL DEFAULT 0,
    seeders       INTEGER NOT NULL DEFAULT 0,
    output_path   TEXT    NOT NULL DEFAULT '',
    client_state  TEXT    NOT NULL DEFAULT '',
    error         TEXT    NOT NULL DEFAULT '',
    -- blocked_json describes an import that needs a person ("Needs you").
    blocked_json  TEXT    NOT NULL DEFAULT '',
    grabbed_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL,
    finished_at   INTEGER NOT NULL DEFAULT 0,
    UNIQUE (client_id, download_id)
);
CREATE INDEX downloads_item ON downloads (item_kind, item_id);
CREATE INDEX downloads_status ON downloads (status);

CREATE TABLE history (
    id           INTEGER PRIMARY KEY,
    at           INTEGER NOT NULL,
    item_kind    TEXT    NOT NULL,
    item_id      INTEGER NOT NULL,
    event        TEXT    NOT NULL CHECK (event IN ('grabbed', 'imported', 'upgraded', 'failed', 'deleted', 'renamed', 'blocked', 'subtitle', 'ignored')),
    source_title TEXT    NOT NULL DEFAULT '',
    quality_id   INTEGER NOT NULL DEFAULT 0,
    data_json    TEXT    NOT NULL DEFAULT '{}',
    download_id  INTEGER REFERENCES downloads (id) ON DELETE SET NULL
);
CREATE INDEX history_item ON history (item_kind, item_id, at);
CREATE INDEX history_at ON history (at);

CREATE TABLE pending_releases (
    id            INTEGER PRIMARY KEY,
    item_kind     TEXT    NOT NULL,
    item_id       INTEGER NOT NULL,
    title         TEXT    NOT NULL,
    candidate_json TEXT   NOT NULL,
    pending_until INTEGER NOT NULL,
    added_at      INTEGER NOT NULL,
    UNIQUE (item_kind, item_id, title)
);

CREATE TABLE metadata_cache (
    key        TEXT    PRIMARY KEY,
    value      BLOB    NOT NULL,
    fetched_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX metadata_cache_expiry ON metadata_cache (expires_at);

-- +goose Down
DROP TABLE metadata_cache;
DROP TABLE pending_releases;
DROP TABLE history;
DROP TABLE downloads;
DROP TABLE remote_path_mappings;
DROP TABLE download_clients;
DROP TABLE indexer_status;
DROP TABLE indexers;
DROP TABLE blocklist;
DROP TABLE media_files;
DROP TABLE films;
DROP TABLE delay_profiles;
DROP TABLE profile_format_scores;
DROP TABLE custom_formats;
DROP TABLE quality_profiles;
DROP TABLE quality_definitions;
DROP TABLE item_tags;
DROP TABLE tags;
