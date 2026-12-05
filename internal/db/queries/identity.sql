-- name: CountOwners :one
SELECT COUNT(*) FROM users WHERE role = 'owner';

-- name: CreateUser :one
INSERT INTO users (username, display_name, email, role, auth_source, password_hash, created_at, updated_at)
VALUES (@username, @display_name, @email, @role, @auth_source, @password_hash, @now, @now)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = ?;

-- name: GetUserByUsername :one
SELECT * FROM users WHERE username = ? COLLATE NOCASE;

-- name: ListUsers :many
SELECT * FROM users ORDER BY id;

-- name: RecordLoginFailure :one
UPDATE users
SET failed_logins = failed_logins + 1,
    locked_until  = CASE WHEN failed_logins + 1 >= @max_failures THEN @lock_until ELSE locked_until END,
    updated_at    = @now
WHERE id = @id
RETURNING failed_logins, locked_until;

-- name: ResetLoginFailures :exec
UPDATE users SET failed_logins = 0, locked_until = 0, updated_at = @now WHERE id = @id;

-- name: GetIPFailures :one
SELECT * FROM login_failures WHERE ip = ?;

-- name: PutIPFailure :exec
INSERT OR REPLACE INTO login_failures (ip, failures, first_at, locked_until)
VALUES (@ip, @failures, @first_at, @locked_until);

-- name: ClearIPFailures :exec
DELETE FROM login_failures WHERE ip = ?;

-- name: ClearAllIPFailures :exec
-- reset-owner lifts every address lock: the box doesn't know which address
-- the owner signs in from (item 130, R6-6).
DELETE FROM login_failures;

-- name: CreateSession :one
INSERT INTO sessions (user_id, token_hash, created_at, last_seen_at, expires_at, ua, ip)
VALUES (@user_id, @token_hash, @now, @now, @expires_at, @ua, @ip)
RETURNING *;

-- name: GetSessionByHash :one
SELECT sqlc.embed(sessions), sqlc.embed(users)
FROM sessions JOIN users ON users.id = sessions.user_id
WHERE sessions.token_hash = ? AND sessions.expires_at > @now;

-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = @now, expires_at = @expires_at WHERE id = @id;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = ?;

-- name: DeleteOtherSessions :exec
DELETE FROM sessions WHERE user_id = @user_id AND token_hash != @token_hash;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at <= ?;

-- name: UpsertAPIKey :one
INSERT INTO api_keys (name, key_hash, last4, scopes, secret_ref, created_at)
VALUES (@name, @key_hash, @last4, @scopes, @secret_ref, @now)
ON CONFLICT (name) DO UPDATE SET
    key_hash = excluded.key_hash,
    last4 = excluded.last4,
    scopes = excluded.scopes,
    secret_ref = excluded.secret_ref,
    created_at = excluded.created_at,
    last_used_at = 0
RETURNING *;

-- name: GetAPIKeyByHash :one
SELECT * FROM api_keys WHERE key_hash = ?;

-- name: GetAPIKeyByName :one
SELECT * FROM api_keys WHERE name = ?;

-- name: TouchAPIKey :exec
UPDATE api_keys SET last_used_at = @now WHERE id = @id;
