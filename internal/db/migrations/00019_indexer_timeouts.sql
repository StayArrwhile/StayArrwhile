-- v0.4.0 · item 67: an indexer's own search timeout (Indexers · the
-- indexer's settings). 0 uses the default: the search timeout from
-- Settings · Indexers, or, for an indexer routed through FlareSolverr,
-- FlareSolverr's timeout plus a margin (time spent waiting in StayArrwhile's
-- FlareSolverr queue doesn't count against it).
-- Forward-only: never edit this file once released; add a new migration instead.

-- +goose Up
ALTER TABLE indexers ADD COLUMN search_timeout_s INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE indexers DROP COLUMN search_timeout_s;
