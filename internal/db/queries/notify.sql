-- Phase 6 - notification channels, the routing matrix and the outbox.

-- name: CreateNotifyChannel :one
INSERT INTO notify_channels (kind, name, settings_json, secret_ref, secret_last4, enabled, created_at, updated_at)
VALUES (@kind, @name, @settings_json, @secret_ref, @secret_last4, @enabled, @now, @now)
RETURNING *;

-- name: UpdateNotifyChannel :exec
UPDATE notify_channels SET name = @name, settings_json = @settings_json, secret_ref = @secret_ref,
    secret_last4 = @secret_last4, enabled = @enabled, updated_at = @now
WHERE id = @id;

-- name: GetNotifyChannel :one
SELECT * FROM notify_channels WHERE id = ?;

-- name: GetNotifyChannelByKind :one
SELECT * FROM notify_channels WHERE kind = ?;

-- name: ListNotifyChannels :many
SELECT * FROM notify_channels
ORDER BY CASE kind WHEN 'discord' THEN 0 WHEN 'ntfy' THEN 1 WHEN 'email' THEN 2 ELSE 3 END;

-- name: SetNotifyChannelResult :exec
UPDATE notify_channels SET last_sent_at = CASE WHEN @error = '' THEN @now ELSE last_sent_at END, last_error = @error
WHERE id = @id;

-- name: ListNotifyRoutes :many
SELECT * FROM notify_routes ORDER BY event, channel_id;

-- name: ClearNotifyRoutes :exec
DELETE FROM notify_routes;

-- name: AddNotifyRoute :exec
INSERT OR IGNORE INTO notify_routes (event, channel_id) VALUES (@event, @channel_id);

-- name: EnqueueNotification :one
INSERT INTO notify_outbox (event, channel_id, user_id, target, title, body, payload_json, status, release_at, created_at)
VALUES (@event, @channel_id, @user_id, @target, @title, @body, @payload_json, @status, @release_at, @now)
RETURNING *;

-- name: DueNotifications :many
SELECT * FROM notify_outbox
WHERE (status = 'queued' AND release_at <= @now) OR (status = 'held' AND release_at <= @now)
ORDER BY id LIMIT 100;

-- name: CountHeldNotifications :one
SELECT COUNT(*) FROM notify_outbox WHERE status = 'held';

-- name: FinishNotification :exec
UPDATE notify_outbox SET status = @status, attempts = attempts + 1, error = @error,
    sent_at = CASE WHEN @status = 'sent' THEN @now ELSE sent_at END,
    release_at = @release_at
WHERE id = @id;

-- name: ListNotifications :many
SELECT * FROM notify_outbox ORDER BY id DESC LIMIT @lim;

-- name: ListUserNotifications :many
SELECT * FROM notify_outbox WHERE user_id = ? ORDER BY id DESC LIMIT 50;

-- name: PruneNotifications :execrows
DELETE FROM notify_outbox WHERE created_at < @before AND status IN ('sent', 'failed', 'skipped');
