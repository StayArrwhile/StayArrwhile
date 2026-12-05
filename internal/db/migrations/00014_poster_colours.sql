-- v0.2.2 · Colour from the poster (field notes F3).
-- Forward-only: never edit this file once released; add a new migration instead.
--
-- The Overview's accent follows the latest arrival's poster. Its dominant
-- colour is worked out once per poster (TMDB path), already clamped to the
-- token palette's contrast range, and kept here. accent '' means the poster
-- has no usable colour (greys), so the house accent applies and it isn't
-- worked out again.

-- +goose Up
CREATE TABLE poster_colours (
    path   TEXT    PRIMARY KEY,
    accent TEXT    NOT NULL DEFAULT '',
    light  TEXT    NOT NULL DEFAULT '',
    at     INTEGER NOT NULL
);

-- +goose Down
DROP TABLE poster_colours;
