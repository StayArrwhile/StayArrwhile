-- name: FindActiveJob :one
SELECT * FROM jobs WHERE kind = @kind AND args_json = @args_json AND status IN ('queued', 'running') LIMIT 1;

-- name: InsertJob :one
INSERT INTO jobs (kind, args_json, priority, run_after, trigger, created_at, parent_id)
VALUES (@kind, @args_json, @priority, @run_after, @trigger, @now, @parent_id)
RETURNING *;

-- name: GetJob :one
SELECT * FROM jobs WHERE id = ?;

-- name: ClaimJob :one
-- Atomically take the next runnable job for one of the given kinds.
UPDATE jobs
SET status = 'running', attempts = attempts + 1, started_at = @now, progress = 0, message = ''
WHERE id = (
    SELECT j.id FROM jobs j
    WHERE j.status = 'queued' AND j.run_after <= @now AND j.kind IN (sqlc.slice(kinds))
    ORDER BY j.priority DESC, j.run_after, j.id
    LIMIT 1
)
RETURNING *;

-- name: UpdateJobProgress :exec
UPDATE jobs SET progress = @progress, message = @message WHERE id = @id AND status = 'running';

-- name: FinishJob :one
-- Only the worker that claimed a job finishes it, and only while it is
-- still running (v0.2.3, hardening J2).
UPDATE jobs SET status = @status, progress = @progress, message = @message, finished_at = @now
WHERE id = @id AND status = 'running'
RETURNING *;

-- name: RetryJob :one
UPDATE jobs SET status = 'queued', run_after = @run_after, message = @message
WHERE id = @id AND status = 'running'
RETURNING *;

-- name: CancelQueuedJob :one
UPDATE jobs SET status = 'cancelled', finished_at = @now, message = 'Cancelled before it started'
WHERE id = @id AND status = 'queued'
RETURNING *;

-- name: RequeueRunningJobs :execrows
-- Called on startup: anything left "running" was interrupted by a restart.
UPDATE jobs SET status = 'queued', run_after = 0, message = 'Interrupted by a restart; queued again'
WHERE status = 'running';

-- name: ListJobs :many
SELECT * FROM jobs
WHERE (status = @status OR @status = '')
ORDER BY id DESC
LIMIT @lim;

-- name: ListActiveJobs :many
SELECT * FROM jobs WHERE status IN ('queued', 'running') ORDER BY id;

-- name: NextRunAfter :one
-- Earliest future run_after among queued jobs (0 if none), so the runner can sleep precisely.
SELECT CAST(COALESCE(MIN(run_after), 0) AS INTEGER) FROM jobs WHERE status = 'queued' AND run_after > @now;

-- name: PruneFinishedJobs :execrows
DELETE FROM jobs WHERE status IN ('done', 'failed', 'cancelled') AND finished_at < ?;

-- name: ListSchedules :many
SELECT sqlc.embed(schedules),
       COALESCE(j.status, '')  AS last_status,
       COALESCE(j.message, '') AS last_message,
       COALESCE(j.finished_at, 0) AS last_finished_at
FROM schedules
LEFT JOIN jobs j ON j.id = schedules.last_job_id
ORDER BY schedules.rowid;

-- name: GetSchedule :one
SELECT * FROM schedules WHERE kind = ?;

-- name: InsertScheduleIfMissing :exec
INSERT INTO schedules (kind, interval_s, at_minute, enabled, next_run)
VALUES (@kind, @interval_s, @at_minute, 1, @next_run)
ON CONFLICT (kind) DO NOTHING;

-- name: UpdateScheduleInterval :one
UPDATE schedules SET interval_s = @interval_s, enabled = @enabled, next_run = @next_run WHERE kind = @kind RETURNING *;

-- name: MarkScheduleRun :exec
UPDATE schedules SET last_run = @last_run, next_run = @next_run, last_job_id = @last_job_id WHERE kind = @kind;

-- name: MarkScheduleRunNow :exec
-- Run now records its job without touching next_run: the scheduler may
-- have advanced it a moment ago (v0.2.3, hardening S1).
UPDATE schedules SET last_run = @last_run, last_job_id = @last_job_id WHERE kind = @kind;

-- name: DueSchedules :many
SELECT * FROM schedules WHERE enabled = 1 AND next_run <= ? ORDER BY next_run;

-- name: CountJobsByStatus :many
SELECT status, count(*) AS n FROM jobs
WHERE status IN ('queued', 'running') OR (status = 'failed' AND finished_at >= @since)
GROUP BY status;

-- name: ListJobsByStatus :many
SELECT * FROM jobs WHERE status = @status ORDER BY id DESC LIMIT @lim;

-- name: ActiveJobsOfKind :many
-- Queued (including waiting to retry) and running jobs of one kind, oldest
-- first: the artist page counts a refresh waiting on MusicBrainz as
-- refreshing (field notes item 22).
SELECT * FROM jobs WHERE kind = @kind AND status IN ('queued', 'running') ORDER BY id;

-- name: CountQueuedRetries :one
-- Searches queued again because an automatic search missed indexers (v0.2.5).
SELECT count(*) FROM jobs WHERE status = 'queued' AND trigger = 'system' AND args_json LIKE '%"retry":%';

-- name: MoveScheduleAnchor :execrows
-- A schedule still at an old default time of day moves to its new one
-- (item 114: the 04:00 refresh met a busy MusicBrainz every night).
UPDATE schedules SET at_minute = @at_minute, next_run = @next_run WHERE kind = @kind AND at_minute = @old_at_minute;
