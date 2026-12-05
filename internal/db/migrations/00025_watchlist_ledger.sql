-- v0.4.3 · field notes item 134, R10-1: the Plex watchlist ledger belongs
-- to the person and the title, not to the server row. It was keyed by
-- (user, server, guid) with the server ON DELETE CASCADE, so removing and
-- reconnecting Plex (to fix a token or an address) wiped it, and the next
-- sync asked again for every watchlist title, declined, withdrawn and
-- watched-then-deleted ones too. A Plex guid is the same on every server of
-- the account, so the ledger is now keyed by (user, guid); server_id says
-- which server saw it last and is no longer tied to the server's row.
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
CREATE TABLE watchlist_ledger (
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    server_id  INTEGER NOT NULL,
    guid       TEXT    NOT NULL,
    kind       TEXT    NOT NULL,
    tmdb_id    INTEGER NOT NULL DEFAULT 0,
    title      TEXT    NOT NULL,
    year       INTEGER NOT NULL DEFAULT 0,
    outcome    TEXT    NOT NULL,
    request_id INTEGER REFERENCES requests (id) ON DELETE SET NULL,
    first_seen INTEGER NOT NULL,
    last_seen  INTEGER NOT NULL,
    PRIMARY KEY (user_id, guid)
);
-- One row per person and title: the one seen last wins, keeping the
-- earliest first_seen.
INSERT INTO watchlist_ledger (user_id, server_id, guid, kind, tmdb_id, title, year, outcome, request_id, first_seen, last_seen)
SELECT w.user_id, w.server_id, w.guid, w.kind, w.tmdb_id, w.title, w.year, w.outcome, w.request_id,
       (SELECT min(f.first_seen) FROM watchlist_items f WHERE f.user_id = w.user_id AND f.guid = w.guid), w.last_seen
FROM watchlist_items w
WHERE w.rowid = (SELECT l.rowid FROM watchlist_items l WHERE l.user_id = w.user_id AND l.guid = w.guid
                 ORDER BY l.last_seen DESC, l.rowid DESC LIMIT 1);
DROP INDEX IF EXISTS watchlist_items_request;
DROP TABLE watchlist_items;
ALTER TABLE watchlist_ledger RENAME TO watchlist_items;
CREATE INDEX watchlist_items_request ON watchlist_items (request_id);

-- +goose Down
CREATE TABLE watchlist_old (
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    server_id  INTEGER NOT NULL REFERENCES media_servers (id) ON DELETE CASCADE,
    guid       TEXT    NOT NULL,
    kind       TEXT    NOT NULL,
    tmdb_id    INTEGER NOT NULL DEFAULT 0,
    title      TEXT    NOT NULL,
    year       INTEGER NOT NULL DEFAULT 0,
    outcome    TEXT    NOT NULL,
    request_id INTEGER REFERENCES requests (id) ON DELETE SET NULL,
    first_seen INTEGER NOT NULL,
    last_seen  INTEGER NOT NULL,
    PRIMARY KEY (user_id, server_id, guid)
);
INSERT INTO watchlist_old SELECT w.* FROM watchlist_items w WHERE w.server_id IN (SELECT id FROM media_servers);
DROP INDEX IF EXISTS watchlist_items_request;
DROP TABLE watchlist_items;
ALTER TABLE watchlist_old RENAME TO watchlist_items;
CREATE INDEX watchlist_items_request ON watchlist_items (request_id);
