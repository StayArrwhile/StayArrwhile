-- v0.4.3 · field notes item 128, audit R4-1: an artist remembers how its
-- albums are to be monitored when they are first created ("Only albums
-- released from now on", "None"), until a refresh has created them. It was
-- carried only in the add's refresh job: when that job failed (MusicBrainz
-- busy) the next refresh monitored the whole back catalogue.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
ALTER TABLE artists ADD COLUMN first_monitor TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE artists DROP COLUMN first_monitor;
