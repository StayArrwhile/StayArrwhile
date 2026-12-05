-- Phase 6 - media servers, library mapping, linked accounts, play links.

-- name: CreateMediaServer :one
INSERT INTO media_servers (kind, name, url, machine_id, version, auth, token_secret_ref, token_last4, enabled,
                           refresh_on_import, sign_in, watchlist_sync, connections_json, created_at, updated_at)
VALUES (@kind, @name, @url, @machine_id, @version, @auth, @token_secret_ref, @token_last4, @enabled,
        @refresh_on_import, @sign_in, @watchlist_sync, @connections_json, @now, @now)
RETURNING *;

-- name: UpdateMediaServer :exec
UPDATE media_servers SET name = @name, url = @url, machine_id = @machine_id, version = @version, auth = @auth,
    token_secret_ref = @token_secret_ref, token_last4 = @token_last4, enabled = @enabled,
    refresh_on_import = @refresh_on_import, sign_in = @sign_in, watchlist_sync = @watchlist_sync,
    connections_json = @connections_json, updated_at = @now
WHERE id = @id;

-- name: GetMediaServer :one
SELECT * FROM media_servers WHERE id = ?;

-- name: GetMediaServerByMachine :one
SELECT * FROM media_servers WHERE kind = @kind AND machine_id = @machine_id AND machine_id != '' LIMIT 1;

-- name: ListMediaServers :many
SELECT * FROM media_servers ORDER BY CASE kind WHEN 'jellyfin' THEN 0 WHEN 'plex' THEN 1 ELSE 2 END, id;

-- name: DeleteMediaServer :exec
DELETE FROM media_servers WHERE id = ?;

-- name: SetMediaServerCheck :exec
UPDATE media_servers SET last_checked_at = @now, last_ok = @ok, last_latency_ms = @latency_ms, last_error = @error,
    version = CASE WHEN @version = '' THEN version ELSE @version END
WHERE id = @id;

-- name: SetMediaServerRefresh :exec
UPDATE media_servers SET last_refresh_at = @now, last_refresh_note = @note WHERE id = @id;

-- name: ListServerLibraries :many
SELECT * FROM media_server_libraries WHERE server_id = ? ORDER BY title;

-- name: ListAllServerLibraries :many
SELECT * FROM media_server_libraries ORDER BY server_id, title;

-- name: PutServerLibrary :exec
INSERT INTO media_server_libraries (server_id, library_key, title, kind, locations_json, root_folder_id, server_path, item_count)
VALUES (@server_id, @library_key, @title, @kind, @locations_json, @root_folder_id, @server_path, @item_count)
ON CONFLICT (server_id, library_key) DO UPDATE SET
    title = excluded.title, kind = excluded.kind, locations_json = excluded.locations_json,
    item_count = excluded.item_count;

-- name: MapServerLibrary :exec
UPDATE media_server_libraries SET root_folder_id = @root_folder_id, server_path = @server_path
WHERE server_id = @server_id AND library_key = @library_key;

-- name: DeleteServerLibrariesExcept :exec
DELETE FROM media_server_libraries WHERE server_id = @server_id AND library_key NOT IN (sqlc.slice('keys'));

-- name: PutUserLink :exec
INSERT INTO user_links (user_id, server_id, external_id, display_name, email, token_secret_ref, watchlist_sync,
                        last_sign_in_at, created_at)
VALUES (@user_id, @server_id, @external_id, @display_name, @email, @token_secret_ref, @watchlist_sync,
        @last_sign_in_at, @now)
ON CONFLICT (user_id, server_id) DO UPDATE SET
    external_id = excluded.external_id, display_name = excluded.display_name, email = excluded.email,
    token_secret_ref = CASE WHEN excluded.token_secret_ref = '' THEN user_links.token_secret_ref ELSE excluded.token_secret_ref END,
    last_sign_in_at = CASE WHEN excluded.last_sign_in_at = 0 THEN user_links.last_sign_in_at ELSE excluded.last_sign_in_at END;

-- name: GetUserLinkByExternal :one
SELECT * FROM user_links WHERE server_id = ? AND external_id = ?;

-- name: ListUserLinks :many
SELECT * FROM user_links WHERE user_id = ? ORDER BY server_id;

-- name: ListAllUserLinks :many
SELECT * FROM user_links ORDER BY user_id, server_id;

-- name: ListServerLinks :many
SELECT * FROM user_links WHERE server_id = ? ORDER BY user_id;

-- name: SetLinkWatchlist :exec
UPDATE user_links SET watchlist_sync = @watchlist_sync WHERE user_id = @user_id AND server_id = @server_id;

-- name: SetLinkSynced :exec
UPDATE user_links SET last_sync_at = @now, last_sync_note = @note WHERE user_id = @user_id AND server_id = @server_id;

-- name: TouchLinkSignIn :exec
UPDATE user_links SET last_sign_in_at = @now WHERE user_id = @user_id AND server_id = @server_id;

-- name: DeleteUserLink :exec
DELETE FROM user_links WHERE user_id = ? AND server_id = ?;

-- name: GetServerItem :one
SELECT * FROM media_server_items WHERE server_id = ? AND item_kind = ? AND item_id = ?;

-- name: PutServerItem :exec
INSERT OR REPLACE INTO media_server_items (server_id, item_kind, item_id, external_id, checked_at)
VALUES (@server_id, @item_kind, @item_id, @external_id, @now);
