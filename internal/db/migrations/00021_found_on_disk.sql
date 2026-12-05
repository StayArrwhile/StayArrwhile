-- v0.4.1 · item 97: files and folders in a root folder that no title owns,
-- found by the disk scan (Found on disk). path is the folder, or the video
-- file itself when it sits loose in the root. The match is the suggestion
-- (TMDB), with a confidence from 0 to 100; status ignored keeps it out of
-- the list. A row goes when its title is added, or when the path is gone.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
CREATE TABLE found_on_disk (
    id             INTEGER PRIMARY KEY,
    kind           TEXT    NOT NULL CHECK (kind IN ('film', 'tv', 'music')),
    root_folder_id INTEGER NOT NULL REFERENCES root_folders (id) ON DELETE CASCADE,
    path           TEXT    NOT NULL UNIQUE,
    loose          INTEGER NOT NULL DEFAULT 0,
    name           TEXT    NOT NULL,
    title          TEXT    NOT NULL DEFAULT '',
    year           INTEGER NOT NULL DEFAULT 0,
    quality_id     INTEGER NOT NULL DEFAULT 0,
    size           INTEGER NOT NULL DEFAULT 0,
    files          INTEGER NOT NULL DEFAULT 0,
    video_path     TEXT    NOT NULL DEFAULT '',
    match_tmdb_id  INTEGER NOT NULL DEFAULT 0,
    match_title    TEXT    NOT NULL DEFAULT '',
    match_year     INTEGER NOT NULL DEFAULT 0,
    match_poster   TEXT    NOT NULL DEFAULT '',
    confidence     INTEGER NOT NULL DEFAULT 0,
    status         TEXT    NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'ignored')),
    note           TEXT    NOT NULL DEFAULT '',
    found_at       INTEGER NOT NULL,
    seen_at        INTEGER NOT NULL
);
CREATE INDEX found_on_disk_match ON found_on_disk (kind, match_tmdb_id);

-- +goose Down
DROP TABLE found_on_disk;
