-- name: GetSetting :one
SELECT value_json FROM settings WHERE key = ?;

-- name: ListSettings :many
SELECT * FROM settings ORDER BY key;

-- name: PutSetting :exec
INSERT INTO settings (key, value_json, updated_at) VALUES (@key, @value_json, @now)
ON CONFLICT (key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at;

-- name: GetSecret :one
SELECT ciphertext FROM secrets WHERE ref = ?;

-- name: PutSecret :exec
INSERT INTO secrets (ref, ciphertext, created_at, updated_at) VALUES (@ref, @ciphertext, @now, @now)
ON CONFLICT (ref) DO UPDATE SET ciphertext = excluded.ciphertext, updated_at = excluded.updated_at;

-- name: DeleteSecret :exec
DELETE FROM secrets WHERE ref = ?;

-- name: ListSecretRefs :many
SELECT ref FROM secrets ORDER BY ref;

-- name: ListRootFolders :many
SELECT * FROM root_folders ORDER BY CASE kind WHEN 'tv' THEN 0 WHEN 'film' THEN 1 ELSE 2 END, path;

-- name: DeleteRootFolders :exec
DELETE FROM root_folders;

-- name: CreateRootFolder :one
INSERT INTO root_folders (path, kind, created_at) VALUES (@path, @kind, @now) RETURNING *;

-- name: GetSettingUpdatedAt :one
SELECT updated_at FROM settings WHERE key = ?;

-- name: GetPosterColour :one
SELECT * FROM poster_colours WHERE path = ?;

-- name: SavePosterColour :exec
INSERT INTO poster_colours (path, accent, light, at) VALUES (@path, @accent, @light, @at)
ON CONFLICT (path) DO UPDATE SET accent = excluded.accent, light = excluded.light, at = excluded.at;
