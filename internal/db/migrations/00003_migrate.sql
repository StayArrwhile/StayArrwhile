-- Phase 3 · Import from the existing *arr stack.
-- Forward-only: never edit this file once released; add a new migration instead.
-- Timestamps are UTC unix milliseconds.

-- +goose Up

-- One scan of the old apps and, once confirmed, its import.
--   planned  → a dry run: snapshot + plan, nothing written to the library
--   queued / running → the import job is working through the plan
--   done / failed / cancelled → finished; report_json says what happened
-- A newer scan supersedes a planned run (status 'superseded').
CREATE TABLE migrate_runs (
    id             INTEGER PRIMARY KEY,
    started_at     INTEGER NOT NULL,
    scanned_at     INTEGER NOT NULL DEFAULT 0,
    confirmed_at   INTEGER NOT NULL DEFAULT 0,
    finished_at    INTEGER NOT NULL DEFAULT 0,
    -- source_json: the apps that were read (kind, URL, version). No secrets.
    source_json    TEXT    NOT NULL DEFAULT '[]',
    -- snapshot: gzip JSON of everything read from the old apps. Secret
    -- values are replaced by refs into the secrets table before it is stored.
    snapshot       BLOB,
    plan_json      TEXT    NOT NULL DEFAULT '{}',
    decisions_json TEXT    NOT NULL DEFAULT '{}',
    status         TEXT    NOT NULL DEFAULT 'scanning' CHECK (status IN ('scanning', 'planned', 'superseded', 'queued', 'running', 'done', 'failed', 'cancelled')),
    progress_json  TEXT    NOT NULL DEFAULT '{}',
    report_json    TEXT    NOT NULL DEFAULT '{}',
    error          TEXT    NOT NULL DEFAULT '',
    job_id         INTEGER REFERENCES jobs (id) ON DELETE SET NULL
);
CREATE INDEX migrate_runs_status ON migrate_runs (status, id);

-- The import ledger: one row per thing read from an old app, written in the
-- same transaction as the library rows it produced. It makes the run
-- resumable (a row here means "already done") and is the source of the
-- report. Rows are keyed by the old app (its URL) and the item's id there,
-- so a later import never brings the same item over twice.
--
-- outcome:
--   imported → a new StayArrwhile row (target_id)
--   merged   → folded into an existing StayArrwhile row (target_id)
--   carried  → kept here, whole, for a later phase (payload_json): series
--              (phase 4), indexer proxies (phase 5), Seerr users and requests
--              (phase 6), Bazarr profiles (phase 7), artists (phase 8)
--   skipped  → deliberately left behind (reason)
--   failed   → could not be brought over (reason)
-- consumed_at is set when a later phase turns a carried row into real rows.
CREATE TABLE migrate_items (
    source       TEXT    NOT NULL,
    kind         TEXT    NOT NULL,
    source_id    TEXT    NOT NULL,
    run_id       INTEGER NOT NULL REFERENCES migrate_runs (id) ON DELETE CASCADE,
    app          TEXT    NOT NULL,
    title        TEXT    NOT NULL DEFAULT '',
    outcome      TEXT    NOT NULL CHECK (outcome IN ('imported', 'merged', 'carried', 'skipped', 'failed')),
    target_id    INTEGER,
    reason       TEXT    NOT NULL DEFAULT '',
    payload_json TEXT    NOT NULL DEFAULT '',
    at           INTEGER NOT NULL,
    consumed_at  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (source, kind, source_id)
);
CREATE INDEX migrate_items_run ON migrate_items (run_id, kind);
CREATE INDEX migrate_items_carried ON migrate_items (kind, outcome, consumed_at);

-- +goose Down
DROP TABLE migrate_items;
DROP TABLE migrate_runs;
