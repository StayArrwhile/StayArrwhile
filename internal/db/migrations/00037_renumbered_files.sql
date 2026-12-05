-- Episode files whose episode TMDB renumbered after the file was linked
-- to it. A refresh moves the episode with its file, but the file's name
-- still says the old number, and Plex and Jellyfin read the number from
-- the name. A marked file is renamed to match (in the series' turn, never
-- over another file) when "Rename imported episodes" is on; the mark stays
-- until it is, so a series that was busy, or renaming turned on later,
-- gets its files renamed at a later refresh. A file that goes takes its
-- mark with it.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
CREATE TABLE renumbered_files (
    media_file_id INTEGER PRIMARY KEY REFERENCES media_files (id) ON DELETE CASCADE,
    marked_at     INTEGER NOT NULL
);

-- +goose Down
DROP TABLE renumbered_files;
