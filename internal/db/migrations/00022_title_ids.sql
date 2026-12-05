-- v0.4.3 · field notes item 136, audit D1-1: a title's id is never used
-- again. The title tables had `id INTEGER PRIMARY KEY` with no AUTOINCREMENT,
-- so SQLite handed a removed title's id (when it was the newest) to the next
-- title added, and the removed title's download, override, subtitle choice
-- and Play link attached to the new one. Each table is rebuilt with the same
-- columns, rows, checks and indexes, and id AUTOINCREMENT. seasons has no id
-- of its own (series_id, number), so it stays as it is.
--
-- Every table that names a title by (kind, id) is read too: each sequence
-- starts above any id they still mention, so a title removed before this
-- release can't hand its leftovers to the next one either.
--
-- The rebuild drops and renames tables other tables point at (episodes,
-- seasons and scene_mappings → series, albums → artists, album_releases and
-- tracks → albums), so it runs with foreign keys off, on goose's one
-- connection, in its own transaction: SQLite's documented way to change a
-- table's definition. Nothing is deleted: the rows are copied as they are.
--
-- Down rebuilds them as they were (tests use it to stand in for a v0.4.2
-- database; going back a release restores the pre-update backup instead).
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose NO TRANSACTION
-- +goose Up
PRAGMA foreign_keys = OFF;
BEGIN IMMEDIATE;

-- films
CREATE TABLE films_v043 (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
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
, last_search_note TEXT NOT NULL DEFAULT '', collection_id INTEGER NOT NULL DEFAULT 0, collection_checked_at INTEGER NOT NULL DEFAULT 0, tagline TEXT NOT NULL DEFAULT '');
INSERT INTO films_v043 SELECT * FROM films;
DROP TABLE films;
ALTER TABLE films_v043 RENAME TO films;
CREATE INDEX films_added ON films (added_at);
CREATE INDEX films_clean ON films (clean_title);
CREATE INDEX films_collection ON films (collection_id);
CREATE INDEX films_collection_unchecked ON films (id) WHERE collection_checked_at = 0;
CREATE INDEX films_imdb ON films (imdb_id);
CREATE UNIQUE INDEX films_path ON films (path);
CREATE INDEX films_profile ON films (profile_id);
CREATE INDEX films_root ON films (root_folder_id);
CREATE INDEX films_sort ON films (sort_title);
CREATE INDEX films_year ON films (year);

-- series
CREATE TABLE series_v043 (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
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
, last_search_note TEXT NOT NULL DEFAULT '');
INSERT INTO series_v043 SELECT * FROM series;
DROP TABLE series;
ALTER TABLE series_v043 RENAME TO series;
CREATE INDEX series_clean ON series (clean_title);
CREATE INDEX series_imdb ON series (imdb_id);
CREATE UNIQUE INDEX series_path ON series (path);
CREATE INDEX series_profile ON series (profile_id);
CREATE INDEX series_root ON series (root_folder_id);
CREATE INDEX series_sort ON series (sort_title);
CREATE INDEX series_tvdb ON series (tvdb_id);

-- episodes
CREATE TABLE episodes_v043 (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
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
    last_search_at  INTEGER NOT NULL DEFAULT 0, still_path TEXT NOT NULL DEFAULT '',
    UNIQUE (series_id, season_number, episode_number)
);
INSERT INTO episodes_v043 SELECT * FROM episodes;
DROP TABLE episodes;
ALTER TABLE episodes_v043 RENAME TO episodes;
CREATE INDEX episodes_absolute ON episodes (series_id, absolute_number);
CREATE INDEX episodes_air ON episodes (air_date_utc);
CREATE INDEX episodes_date ON episodes (series_id, air_date);
CREATE INDEX episodes_file ON episodes (file_id);

-- artists
CREATE TABLE artists_v043 (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    mbid                TEXT    NOT NULL UNIQUE,
    name                TEXT    NOT NULL,
    sort_name           TEXT    NOT NULL,
    clean_name          TEXT    NOT NULL,
    disambiguation      TEXT    NOT NULL DEFAULT '',
    artist_type         TEXT    NOT NULL DEFAULT '',
    country             TEXT    NOT NULL DEFAULT '',
    overview            TEXT    NOT NULL DEFAULT '',
    genres_json         TEXT    NOT NULL DEFAULT '[]',
    -- alt_names_json: other names release groups use (aliases, "&" / "and").
    alt_names_json      TEXT    NOT NULL DEFAULT '[]',
    ended               INTEGER NOT NULL DEFAULT 0,
    monitored           INTEGER NOT NULL DEFAULT 1,
    -- monitor_new: whether albums that appear later are monitored.
    monitor_new         TEXT    NOT NULL DEFAULT 'all' CHECK (monitor_new IN ('all', 'none')),
    profile_id          INTEGER NOT NULL REFERENCES quality_profiles (id),
    metadata_profile_id INTEGER NOT NULL REFERENCES metadata_profiles (id),
    root_folder_id      INTEGER REFERENCES root_folders (id) ON DELETE SET NULL,
    path                TEXT    NOT NULL,
    allow_discography   INTEGER NOT NULL DEFAULT 0,
    added_at            INTEGER NOT NULL,
    refreshed_at        INTEGER NOT NULL DEFAULT 0,
    last_search_at      INTEGER NOT NULL DEFAULT 0
);
INSERT INTO artists_v043 SELECT * FROM artists;
DROP TABLE artists;
ALTER TABLE artists_v043 RENAME TO artists;
CREATE INDEX artists_clean ON artists (clean_name);
CREATE INDEX artists_metadata_profile ON artists (metadata_profile_id);
CREATE UNIQUE INDEX artists_path ON artists (path);
CREATE INDEX artists_profile ON artists (profile_id);
CREATE INDEX artists_root ON artists (root_folder_id);
CREATE INDEX artists_sort ON artists (sort_name);

-- albums
CREATE TABLE albums_v043 (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    artist_id            INTEGER NOT NULL REFERENCES artists (id) ON DELETE CASCADE,
    mbid                 TEXT    NOT NULL UNIQUE,
    title                TEXT    NOT NULL,
    clean_title          TEXT    NOT NULL,
    disambiguation       TEXT    NOT NULL DEFAULT '',
    primary_type         TEXT    NOT NULL DEFAULT 'album',
    secondary_types_json TEXT    NOT NULL DEFAULT '[]',
    -- release_date: first release (YYYY-MM-DD, or YYYY / YYYY-MM when MusicBrainz
    -- knows no more); release_at: the start of that day in the household zone
    -- (0 = unknown).
    release_date         TEXT    NOT NULL DEFAULT '',
    release_at           INTEGER NOT NULL DEFAULT 0,
    year                 INTEGER NOT NULL DEFAULT 0,
    monitored            INTEGER NOT NULL DEFAULT 1,
    -- The edition tracks are matched against; release_locked means the
    -- owner picked it (an import never switches it).
    selected_release_id  INTEGER,
    release_locked       INTEGER NOT NULL DEFAULT 0,
    -- cover_state: '' not fetched yet | cached | none (the archive has no front
    -- cover) | failed.
    cover_state          TEXT    NOT NULL DEFAULT '',
    cover_checked_at     INTEGER NOT NULL DEFAULT 0,
    added_at             INTEGER NOT NULL,
    last_search_at       INTEGER NOT NULL DEFAULT 0,
    -- release_searched_at: when the release-day search ran (0 = not yet).
    release_searched_at  INTEGER NOT NULL DEFAULT 0
);
INSERT INTO albums_v043 SELECT * FROM albums;
DROP TABLE albums;
ALTER TABLE albums_v043 RENAME TO albums;
CREATE INDEX albums_artist ON albums (artist_id, release_date);
CREATE INDEX albums_release ON albums (release_at);

-- tracks
CREATE TABLE tracks_v043 (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    album_id       INTEGER NOT NULL REFERENCES albums (id) ON DELETE CASCADE,
    release_id     INTEGER NOT NULL REFERENCES album_releases (id) ON DELETE CASCADE,
    mbid           TEXT    NOT NULL DEFAULT '',
    recording_mbid TEXT    NOT NULL DEFAULT '',
    disc           INTEGER NOT NULL DEFAULT 1,
    number         INTEGER NOT NULL,
    -- position: the track's place across all discs (1…track_count).
    position       INTEGER NOT NULL,
    title          TEXT    NOT NULL,
    duration_ms    INTEGER NOT NULL DEFAULT 0,
    file_id        INTEGER REFERENCES media_files (id) ON DELETE SET NULL,
    UNIQUE (release_id, disc, number)
);
INSERT INTO tracks_v043 SELECT * FROM tracks;
DROP TABLE tracks;
ALTER TABLE tracks_v043 RENAME TO tracks;
CREATE INDEX tracks_album ON tracks (album_id);
CREATE INDEX tracks_file ON tracks (file_id);

-- Start each sequence above every id still mentioned anywhere.
DELETE FROM sqlite_sequence WHERE name IN ('films', 'films_v043', 'series', 'series_v043', 'episodes', 'episodes_v043', 'artists', 'artists_v043', 'albums', 'albums_v043', 'tracks', 'tracks_v043');
INSERT INTO sqlite_sequence (name, seq) SELECT 'films', coalesce(max(v), 0) FROM (
    SELECT max(id) AS v FROM films
    UNION ALL SELECT max(item_id) FROM downloads WHERE item_kind = 'film'
    UNION ALL SELECT max(item_id) FROM blocklist WHERE item_kind = 'film'
    UNION ALL SELECT max(item_id) FROM pending_releases WHERE item_kind = 'film'
    UNION ALL SELECT max(item_id) FROM profile_overrides WHERE item_kind = 'film'
    UNION ALL SELECT max(item_id) FROM media_server_items WHERE item_kind = 'film'
    UNION ALL SELECT max(item_id) FROM storm_warnings WHERE item_kind = 'film'
    UNION ALL SELECT max(item_id) FROM autopilot_cards WHERE item_kind = 'film'
    UNION ALL SELECT max(item_id) FROM autopilot_log WHERE item_kind = 'film'
    UNION ALL SELECT max(item_id) FROM item_tags WHERE item_kind = 'film'
    UNION ALL SELECT max(item_id) FROM history WHERE item_kind = 'film'
    UNION ALL SELECT max(target_id) FROM subtitle_assignments WHERE target_kind = 'film'
    UNION ALL SELECT max(item_id) FROM requests WHERE kind = 'film'
    UNION ALL SELECT max(target_id) FROM migrate_items WHERE kind = 'film'
    UNION ALL SELECT max(item_id) FROM media_files WHERE kind = 'film'
);
INSERT INTO sqlite_sequence (name, seq) SELECT 'series', coalesce(max(v), 0) FROM (
    SELECT max(id) AS v FROM series
    UNION ALL SELECT max(item_id) FROM downloads WHERE item_kind = 'series'
    UNION ALL SELECT max(item_id) FROM blocklist WHERE item_kind = 'series'
    UNION ALL SELECT max(item_id) FROM pending_releases WHERE item_kind = 'series'
    UNION ALL SELECT max(item_id) FROM profile_overrides WHERE item_kind = 'series'
    UNION ALL SELECT max(item_id) FROM media_server_items WHERE item_kind = 'series'
    UNION ALL SELECT max(item_id) FROM storm_warnings WHERE item_kind = 'series'
    UNION ALL SELECT max(item_id) FROM autopilot_cards WHERE item_kind = 'series'
    UNION ALL SELECT max(item_id) FROM autopilot_log WHERE item_kind = 'series'
    UNION ALL SELECT max(item_id) FROM item_tags WHERE item_kind = 'series'
    UNION ALL SELECT max(item_id) FROM history WHERE item_kind = 'series'
    UNION ALL SELECT max(series_id) FROM history
    UNION ALL SELECT max(target_id) FROM subtitle_assignments WHERE target_kind = 'series'
    UNION ALL SELECT max(item_id) FROM requests WHERE kind = 'series'
    UNION ALL SELECT max(target_id) FROM migrate_items WHERE kind = 'series'
    UNION ALL SELECT max(item_id) FROM media_files WHERE kind = 'episode'
);
INSERT INTO sqlite_sequence (name, seq) SELECT 'episodes', coalesce(max(v), 0) FROM (
    SELECT max(id) AS v FROM episodes
    UNION ALL SELECT max(item_id) FROM downloads WHERE item_kind = 'episode'
    UNION ALL SELECT max(item_id) FROM blocklist WHERE item_kind = 'episode'
    UNION ALL SELECT max(item_id) FROM pending_releases WHERE item_kind = 'episode'
    UNION ALL SELECT max(item_id) FROM profile_overrides WHERE item_kind = 'episode'
    UNION ALL SELECT max(item_id) FROM media_server_items WHERE item_kind = 'episode'
    UNION ALL SELECT max(item_id) FROM storm_warnings WHERE item_kind = 'episode'
    UNION ALL SELECT max(item_id) FROM autopilot_cards WHERE item_kind = 'episode'
    UNION ALL SELECT max(item_id) FROM autopilot_log WHERE item_kind = 'episode'
    UNION ALL SELECT max(item_id) FROM item_tags WHERE item_kind = 'episode'
    UNION ALL SELECT max(item_id) FROM history WHERE item_kind = 'episode'
    UNION ALL SELECT max(j.value) FROM downloads d, json_each(d.item_ids_json) j WHERE d.item_kind IN ('episode', 'series')
);
INSERT INTO sqlite_sequence (name, seq) SELECT 'artists', coalesce(max(v), 0) FROM (
    SELECT max(id) AS v FROM artists
    UNION ALL SELECT max(item_id) FROM downloads WHERE item_kind = 'artist'
    UNION ALL SELECT max(item_id) FROM blocklist WHERE item_kind = 'artist'
    UNION ALL SELECT max(item_id) FROM pending_releases WHERE item_kind = 'artist'
    UNION ALL SELECT max(item_id) FROM profile_overrides WHERE item_kind = 'artist'
    UNION ALL SELECT max(item_id) FROM media_server_items WHERE item_kind = 'artist'
    UNION ALL SELECT max(item_id) FROM storm_warnings WHERE item_kind = 'artist'
    UNION ALL SELECT max(item_id) FROM autopilot_cards WHERE item_kind = 'artist'
    UNION ALL SELECT max(item_id) FROM autopilot_log WHERE item_kind = 'artist'
    UNION ALL SELECT max(item_id) FROM item_tags WHERE item_kind = 'artist'
    UNION ALL SELECT max(item_id) FROM history WHERE item_kind = 'artist'
    UNION ALL SELECT max(artist_id) FROM history
    UNION ALL SELECT max(item_id) FROM requests WHERE kind = 'music'
    UNION ALL SELECT max(target_id) FROM migrate_items WHERE kind = 'artist'
);
INSERT INTO sqlite_sequence (name, seq) SELECT 'albums', coalesce(max(v), 0) FROM (
    SELECT max(id) AS v FROM albums
    UNION ALL SELECT max(item_id) FROM downloads WHERE item_kind = 'album'
    UNION ALL SELECT max(item_id) FROM blocklist WHERE item_kind = 'album'
    UNION ALL SELECT max(item_id) FROM pending_releases WHERE item_kind = 'album'
    UNION ALL SELECT max(item_id) FROM profile_overrides WHERE item_kind = 'album'
    UNION ALL SELECT max(item_id) FROM media_server_items WHERE item_kind = 'album'
    UNION ALL SELECT max(item_id) FROM storm_warnings WHERE item_kind = 'album'
    UNION ALL SELECT max(item_id) FROM autopilot_cards WHERE item_kind = 'album'
    UNION ALL SELECT max(item_id) FROM autopilot_log WHERE item_kind = 'album'
    UNION ALL SELECT max(item_id) FROM item_tags WHERE item_kind = 'album'
    UNION ALL SELECT max(item_id) FROM history WHERE item_kind = 'album'
    UNION ALL SELECT max(item_id) FROM requests WHERE kind = 'music'
    UNION ALL SELECT max(item_id) FROM media_files WHERE kind = 'track'
    UNION ALL SELECT max(j.value) FROM downloads d, json_each(d.item_ids_json) j WHERE d.item_kind = 'album'
);
INSERT INTO sqlite_sequence (name, seq) SELECT 'tracks', coalesce(max(v), 0) FROM (
    SELECT max(id) AS v FROM tracks
);
COMMIT;
PRAGMA foreign_keys = ON;

-- +goose Down
PRAGMA foreign_keys = OFF;
BEGIN IMMEDIATE;

-- films
CREATE TABLE films_v042 (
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
, last_search_note TEXT NOT NULL DEFAULT '', collection_id INTEGER NOT NULL DEFAULT 0, collection_checked_at INTEGER NOT NULL DEFAULT 0, tagline TEXT NOT NULL DEFAULT '');
INSERT INTO films_v042 SELECT * FROM films;
DROP TABLE films;
ALTER TABLE films_v042 RENAME TO films;
CREATE INDEX films_added ON films (added_at);
CREATE INDEX films_clean ON films (clean_title);
CREATE INDEX films_collection ON films (collection_id);
CREATE INDEX films_collection_unchecked ON films (id) WHERE collection_checked_at = 0;
CREATE INDEX films_imdb ON films (imdb_id);
CREATE UNIQUE INDEX films_path ON films (path);
CREATE INDEX films_profile ON films (profile_id);
CREATE INDEX films_root ON films (root_folder_id);
CREATE INDEX films_sort ON films (sort_title);
CREATE INDEX films_year ON films (year);

-- series
CREATE TABLE series_v042 (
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
, last_search_note TEXT NOT NULL DEFAULT '');
INSERT INTO series_v042 SELECT * FROM series;
DROP TABLE series;
ALTER TABLE series_v042 RENAME TO series;
CREATE INDEX series_clean ON series (clean_title);
CREATE INDEX series_imdb ON series (imdb_id);
CREATE UNIQUE INDEX series_path ON series (path);
CREATE INDEX series_profile ON series (profile_id);
CREATE INDEX series_root ON series (root_folder_id);
CREATE INDEX series_sort ON series (sort_title);
CREATE INDEX series_tvdb ON series (tvdb_id);

-- episodes
CREATE TABLE episodes_v042 (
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
    last_search_at  INTEGER NOT NULL DEFAULT 0, still_path TEXT NOT NULL DEFAULT '',
    UNIQUE (series_id, season_number, episode_number)
);
INSERT INTO episodes_v042 SELECT * FROM episodes;
DROP TABLE episodes;
ALTER TABLE episodes_v042 RENAME TO episodes;
CREATE INDEX episodes_absolute ON episodes (series_id, absolute_number);
CREATE INDEX episodes_air ON episodes (air_date_utc);
CREATE INDEX episodes_date ON episodes (series_id, air_date);
CREATE INDEX episodes_file ON episodes (file_id);

-- artists
CREATE TABLE artists_v042 (
    id                  INTEGER PRIMARY KEY,
    mbid                TEXT    NOT NULL UNIQUE,
    name                TEXT    NOT NULL,
    sort_name           TEXT    NOT NULL,
    clean_name          TEXT    NOT NULL,
    disambiguation      TEXT    NOT NULL DEFAULT '',
    artist_type         TEXT    NOT NULL DEFAULT '',
    country             TEXT    NOT NULL DEFAULT '',
    overview            TEXT    NOT NULL DEFAULT '',
    genres_json         TEXT    NOT NULL DEFAULT '[]',
    -- alt_names_json: other names release groups use (aliases, "&" / "and").
    alt_names_json      TEXT    NOT NULL DEFAULT '[]',
    ended               INTEGER NOT NULL DEFAULT 0,
    monitored           INTEGER NOT NULL DEFAULT 1,
    -- monitor_new: whether albums that appear later are monitored.
    monitor_new         TEXT    NOT NULL DEFAULT 'all' CHECK (monitor_new IN ('all', 'none')),
    profile_id          INTEGER NOT NULL REFERENCES quality_profiles (id),
    metadata_profile_id INTEGER NOT NULL REFERENCES metadata_profiles (id),
    root_folder_id      INTEGER REFERENCES root_folders (id) ON DELETE SET NULL,
    path                TEXT    NOT NULL,
    allow_discography   INTEGER NOT NULL DEFAULT 0,
    added_at            INTEGER NOT NULL,
    refreshed_at        INTEGER NOT NULL DEFAULT 0,
    last_search_at      INTEGER NOT NULL DEFAULT 0
);
INSERT INTO artists_v042 SELECT * FROM artists;
DROP TABLE artists;
ALTER TABLE artists_v042 RENAME TO artists;
CREATE INDEX artists_clean ON artists (clean_name);
CREATE INDEX artists_metadata_profile ON artists (metadata_profile_id);
CREATE UNIQUE INDEX artists_path ON artists (path);
CREATE INDEX artists_profile ON artists (profile_id);
CREATE INDEX artists_root ON artists (root_folder_id);
CREATE INDEX artists_sort ON artists (sort_name);

-- albums
CREATE TABLE albums_v042 (
    id                   INTEGER PRIMARY KEY,
    artist_id            INTEGER NOT NULL REFERENCES artists (id) ON DELETE CASCADE,
    mbid                 TEXT    NOT NULL UNIQUE,
    title                TEXT    NOT NULL,
    clean_title          TEXT    NOT NULL,
    disambiguation       TEXT    NOT NULL DEFAULT '',
    primary_type         TEXT    NOT NULL DEFAULT 'album',
    secondary_types_json TEXT    NOT NULL DEFAULT '[]',
    -- release_date: first release (YYYY-MM-DD, or YYYY / YYYY-MM when MusicBrainz
    -- knows no more); release_at: the start of that day in the household zone
    -- (0 = unknown).
    release_date         TEXT    NOT NULL DEFAULT '',
    release_at           INTEGER NOT NULL DEFAULT 0,
    year                 INTEGER NOT NULL DEFAULT 0,
    monitored            INTEGER NOT NULL DEFAULT 1,
    -- The edition tracks are matched against; release_locked means the
    -- owner picked it (an import never switches it).
    selected_release_id  INTEGER,
    release_locked       INTEGER NOT NULL DEFAULT 0,
    -- cover_state: '' not fetched yet | cached | none (the archive has no front
    -- cover) | failed.
    cover_state          TEXT    NOT NULL DEFAULT '',
    cover_checked_at     INTEGER NOT NULL DEFAULT 0,
    added_at             INTEGER NOT NULL,
    last_search_at       INTEGER NOT NULL DEFAULT 0,
    -- release_searched_at: when the release-day search ran (0 = not yet).
    release_searched_at  INTEGER NOT NULL DEFAULT 0
);
INSERT INTO albums_v042 SELECT * FROM albums;
DROP TABLE albums;
ALTER TABLE albums_v042 RENAME TO albums;
CREATE INDEX albums_artist ON albums (artist_id, release_date);
CREATE INDEX albums_release ON albums (release_at);

-- tracks
CREATE TABLE tracks_v042 (
    id             INTEGER PRIMARY KEY,
    album_id       INTEGER NOT NULL REFERENCES albums (id) ON DELETE CASCADE,
    release_id     INTEGER NOT NULL REFERENCES album_releases (id) ON DELETE CASCADE,
    mbid           TEXT    NOT NULL DEFAULT '',
    recording_mbid TEXT    NOT NULL DEFAULT '',
    disc           INTEGER NOT NULL DEFAULT 1,
    number         INTEGER NOT NULL,
    -- position: the track's place across all discs (1…track_count).
    position       INTEGER NOT NULL,
    title          TEXT    NOT NULL,
    duration_ms    INTEGER NOT NULL DEFAULT 0,
    file_id        INTEGER REFERENCES media_files (id) ON DELETE SET NULL,
    UNIQUE (release_id, disc, number)
);
INSERT INTO tracks_v042 SELECT * FROM tracks;
DROP TABLE tracks;
ALTER TABLE tracks_v042 RENAME TO tracks;
CREATE INDEX tracks_album ON tracks (album_id);
CREATE INDEX tracks_file ON tracks (file_id);
DELETE FROM sqlite_sequence WHERE name IN ('films', 'series', 'episodes', 'artists', 'albums', 'tracks');
COMMIT;
PRAGMA foreign_keys = ON;
