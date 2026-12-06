-- v0.4.5 · Replacing a file that doesn't fit its profile with a copy that
-- does (the title page, a Needs you card, Select mode).
-- Forward-only: never edit this file once released; add a new migration instead.
--
-- misfit_files.replace_wanted: a person asked for this file to be replaced
--   (a card's "Replace", Select mode's); the "Replace files that don't fit"
--   job searches for it, a few at a time. 0: not asked; 1: a copy at the
--   file's own resolution; 2: a lower quality too.
--
-- fit_replaced: one row per file that came in by a replace, kept when the
-- file goes (no link to media_files): the title page says "Replaced on
-- <date>, from <release>", and a file that came in this way is never
-- offered for a replace again in bulk or on a card, only on its own page.
--   item_kind, item_id  the film, or an episode
--   replaced_at         when it went in (ms)
--   from_release        the release name of the file it replaced
--   from_reasons_json   why that file didn't fit ([{"code", "text"}])

-- +goose Up
ALTER TABLE misfit_files ADD COLUMN replace_wanted INTEGER NOT NULL DEFAULT 0;
CREATE TABLE fit_replaced (
    file_id           INTEGER PRIMARY KEY,
    item_kind         TEXT    NOT NULL CHECK (item_kind IN ('film', 'episode')),
    item_id           INTEGER NOT NULL,
    replaced_at       INTEGER NOT NULL,
    from_release      TEXT    NOT NULL,
    from_reasons_json TEXT    NOT NULL
);
CREATE INDEX fit_replaced_item ON fit_replaced (item_kind, item_id, replaced_at);

-- +goose Down
DROP TABLE fit_replaced;
ALTER TABLE misfit_files DROP COLUMN replace_wanted;
