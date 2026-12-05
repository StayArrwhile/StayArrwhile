-- v0.3.2 · Title pages (field notes F24, F25 phase 2) and "Add with…" (item 56).
-- Forward-only: never edit this file once released; add a new migration instead.
--
-- Collections: each film remembers the TMDB collection it belongs to (0 =
-- none), filled in by the metadata refresh. collection_checked_at is when
-- that was last looked up, so films added before this release are known
-- (0) and get one refresh after the upgrade. The collection's own facts
-- (its name and its films) are kept once per collection, so the Films
-- page's Collections row and a film's "2 of 3 here" read only the database.
--
-- Episodes keep TMDB's still for the episode rows.
--
-- Requests keep how the title is to be added when "Add with…" chose
-- something other than the defaults (options_json: rootFolderId, monitored,
-- futureSeasons, searchNow; '{}' = the defaults), and who asked when an
-- admin asked on someone's behalf (added_by: a user id, 0 = they asked
-- themselves). add_choices is each person's last choice per kind.

-- +goose Up
ALTER TABLE films ADD COLUMN collection_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE films ADD COLUMN collection_checked_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE films ADD COLUMN tagline TEXT NOT NULL DEFAULT '';
CREATE INDEX films_collection ON films (collection_id);
-- The films still to look up, for the one catch-up after the upgrade.
CREATE INDEX films_collection_unchecked ON films (id) WHERE collection_checked_at = 0;

CREATE TABLE collections (
    tmdb_id       INTEGER PRIMARY KEY,
    name          TEXT    NOT NULL,
    overview      TEXT    NOT NULL DEFAULT '',
    poster_path   TEXT    NOT NULL DEFAULT '',
    backdrop_path TEXT    NOT NULL DEFAULT '',
    -- parts_json: the TMDB ids of its films, in release order ([] until read).
    parts_json    TEXT    NOT NULL DEFAULT '[]',
    refreshed_at  INTEGER NOT NULL DEFAULT 0
);

ALTER TABLE episodes ADD COLUMN still_path TEXT NOT NULL DEFAULT '';

ALTER TABLE requests ADD COLUMN options_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE requests ADD COLUMN added_by INTEGER NOT NULL DEFAULT 0;

CREATE TABLE add_choices (
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN ('film', 'series')),
    choice_json TEXT    NOT NULL,
    updated_at  INTEGER NOT NULL,
    PRIMARY KEY (user_id, kind)
);

-- +goose Down
DROP TABLE add_choices;
ALTER TABLE requests DROP COLUMN added_by;
ALTER TABLE requests DROP COLUMN options_json;
ALTER TABLE episodes DROP COLUMN still_path;
DROP TABLE collections;
DROP INDEX films_collection_unchecked;
DROP INDEX films_collection;
ALTER TABLE films DROP COLUMN tagline;
ALTER TABLE films DROP COLUMN collection_checked_at;
ALTER TABLE films DROP COLUMN collection_id;
