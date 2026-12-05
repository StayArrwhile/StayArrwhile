-- Phase 8 · Music: artists, albums (MusicBrainz release groups), their
-- releases (editions) and tracks, metadata profiles, music size limits,
-- the MusicBrainz request log and music categories for indexers and clients.
-- Forward-only: never edit this file once released; add a new migration instead.
-- Timestamps are UTC unix milliseconds; dates are YYYY-MM-DD text.

-- +goose Up
-- Metadata profiles: which release types an artist's albums include.
-- types_json lists any of album, ep, single, live, compilation, other
-- (soundtracks, remixes, demos, spoken word…). A release group is taken
-- when its primary type is listed and each of its secondary types is.
CREATE TABLE metadata_profiles (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    types_json TEXT    NOT NULL,
    created_at INTEGER NOT NULL
);

CREATE TABLE artists (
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
CREATE UNIQUE INDEX artists_path ON artists (path);
CREATE INDEX artists_sort ON artists (sort_name);
CREATE INDEX artists_clean ON artists (clean_name);

-- Albums are MusicBrainz release groups.
CREATE TABLE albums (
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
CREATE INDEX albums_artist ON albums (artist_id, release_date);
CREATE INDEX albums_release ON albums (release_at);

-- Releases are an album's editions (country, format, date, track list).
CREATE TABLE album_releases (
    id             INTEGER PRIMARY KEY,
    album_id       INTEGER NOT NULL REFERENCES albums (id) ON DELETE CASCADE,
    mbid           TEXT    NOT NULL UNIQUE,
    title          TEXT    NOT NULL,
    disambiguation TEXT    NOT NULL DEFAULT '',
    status         TEXT    NOT NULL DEFAULT '',
    country        TEXT    NOT NULL DEFAULT '',
    date           TEXT    NOT NULL DEFAULT '',
    -- formats: the media, e.g. "CD", "Digital Media", "2×CD", "12\" Vinyl".
    formats        TEXT    NOT NULL DEFAULT '',
    label          TEXT    NOT NULL DEFAULT '',
    track_count    INTEGER NOT NULL DEFAULT 0,
    disc_count     INTEGER NOT NULL DEFAULT 1,
    duration_ms    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX album_releases_album ON album_releases (album_id);

CREATE TABLE tracks (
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
CREATE INDEX tracks_album ON tracks (album_id);
CREATE INDEX tracks_file ON tracks (file_id);

-- Music size limits (MB per minute of playing time).
CREATE TABLE music_quality_definitions (
    quality_id     INTEGER PRIMARY KEY,
    title          TEXT    NOT NULL,
    min_size       REAL    NOT NULL DEFAULT 0,
    preferred_size REAL    NOT NULL DEFAULT 0,
    max_size       REAL    NOT NULL DEFAULT 0
);

-- Indexers search audio categories for albums; clients file them apart.
ALTER TABLE indexers ADD COLUMN music_categories_json TEXT NOT NULL DEFAULT '[3000]';
ALTER TABLE download_clients ADD COLUMN music_category TEXT NOT NULL DEFAULT 'stayarr-music';

-- History rows for albums name the artist, so an artist page reads its
-- history in one query.
ALTER TABLE history ADD COLUMN artist_id INTEGER NOT NULL DEFAULT 0;
CREATE INDEX history_artist ON history (artist_id, at);

-- +goose Down
DROP INDEX history_artist;
ALTER TABLE history DROP COLUMN artist_id;
ALTER TABLE download_clients DROP COLUMN music_category;
ALTER TABLE indexers DROP COLUMN music_categories_json;
DROP TABLE music_quality_definitions;
DROP TABLE tracks;
DROP TABLE album_releases;
DROP TABLE albums;
DROP TABLE artists;
DROP TABLE metadata_profiles;
