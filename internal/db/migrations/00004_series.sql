-- Phase 4 · Series: series, seasons, episodes, the anime scene/absolute
-- mapping table, series quality sizes, the Forecast's storm warnings and
-- the temporary profile overrides their fixes apply.
-- Forward-only: never edit this file once released; add a new migration instead.
-- Timestamps are UTC unix milliseconds; dates are YYYY-MM-DD text.

-- +goose Up
CREATE TABLE series (
    id                 INTEGER PRIMARY KEY,
    tmdb_id            INTEGER NOT NULL UNIQUE,
    tvdb_id            INTEGER NOT NULL DEFAULT 0,
    imdb_id            TEXT    NOT NULL DEFAULT '',
    title              TEXT    NOT NULL,
    original_title     TEXT    NOT NULL DEFAULT '',
    sort_title         TEXT    NOT NULL,
    clean_title        TEXT    NOT NULL,
    year               INTEGER NOT NULL DEFAULT 0,
    overview           TEXT    NOT NULL DEFAULT '',
    -- tmdb_status: Returning Series, Ended, Canceled, In Production, Planned, Pilot.
    tmdb_status        TEXT    NOT NULL DEFAULT '',
    network            TEXT    NOT NULL DEFAULT '',
    certification      TEXT    NOT NULL DEFAULT '',
    genres_json        TEXT    NOT NULL DEFAULT '[]',
    original_language  TEXT    NOT NULL DEFAULT '',
    -- alt_titles_json: [{"title": "...", "season": -1}] (season ≥ 0 for scene
    -- titles that only cover one season, as anime often has).
    alt_titles_json    TEXT    NOT NULL DEFAULT '[]',
    poster_path        TEXT    NOT NULL DEFAULT '',
    backdrop_path      TEXT    NOT NULL DEFAULT '',
    rating             REAL    NOT NULL DEFAULT 0,
    popularity         REAL    NOT NULL DEFAULT 0,
    runtime            INTEGER NOT NULL DEFAULT 0, -- typical episode, minutes
    series_type        TEXT    NOT NULL DEFAULT 'standard' CHECK (series_type IN ('standard', 'daily', 'anime')),
    monitored          INTEGER NOT NULL DEFAULT 1,
    -- monitor_new: whether seasons that appear later are monitored.
    monitor_new        TEXT    NOT NULL DEFAULT 'all' CHECK (monitor_new IN ('all', 'none')),
    profile_id         INTEGER NOT NULL REFERENCES quality_profiles (id),
    root_folder_id     INTEGER REFERENCES root_folders (id) ON DELETE SET NULL,
    path               TEXT    NOT NULL,
    season_folder      INTEGER NOT NULL DEFAULT 1,
    -- When episodes air, in the network's time zone ("21:00", "Europe/London").
    air_time           TEXT    NOT NULL DEFAULT '',
    timezone           TEXT    NOT NULL DEFAULT '',
    -- season_pack: auto = a pack when ≥50% of a season is missing;
    -- prefer = wait for packs; episodes = never take packs.
    season_pack        TEXT    NOT NULL DEFAULT 'auto' CHECK (season_pack IN ('auto', 'prefer', 'episodes')),
    -- episodes_then_pack: a storm-warning fix. For this season, take episodes
    -- each week and swap to the pack once the season has ended (0 = off).
    episodes_then_pack INTEGER NOT NULL DEFAULT 0,
    include_specials   INTEGER NOT NULL DEFAULT 0,
    added_at           INTEGER NOT NULL,
    last_search_at     INTEGER NOT NULL DEFAULT 0,
    refreshed_at       INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX series_sort ON series (sort_title);
CREATE INDEX series_clean ON series (clean_title);
CREATE INDEX series_tvdb ON series (tvdb_id);
CREATE UNIQUE INDEX series_path ON series (path);

CREATE TABLE seasons (
    series_id INTEGER NOT NULL REFERENCES series (id) ON DELETE CASCADE,
    number    INTEGER NOT NULL,
    monitored INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (series_id, number)
);

CREATE TABLE episodes (
    id              INTEGER PRIMARY KEY,
    series_id       INTEGER NOT NULL REFERENCES series (id) ON DELETE CASCADE,
    tmdb_id         INTEGER NOT NULL DEFAULT 0,
    season_number   INTEGER NOT NULL,
    episode_number  INTEGER NOT NULL,
    -- absolute_number: anime ordering (TMDB's absolute episode group, else
    -- counted across seasons); 0 = none.
    absolute_number INTEGER NOT NULL DEFAULT 0,
    title           TEXT    NOT NULL DEFAULT '',
    overview        TEXT    NOT NULL DEFAULT '',
    -- air_date: the local date in the series' time zone; air_date_utc: the
    -- moment it airs (0 = not announced).
    air_date        TEXT    NOT NULL DEFAULT '',
    air_date_utc    INTEGER NOT NULL DEFAULT 0,
    runtime         INTEGER NOT NULL DEFAULT 0,
    finale          TEXT    NOT NULL DEFAULT '', -- '' | season | series | mid_season
    monitored       INTEGER NOT NULL DEFAULT 1,
    file_id         INTEGER REFERENCES media_files (id) ON DELETE SET NULL,
    last_search_at  INTEGER NOT NULL DEFAULT 0,
    UNIQUE (series_id, season_number, episode_number)
);
CREATE INDEX episodes_air ON episodes (air_date_utc);
CREATE INDEX episodes_file ON episodes (file_id);
CREATE INDEX episodes_absolute ON episodes (series_id, absolute_number);
CREATE INDEX episodes_date ON episodes (series_id, air_date);

-- Scene numbering (anime and the odd broadcaster): how release groups
-- number an episode, against the library's season/episode. Sources:
-- sonarr (carried from the import), tmdb_group (an episode group) or manual.
CREATE TABLE scene_mappings (
    id             INTEGER PRIMARY KEY,
    series_id      INTEGER NOT NULL REFERENCES series (id) ON DELETE CASCADE,
    source         TEXT    NOT NULL DEFAULT 'manual',
    scene_season   INTEGER NOT NULL DEFAULT -1,
    scene_episode  INTEGER NOT NULL DEFAULT -1,
    scene_absolute INTEGER NOT NULL DEFAULT -1,
    season_number  INTEGER NOT NULL,
    episode_number INTEGER NOT NULL
);
CREATE INDEX scene_mappings_series ON scene_mappings (series_id, scene_absolute);

-- Series size limits (MB per minute), Sonarr's defaults; films keep theirs.
CREATE TABLE tv_quality_definitions (
    quality_id     INTEGER PRIMARY KEY,
    title          TEXT    NOT NULL,
    min_size       REAL    NOT NULL DEFAULT 0,
    preferred_size REAL    NOT NULL DEFAULT 0,
    max_size       REAL    NOT NULL DEFAULT 0
);

-- A temporary widening of an item's profile, applied by a storm-warning
-- fix ("Accept 1080p, upgrade to 4K later"). allow_json lists extra quality
-- ids accepted while it lasts; the profile's cutoff still drives upgrades.
CREATE TABLE profile_overrides (
    id         INTEGER PRIMARY KEY,
    item_kind  TEXT    NOT NULL,
    item_id    INTEGER NOT NULL,
    allow_json TEXT    NOT NULL DEFAULT '[]',
    reason     TEXT    NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    -- expires_at: 0 = until the item's file meets the profile cutoff.
    expires_at INTEGER NOT NULL DEFAULT 0,
    UNIQUE (item_kind, item_id)
);

-- Storm warnings: predicted problems, re-evaluated hourly and after each
-- metadata refresh. key identifies the problem (rule + item [+ season]) so
-- a fix or dismissal sticks across evaluations. data_json is the rendered
-- card (title, explanation, facts, fixes); undo_json reverses a fix.
CREATE TABLE storm_warnings (
    id         INTEGER PRIMARY KEY,
    key        TEXT    NOT NULL UNIQUE,
    rule       TEXT    NOT NULL,
    item_kind  TEXT    NOT NULL,
    item_id    INTEGER NOT NULL,
    severity   TEXT    NOT NULL DEFAULT 'warn' CHECK (severity IN ('warn', 'error')),
    status     TEXT    NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'fixed', 'dismissed', 'cleared')),
    due_at     INTEGER NOT NULL,
    data_json  TEXT    NOT NULL DEFAULT '{}',
    undo_json  TEXT    NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    fixed_at   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX storm_warnings_status ON storm_warnings (status, due_at);

-- Indexers search TV categories for series; clients file them separately.
ALTER TABLE indexers ADD COLUMN tv_categories_json TEXT NOT NULL DEFAULT '[5000]';
ALTER TABLE download_clients ADD COLUMN tv_category TEXT NOT NULL DEFAULT 'stayarr-tv';

-- History rows for episodes also name the series, so a series page reads
-- its history in one query.
ALTER TABLE history ADD COLUMN series_id INTEGER NOT NULL DEFAULT 0;
CREATE INDEX history_series ON history (series_id, at);

-- +goose Down
DROP INDEX history_series;
ALTER TABLE history DROP COLUMN series_id;
ALTER TABLE download_clients DROP COLUMN tv_category;
ALTER TABLE indexers DROP COLUMN tv_categories_json;
DROP TABLE storm_warnings;
DROP TABLE profile_overrides;
DROP TABLE tv_quality_definitions;
DROP TABLE scene_mappings;
DROP TABLE episodes;
DROP TABLE seasons;
DROP TABLE series;
