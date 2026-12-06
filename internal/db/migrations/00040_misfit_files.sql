-- v0.4.5 · Files that don't fit their profile: a film's or an episode's
-- file that breaks its title's profile as the profile stands today (a
-- quality it doesn't take that no upgrade will replace, a size well over
-- its quality's limit, or formats scored below zero pulling its score under
-- the minimum). The check (decision.CheckFit) runs with the files' scores
-- (the rescore_files job) and at every import.
-- Forward-only: never edit this file once released; add a new migration instead.
--
-- misfit_files: one row per file that doesn't fit; a file that fits has
-- none, and the row goes with its file (replaced, upgraded or deleted).
--   reasons_json  [{"code", "text"}]: how it breaks the profile, in words
--   checked_at    when the check last found it so (ms)
--   asked_at      when a Needs you card named it (0: not yet); a card's
--                 "Not now" keeps it off the card while its reasons stand
--   kept          1: the owner chose to keep this file as it is (Import
--                 anyway, a release grabbed by hand despite its reasons, or
--                 Keep this file): it is shown, never offered for a replace
--   searched_at   when a search for a copy that fits last ran (0: never)
--   search_note   why that search took nothing ('' when none ran or it took one)

-- +goose Up
CREATE TABLE misfit_files (
    file_id      INTEGER PRIMARY KEY REFERENCES media_files (id) ON DELETE CASCADE,
    reasons_json TEXT    NOT NULL,
    checked_at   INTEGER NOT NULL,
    asked_at     INTEGER NOT NULL DEFAULT 0,
    kept         INTEGER NOT NULL DEFAULT 0,
    searched_at  INTEGER NOT NULL DEFAULT 0,
    search_note  TEXT    NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE misfit_files;
