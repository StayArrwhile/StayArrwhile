-- Phase 5 · Indexers: Cardigann definitions, FlareSolverr per indexer,
-- cookie auth, per-indexer limits and result caps, the call log behind the
-- health table's sparkbars, and per-day stats.
-- Forward-only: never edit this file once released; add a new migration instead.
-- Timestamps are UTC unix milliseconds; days are YYYY-MM-DD text (UTC).

-- +goose Up
-- definition_id names a Cardigann definition (bundled or in /config/definitions).
ALTER TABLE indexers ADD COLUMN definition_id TEXT NOT NULL DEFAULT '';
-- settings_json holds a definition's non-secret settings (e.g. sort order);
-- passwords and cookies live in secrets.
ALTER TABLE indexers ADD COLUMN settings_json TEXT NOT NULL DEFAULT '{}';
-- auth: apikey | cookie | login | none.
ALTER TABLE indexers ADD COLUMN auth TEXT NOT NULL DEFAULT 'apikey';
ALTER TABLE indexers ADD COLUMN flaresolverr INTEGER NOT NULL DEFAULT 0;
-- Limits per rolling hour; 0 means no limit.
ALTER TABLE indexers ADD COLUMN query_limit INTEGER NOT NULL DEFAULT 0;
ALTER TABLE indexers ADD COLUMN grab_limit INTEGER NOT NULL DEFAULT 0;
-- The most results one search keeps from this indexer.
ALTER TABLE indexers ADD COLUMN result_limit INTEGER NOT NULL DEFAULT 100;
-- RSS sync for this indexer at most every N minutes (0 = every sync).
ALTER TABLE indexers ADD COLUMN rss_interval_min INTEGER NOT NULL DEFAULT 0;
-- What rss_interval_min was before a storm-warning fix changed it (-1 = not changed).
ALTER TABLE indexers ADD COLUMN rss_interval_before INTEGER NOT NULL DEFAULT -1;
ALTER TABLE indexers ADD COLUMN updated_at INTEGER NOT NULL DEFAULT 0;

-- reason: '' | rate_limited | error | login | captcha | challenge.
ALTER TABLE indexer_status ADD COLUMN reason TEXT NOT NULL DEFAULT '';
ALTER TABLE indexer_status ADD COLUMN last_error_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE indexer_status ADD COLUMN last_ok_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE indexer_status ADD COLUMN disabled_by_user_at INTEGER NOT NULL DEFAULT 0;

-- One row per call to an indexer, kept for 8 days: limits, the 24-hour
-- sparkbars and the success rate read it. kind: query | rss | grab | test.
CREATE TABLE indexer_calls (
    id          INTEGER PRIMARY KEY,
    indexer_id  INTEGER NOT NULL REFERENCES indexers (id) ON DELETE CASCADE,
    at          INTEGER NOT NULL,
    kind        TEXT    NOT NULL CHECK (kind IN ('query', 'rss', 'grab', 'test')),
    ok          INTEGER NOT NULL,
    ms          INTEGER NOT NULL DEFAULT 0,
    status      INTEGER NOT NULL DEFAULT 0,
    results     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX indexer_calls_at ON indexer_calls (indexer_id, at);

-- Per-day totals, kept for good.
CREATE TABLE indexer_stats (
    indexer_id INTEGER NOT NULL REFERENCES indexers (id) ON DELETE CASCADE,
    day        TEXT    NOT NULL,
    queries    INTEGER NOT NULL DEFAULT 0,
    grabs      INTEGER NOT NULL DEFAULT 0,
    failures   INTEGER NOT NULL DEFAULT 0,
    total_ms   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (indexer_id, day)
);

-- +goose Down
DROP TABLE indexer_stats;
DROP INDEX indexer_calls_at;
DROP TABLE indexer_calls;
ALTER TABLE indexer_status DROP COLUMN disabled_by_user_at;
ALTER TABLE indexer_status DROP COLUMN last_ok_at;
ALTER TABLE indexer_status DROP COLUMN last_error_at;
ALTER TABLE indexer_status DROP COLUMN reason;
ALTER TABLE indexers DROP COLUMN updated_at;
ALTER TABLE indexers DROP COLUMN rss_interval_before;
ALTER TABLE indexers DROP COLUMN rss_interval_min;
ALTER TABLE indexers DROP COLUMN result_limit;
ALTER TABLE indexers DROP COLUMN grab_limit;
ALTER TABLE indexers DROP COLUMN query_limit;
ALTER TABLE indexers DROP COLUMN flaresolverr;
ALTER TABLE indexers DROP COLUMN auth;
ALTER TABLE indexers DROP COLUMN settings_json;
ALTER TABLE indexers DROP COLUMN definition_id;
