-- v0.4.5 · Replacing a file that doesn't fit its profile with a copy that
-- does (the title page's Replace).
-- Forward-only: never edit this file once released; add a new migration instead.
--
-- fit_replaced: one row per file that came in by a replace, kept when the
-- file goes: the title page says "Replaced on <date>, from <release>".
--   file_id             the file that came in; NULL once it is gone (a
--                       file's id may be handed out again, and the record
--                       mustn't pass to the file that gets it)
--   item_kind, item_id  the film, or an episode
--   replaced_at         when it went in (ms)
--   from_release        the release name of the file it replaced
--   from_reasons_json   why that file didn't fit ([{"code", "text"}])

-- +goose Up
CREATE TABLE fit_replaced (
    id                INTEGER PRIMARY KEY,
    file_id           INTEGER UNIQUE REFERENCES media_files (id) ON DELETE SET NULL,
    item_kind         TEXT    NOT NULL CHECK (item_kind IN ('film', 'episode')),
    item_id           INTEGER NOT NULL,
    replaced_at       INTEGER NOT NULL,
    from_release      TEXT    NOT NULL,
    from_reasons_json TEXT    NOT NULL
);
CREATE INDEX fit_replaced_item ON fit_replaced (item_kind, item_id, replaced_at);

-- +goose Down
DROP TABLE fit_replaced;
