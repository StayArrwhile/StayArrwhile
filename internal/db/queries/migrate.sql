-- name: CreateMigrateRun :one
INSERT INTO migrate_runs (started_at, source_json, status) VALUES (@now, @source_json, 'scanning') RETURNING *;

-- name: GetMigrateRun :one
SELECT * FROM migrate_runs WHERE id = ?;

-- name: LatestMigrateRun :one
SELECT * FROM migrate_runs WHERE status != 'superseded' ORDER BY id DESC LIMIT 1;

-- name: ListMigrateRuns :many
SELECT id, started_at, scanned_at, confirmed_at, finished_at, status, error, job_id
FROM migrate_runs ORDER BY id DESC LIMIT @lim;

-- name: SaveMigrateScan :exec
UPDATE migrate_runs SET scanned_at = @now, source_json = @source_json, snapshot = @snapshot,
    plan_json = @plan_json, status = 'planned', error = ''
WHERE id = @id;

-- name: FailMigrateScan :exec
UPDATE migrate_runs SET status = 'failed', error = @error, finished_at = @now WHERE id = @id AND status = 'scanning';

-- name: SupersedePlannedRuns :exec
UPDATE migrate_runs SET status = 'superseded' WHERE status IN ('planned', 'scanning') AND id != @keep;

-- name: SaveMigrateDecisions :exec
UPDATE migrate_runs SET decisions_json = @decisions_json, plan_json = @plan_json WHERE id = @id AND status = 'planned';

-- name: QueueMigrateRun :execrows
UPDATE migrate_runs SET status = 'queued', confirmed_at = @now, decisions_json = @decisions_json, plan_json = @plan_json, job_id = NULL
WHERE id = @id AND status IN ('planned', 'failed', 'cancelled');

-- name: SetMigrateRunStatus :exec
UPDATE migrate_runs SET status = @status, error = @error, finished_at = @finished_at WHERE id = @id;

-- name: SetMigrateRunJob :exec
UPDATE migrate_runs SET job_id = @job_id WHERE id = @id;

-- name: SaveMigrateProgress :exec
UPDATE migrate_runs SET progress_json = @progress_json WHERE id = @id;

-- name: SaveMigrateReport :exec
UPDATE migrate_runs SET report_json = @report_json, status = @status, error = @error, finished_at = @now WHERE id = @id;

-- name: GetMigrateItem :one
SELECT * FROM migrate_items WHERE source = @source AND kind = @kind AND source_id = @source_id;

-- name: PutMigrateItem :exec
INSERT INTO migrate_items (source, kind, source_id, run_id, app, title, outcome, target_id, reason, payload_json, at)
VALUES (@source, @kind, @source_id, @run_id, @app, @title, @outcome, @target_id, @reason, @payload_json, @at);

-- name: ListMigrateItemsForRun :many
SELECT source, kind, source_id, run_id, app, title, outcome, target_id, reason, at, consumed_at
FROM migrate_items WHERE run_id = ? ORDER BY kind, app, title, source_id;

-- name: ListMigrateItemKeys :many
SELECT source, kind, source_id, outcome, target_id FROM migrate_items;

-- name: CountMigrateItemsForRun :many
SELECT kind, outcome, COUNT(*) AS n FROM migrate_items WHERE run_id = ? GROUP BY kind, outcome ORDER BY kind, outcome;

-- name: ListCarriedItems :many
SELECT * FROM migrate_items WHERE kind = ? AND outcome = 'carried' AND consumed_at = 0 ORDER BY source, source_id;

-- name: SetQualityProfileKind :exec
UPDATE quality_profiles SET kind = @kind WHERE id = @id;

-- name: CountMediaFilesForItem :one
SELECT COUNT(*) FROM media_files WHERE kind = @kind AND item_id = @item_id;

-- name: SetIndexerSecretRef :exec
UPDATE indexers SET secret_ref = @secret_ref WHERE id = @id;

-- name: SetDownloadClientSecretRef :exec
UPDATE download_clients SET secret_ref = @secret_ref WHERE id = @id;

-- name: ConsumeCarriedItem :exec
UPDATE migrate_items SET consumed_at = @now, target_id = @target_id, reason = @reason
WHERE source = @source AND kind = @kind AND source_id = @source_id;

-- name: CountCarriedPending :one
SELECT COUNT(*) FROM migrate_items WHERE kind IN ('series', 'naming', 'custom_format', 'quality_definitions', 'delay_profile')
  AND outcome = 'carried' AND consumed_at = 0 AND app = 'sonarr';
