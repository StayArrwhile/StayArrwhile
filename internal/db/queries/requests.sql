-- Phase 6 - household users, permissions, quotas, requests and votes.

-- name: CreateHouseholdUser :one
INSERT INTO users (username, display_name, email, role, auth_source, external_id, password_hash,
                   auto_approve, max_certification, notify_json, created_at, updated_at)
VALUES (@username, @display_name, @email, @role, @auth_source, @external_id, @password_hash,
        @auto_approve, @max_certification, @notify_json, @now, @now)
RETURNING *;

-- name: UpdateUserProfile :exec
UPDATE users SET display_name = @display_name, email = @email, role = @role, auto_approve = @auto_approve,
    max_certification = @max_certification, notify_json = @notify_json, updated_at = @now
WHERE id = @id;

-- name: SetUserSuspended :exec
UPDATE users SET suspended = @suspended, updated_at = @now WHERE id = @id;

-- name: SetUserPassword :exec
UPDATE users SET password_hash = @password_hash, updated_at = @now WHERE id = @id;

-- name: SetUserAuthSource :exec
UPDATE users SET auth_source = @auth_source, external_id = @external_id, updated_at = @now WHERE id = @id;

-- name: TouchUserSeen :exec
UPDATE users SET last_seen_at = @now WHERE id = @id;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = ? AND role != 'owner';

-- name: GetOwner :one
SELECT * FROM users WHERE role = 'owner' LIMIT 1;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = ?;

-- name: ListUserPermissions :many
SELECT perm FROM user_permissions WHERE user_id = ? ORDER BY perm;

-- name: ClearUserPermissions :exec
DELETE FROM user_permissions WHERE user_id = ?;

-- name: AddUserPermission :exec
INSERT OR IGNORE INTO user_permissions (user_id, perm) VALUES (@user_id, @perm);

-- name: MarkUserPermsSet :exec
UPDATE users SET perms_set = 1, updated_at = @now WHERE id = @id;

-- name: ListUserProfiles :many
SELECT profile_id FROM user_profiles WHERE user_id = ? ORDER BY position, profile_id;

-- name: ClearUserProfiles :exec
DELETE FROM user_profiles WHERE user_id = ?;

-- name: AddUserProfile :exec
INSERT OR REPLACE INTO user_profiles (user_id, profile_id, position) VALUES (@user_id, @profile_id, @position);

-- name: ListQuotas :many
SELECT * FROM quotas WHERE user_id = ? ORDER BY kind;

-- name: PutQuota :exec
INSERT INTO quotas (user_id, kind, lim, period_days) VALUES (@user_id, @kind, @lim, @period_days)
ON CONFLICT (user_id, kind) DO UPDATE SET lim = excluded.lim, period_days = excluded.period_days;

-- name: DeleteQuota :exec
DELETE FROM quotas WHERE user_id = ? AND kind = ?;

-- name: CountQuotaUse :one
-- Requests that use quota: the user's own, of this kind, since the window
-- start, not declined (a declined request returns its slot).
SELECT COUNT(*) FROM requests
WHERE user_id = @user_id AND kind = @kind AND created_at >= @since AND status != 'declined';

-- Requests

-- name: CreateRequest :one
INSERT INTO requests (user_id, kind, tmdb_id, mbid, title, year, poster_path, certification, seasons_json, item_id,
                      profile_id, status, source, note, seerr_id, created_at, updated_at)
VALUES (@user_id, @kind, @tmdb_id, @mbid, @title, @year, @poster_path, @certification, @seasons_json, @item_id,
        @profile_id, @status, @source, @note, @seerr_id, @now, @now)
RETURNING *;

-- name: GetRequest :one
SELECT * FROM requests WHERE id = ?;

-- name: GetRequestBySeerr :one
SELECT * FROM requests WHERE seerr_id = ? AND seerr_id != 0 LIMIT 1;

-- An open request for the same title (the one "Me too" joins).
-- name: FindOpenRequest :one
SELECT * FROM requests
WHERE kind = @kind AND tmdb_id = @tmdb_id AND tmdb_id != 0 AND status IN ('pending', 'approved', 'searching')
ORDER BY created_at LIMIT 1;

-- name: ListRequests :many
SELECT * FROM requests ORDER BY created_at DESC, id DESC LIMIT @lim;

-- name: ListRequestsByUser :many
SELECT * FROM requests WHERE user_id = ? ORDER BY created_at DESC, id DESC;

-- name: ListRequestsVotedBy :many
SELECT requests.* FROM requests JOIN request_votes ON request_votes.request_id = requests.id
WHERE request_votes.user_id = ? ORDER BY requests.created_at DESC;

-- name: ListOpenRequestsForItem :many
SELECT * FROM requests WHERE kind = @kind AND item_id = @item_id AND status IN ('approved', 'searching', 'failed');

-- name: ListActiveRequests :many
SELECT * FROM requests WHERE status IN ('approved', 'searching') ORDER BY id;

-- name: CountRequestsByStatus :many
SELECT status, COUNT(*) AS n FROM requests GROUP BY status;

-- name: SetRequestStatusFrom :execrows
-- Compare-and-set: the status changes only if it is still from_status. The
-- reconciler, a decision and an undo all work from a row read earlier
-- (v0.2.3, hardening R2 and R5).
UPDATE requests SET status = @status, reason = @reason, updated_at = @now WHERE id = @id AND status = @from_status;

-- name: DecideRequest :execrows
-- A decision applies only to the status it was made on (v0.2.3, hardening
-- R3): two admins can't approve and decline the same request.
UPDATE requests SET status = @status, note = @note, reason = @reason, decided_by = @decided_by, decided_at = @now,
    profile_id = @profile_id, item_id = @item_id, added_item = @added_item, updated_at = @now
WHERE id = @id AND status = @from_status;

-- name: RevertRequestDecision :execrows
-- Puts back what an approval claimed when the title couldn't be added.
UPDATE requests SET status = @status, note = @note, reason = @reason, decided_by = @decided_by, decided_at = @decided_at,
    updated_at = @now
WHERE id = @id AND status = 'approved';

-- name: ResetRequest :execrows
UPDATE requests SET status = 'pending', note = '', reason = '', decided_by = NULL, decided_at = 0,
    item_id = CASE WHEN added_item = 1 THEN NULL ELSE item_id END, added_item = 0, updated_at = @now
WHERE id = @id AND status = @from_status;

-- name: MarkRequestAvailable :execrows
-- Only an open request becomes available, and only once: the bus
-- subscriber and the scheduled sync both get here (v0.2.3, hardening R1).
UPDATE requests SET status = 'available', available_at = @now, reason = '', updated_at = @now
WHERE id = @id AND status IN ('approved', 'searching', 'failed');

-- name: DeleteRequest :exec
DELETE FROM requests WHERE id = ?;

-- name: CancelUserOpenRequests :exec
DELETE FROM requests WHERE user_id = ? AND status IN ('pending', 'approved', 'searching');

-- name: AddVote :exec
INSERT OR IGNORE INTO request_votes (request_id, user_id, source, created_at) VALUES (@request_id, @user_id, @source, @now);

-- name: RemoveVote :execrows
DELETE FROM request_votes WHERE request_id = @request_id AND user_id = @user_id;

-- name: ListVotes :many
SELECT request_votes.request_id, request_votes.user_id, users.display_name
FROM request_votes JOIN users ON users.id = request_votes.user_id
WHERE request_votes.request_id = ? ORDER BY request_votes.created_at;

-- name: HandRequestTo :exec
-- A removed person's request passes to its earliest "Me too" voter (field
-- notes item 136, D1-5).
UPDATE requests SET user_id = @user_id WHERE id = @id;

-- name: ListAllVotes :many
SELECT request_votes.request_id, request_votes.user_id, users.display_name
FROM request_votes JOIN users ON users.id = request_votes.user_id
ORDER BY request_votes.created_at;

-- Plex watchlist ledger

-- name: GetWatchlistItem :one
-- Per person and title, whichever server saw it (item 134, R10-1).
SELECT * FROM watchlist_items WHERE user_id = ? AND guid = ?;

-- name: PutWatchlistItem :exec
INSERT INTO watchlist_items (user_id, server_id, guid, kind, tmdb_id, title, year, outcome, request_id, first_seen, last_seen)
VALUES (@user_id, @server_id, @guid, @kind, @tmdb_id, @title, @year, @outcome, @request_id, @now, @now)
ON CONFLICT (user_id, guid) DO UPDATE SET
    server_id = excluded.server_id, outcome = excluded.outcome, request_id = COALESCE(excluded.request_id, watchlist_items.request_id),
    tmdb_id = excluded.tmdb_id, last_seen = excluded.last_seen;

-- name: ListWatchlistItems :many
SELECT * FROM watchlist_items WHERE user_id = ? ORDER BY last_seen DESC;

-- name: GetUserByExternal :one
SELECT * FROM users WHERE auth_source = @auth_source AND external_id = @external_id AND external_id != '' LIMIT 1;

-- name: ListConsumedSeerrUsers :many
SELECT source_id, target_id FROM migrate_items WHERE kind = 'user' AND app = 'seerr' AND consumed_at > 0 AND target_id IS NOT NULL;

-- name: ListOpenRequests :many
-- Every open request (Discover, F2): the earliest per title is the one
-- FindOpenRequest would pick.
SELECT * FROM requests WHERE tmdb_id != 0 AND status IN ('pending', 'approved', 'searching') ORDER BY created_at, id;

-- name: SetUserPages :exec
UPDATE users SET pages_json = @pages_json, landing_page = @landing_page, updated_at = @now WHERE id = @id;
