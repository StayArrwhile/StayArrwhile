-- v0.4.1 · F29: a title's History gets a line when the owner changes it in
-- bulk (quality profile, monitoring, subtitle profile; data_json says what,
-- from and to). SQLite can't widen a CHECK, so the table is rebuilt with
-- the same columns, rows and indexes and one more event, 'changed'.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
CREATE TABLE history_v041 (
    id           INTEGER PRIMARY KEY,
    at           INTEGER NOT NULL,
    item_kind    TEXT    NOT NULL,
    item_id      INTEGER NOT NULL,
    event        TEXT    NOT NULL CHECK (event IN ('grabbed', 'imported', 'upgraded', 'failed', 'deleted', 'renamed', 'blocked', 'subtitle', 'ignored', 'changed')),
    source_title TEXT    NOT NULL DEFAULT '',
    quality_id   INTEGER NOT NULL DEFAULT 0,
    data_json    TEXT    NOT NULL DEFAULT '{}',
    download_id  INTEGER REFERENCES downloads (id) ON DELETE SET NULL,
    series_id    INTEGER NOT NULL DEFAULT 0,
    artist_id    INTEGER NOT NULL DEFAULT 0
);
INSERT INTO history_v041 (id, at, item_kind, item_id, event, source_title, quality_id, data_json, download_id, series_id, artist_id)
SELECT id, at, item_kind, item_id, event, source_title, quality_id, data_json, download_id, series_id, artist_id FROM history;
DROP TABLE history;
ALTER TABLE history_v041 RENAME TO history;
CREATE INDEX history_item ON history (item_kind, item_id, at);
CREATE INDEX history_at ON history (at);
CREATE INDEX history_series ON history (series_id, at);
CREATE INDEX history_artist ON history (artist_id, at);

-- +goose Down
DELETE FROM history WHERE event = 'changed';
CREATE TABLE history_v040 (
    id           INTEGER PRIMARY KEY,
    at           INTEGER NOT NULL,
    item_kind    TEXT    NOT NULL,
    item_id      INTEGER NOT NULL,
    event        TEXT    NOT NULL CHECK (event IN ('grabbed', 'imported', 'upgraded', 'failed', 'deleted', 'renamed', 'blocked', 'subtitle', 'ignored')),
    source_title TEXT    NOT NULL DEFAULT '',
    quality_id   INTEGER NOT NULL DEFAULT 0,
    data_json    TEXT    NOT NULL DEFAULT '{}',
    download_id  INTEGER REFERENCES downloads (id) ON DELETE SET NULL,
    series_id    INTEGER NOT NULL DEFAULT 0,
    artist_id    INTEGER NOT NULL DEFAULT 0
);
INSERT INTO history_v040 SELECT id, at, item_kind, item_id, event, source_title, quality_id, data_json, download_id, series_id, artist_id FROM history;
DROP TABLE history;
ALTER TABLE history_v040 RENAME TO history;
CREATE INDEX history_item ON history (item_kind, item_id, at);
CREATE INDEX history_at ON history (at);
CREATE INDEX history_series ON history (series_id, at);
CREATE INDEX history_artist ON history (artist_id, at);
