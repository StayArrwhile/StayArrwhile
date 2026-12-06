-- The music inbox (public issue #93): unsorted music dropped into a music
-- root folder's inbox is looked at, identified on MusicBrainz and filed into
-- Artist/Album folders. One row per album found there: a folder, or the
-- loose tracks of one album; what it was identified as, the best guesses,
-- and the plan for filing it (every file's old and new path).
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
CREATE TABLE music_inbox (
    id             INTEGER PRIMARY KEY,
    root_folder_id INTEGER NOT NULL REFERENCES root_folders (id) ON DELETE CASCADE,
    -- the folder's path; loose tracks: the inbox's path, "#", their album
    unit_key       TEXT    NOT NULL UNIQUE,
    path           TEXT    NOT NULL,
    name           TEXT    NOT NULL,
    loose          INTEGER NOT NULL DEFAULT 0,
    files          INTEGER NOT NULL DEFAULT 0,
    size           INTEGER NOT NULL DEFAULT 0,
    -- the files' paths, sizes and times at the look: a change since means
    -- it is looked at again before anything is filed
    stamp          TEXT    NOT NULL DEFAULT '',
    -- new | waiting | sure | unsure | unknown | had | filing | filed | failed | ignored
    state          TEXT    NOT NULL DEFAULT 'new',
    note           TEXT    NOT NULL DEFAULT '',
    artist         TEXT    NOT NULL DEFAULT '',
    album          TEXT    NOT NULL DEFAULT '',
    year           INTEGER NOT NULL DEFAULT 0,
    found_from     TEXT    NOT NULL DEFAULT '',
    guesses_json   TEXT    NOT NULL DEFAULT '[]',
    plan_json      TEXT    NOT NULL DEFAULT '{}',
    found_at       INTEGER NOT NULL,
    seen_at        INTEGER NOT NULL,
    looked_at      INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX music_inbox_state ON music_inbox (state, root_folder_id);

-- +goose Down
DROP TABLE music_inbox;
