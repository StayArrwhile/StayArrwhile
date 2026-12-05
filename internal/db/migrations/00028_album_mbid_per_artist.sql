-- v0.4.3 · field notes item 136, audit D1-4: an album's MusicBrainz id is
-- unique per artist, not across the library. A release group credited to
-- two library artists (a collaboration, a split) is listed for both, and
-- the second artist's add, and every refresh of it after, failed on
-- "UNIQUE constraint failed: albums.mbid", so none of that artist's albums
-- got an edition and none was ever wanted or searched. An edition's id is
-- likewise unique per album: saved for the second artist's album, it used
-- to move the shared group's editions away from the first's.
--
-- albums and album_releases are rebuilt with the same columns, rows and
-- indexes (and id AUTOINCREMENT, as 00022 made it), and the new unique keys.
-- As in 00022, with foreign keys off, on goose's one connection, in its own
-- transaction; nothing is deleted.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose NO TRANSACTION
-- +goose Up
PRAGMA foreign_keys = OFF;
BEGIN IMMEDIATE;

CREATE TABLE albums_v043b (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    artist_id            INTEGER NOT NULL REFERENCES artists (id) ON DELETE CASCADE,
    mbid                 TEXT    NOT NULL,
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
    release_searched_at  INTEGER NOT NULL DEFAULT 0,
    UNIQUE (artist_id, mbid)
);
INSERT INTO albums_v043b SELECT * FROM albums;
-- Keep the id sequence 00022 set (above every id still named elsewhere).
CREATE TEMP TABLE albums_seq AS SELECT coalesce(max(seq), 0) AS seq FROM sqlite_sequence WHERE name = 'albums';
DROP TABLE albums;
ALTER TABLE albums_v043b RENAME TO albums;
CREATE INDEX albums_artist ON albums (artist_id, release_date);
CREATE INDEX albums_release ON albums (release_at);
CREATE INDEX albums_mbid ON albums (mbid);

CREATE TABLE album_releases_v043b (
    id             INTEGER PRIMARY KEY,
    album_id       INTEGER NOT NULL REFERENCES albums (id) ON DELETE CASCADE,
    mbid           TEXT    NOT NULL,
    title          TEXT    NOT NULL,
    disambiguation TEXT    NOT NULL DEFAULT '',
    status         TEXT    NOT NULL DEFAULT '',
    country        TEXT    NOT NULL DEFAULT '',
    date           TEXT    NOT NULL DEFAULT '',
    -- formats: the media, e.g. "CD", "Digital Media", "2×CD", "12-inch Vinyl".
    formats        TEXT    NOT NULL DEFAULT '',
    label          TEXT    NOT NULL DEFAULT '',
    track_count    INTEGER NOT NULL DEFAULT 0,
    disc_count     INTEGER NOT NULL DEFAULT 1,
    duration_ms    INTEGER NOT NULL DEFAULT 0,
    UNIQUE (album_id, mbid)
);
INSERT INTO album_releases_v043b SELECT * FROM album_releases;
DROP TABLE album_releases;
ALTER TABLE album_releases_v043b RENAME TO album_releases;
CREATE INDEX album_releases_album ON album_releases (album_id);

DELETE FROM sqlite_sequence WHERE name IN ('albums', 'albums_v043b');
INSERT INTO sqlite_sequence (name, seq) SELECT 'albums', max(coalesce((SELECT seq FROM albums_seq), 0), coalesce((SELECT max(id) FROM albums), 0));
DROP TABLE albums_seq;
COMMIT;
PRAGMA foreign_keys = ON;

-- +goose Down
-- Back to one album (and one edition) per MusicBrainz id: a second artist's
-- copy of a shared album goes, with its editions and tracks.
PRAGMA foreign_keys = OFF;
BEGIN IMMEDIATE;

CREATE TABLE albums_v043a (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    artist_id            INTEGER NOT NULL REFERENCES artists (id) ON DELETE CASCADE,
    mbid                 TEXT    NOT NULL UNIQUE,
    title                TEXT    NOT NULL,
    clean_title          TEXT    NOT NULL,
    disambiguation       TEXT    NOT NULL DEFAULT '',
    primary_type         TEXT    NOT NULL DEFAULT 'album',
    secondary_types_json TEXT    NOT NULL DEFAULT '[]',
    release_date         TEXT    NOT NULL DEFAULT '',
    release_at           INTEGER NOT NULL DEFAULT 0,
    year                 INTEGER NOT NULL DEFAULT 0,
    monitored            INTEGER NOT NULL DEFAULT 1,
    selected_release_id  INTEGER,
    release_locked       INTEGER NOT NULL DEFAULT 0,
    cover_state          TEXT    NOT NULL DEFAULT '',
    cover_checked_at     INTEGER NOT NULL DEFAULT 0,
    added_at             INTEGER NOT NULL,
    last_search_at       INTEGER NOT NULL DEFAULT 0,
    release_searched_at  INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO albums_v043a SELECT * FROM albums ORDER BY id;
CREATE TEMP TABLE albums_seq AS SELECT coalesce(max(seq), 0) AS seq FROM sqlite_sequence WHERE name = 'albums';
DROP TABLE albums;
ALTER TABLE albums_v043a RENAME TO albums;
CREATE INDEX albums_artist ON albums (artist_id, release_date);
CREATE INDEX albums_release ON albums (release_at);

CREATE TABLE album_releases_v043a (
    id             INTEGER PRIMARY KEY,
    album_id       INTEGER NOT NULL REFERENCES albums (id) ON DELETE CASCADE,
    mbid           TEXT    NOT NULL UNIQUE,
    title          TEXT    NOT NULL,
    disambiguation TEXT    NOT NULL DEFAULT '',
    status         TEXT    NOT NULL DEFAULT '',
    country        TEXT    NOT NULL DEFAULT '',
    date           TEXT    NOT NULL DEFAULT '',
    formats        TEXT    NOT NULL DEFAULT '',
    label          TEXT    NOT NULL DEFAULT '',
    track_count    INTEGER NOT NULL DEFAULT 0,
    disc_count     INTEGER NOT NULL DEFAULT 1,
    duration_ms    INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO album_releases_v043a SELECT * FROM album_releases WHERE album_id IN (SELECT id FROM albums) ORDER BY id;
DROP TABLE album_releases;
ALTER TABLE album_releases_v043a RENAME TO album_releases;
CREATE INDEX album_releases_album ON album_releases (album_id);
DELETE FROM tracks WHERE album_id NOT IN (SELECT id FROM albums) OR release_id NOT IN (SELECT id FROM album_releases);

DELETE FROM sqlite_sequence WHERE name IN ('albums', 'albums_v043a');
INSERT INTO sqlite_sequence (name, seq) SELECT 'albums', max(coalesce((SELECT seq FROM albums_seq), 0), coalesce((SELECT max(id) FROM albums), 0));
DROP TABLE albums_seq;
COMMIT;
PRAGMA foreign_keys = ON;
