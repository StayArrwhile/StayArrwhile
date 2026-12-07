-- Episode files whose episode TMDB renumbered after the file was linked
-- to it. A refresh moves the episode with its file, but the file's name
-- still says the old number, and Plex and Jellyfin read the number from
-- the name. A marked file is renamed to match (in the series' turn, never
-- over another file) when "Rename imported episodes" is on and the new
-- numbering has held for a while; the mark stays until then, so a series
-- that was busy, or renaming turned on later, gets its files renamed at a
-- later refresh. A file that goes takes its mark with it.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
CREATE TABLE renumbered_files (
    media_file_id INTEGER PRIMARY KEY REFERENCES media_files (id) ON DELETE CASCADE,
    -- when its episodes last moved: it's renamed once that has held a while
    marked_at     INTEGER NOT NULL,
    -- the numbers its name says (its episodes' places when first marked,
    -- [{"s":1,"e":2,"a":7}]): back at those, TMDB took the change back
    named_json    TEXT    NOT NULL DEFAULT '[]',
    -- a rename under way: where the file is going, set before it moves and
    -- cleared once its new name is recorded, so one a stop interrupted is
    -- finished (or put right) at the next refresh
    renaming_to   TEXT    NOT NULL DEFAULT '',
    -- why the last try left it under its old name, in plain words with what
    -- to do ('' = none), for the System screen
    problem       TEXT    NOT NULL DEFAULT '',
    problem_at    INTEGER NOT NULL DEFAULT 0
);

-- Episodes TMDB renumbered that can't follow yet: their new place is held
-- by a row TMDB no longer lists that still has a file or a download, or
-- TMDB puts two episodes there. Until they can, the season keeps the
-- numbers it had (nothing is saved over them), and the System screen says
-- why. Each refresh writes them afresh.
CREATE TABLE renumber_held (
    episode_id INTEGER PRIMARY KEY REFERENCES episodes (id) ON DELETE CASCADE,
    series_id  INTEGER NOT NULL REFERENCES series (id) ON DELETE CASCADE,
    problem    TEXT    NOT NULL,
    at         INTEGER NOT NULL
);
CREATE INDEX renumber_held_series ON renumber_held (series_id);

-- +goose Down
DROP TABLE renumber_held;
DROP TABLE renumbered_files;
