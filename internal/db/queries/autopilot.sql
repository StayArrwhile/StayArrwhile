-- The autopilot (v0.4.0: F8, F13, F15).

-- name: AddAutopilotLog :one
INSERT INTO autopilot_log (at, area, item_kind, item_id, download_id, title, action, outcome, reason, detail)
VALUES (@at, @area, @item_kind, @item_id, @download_id, @title, @action, @outcome, @reason, @detail)
RETURNING *;

-- name: ListAutopilotLog :many
SELECT * FROM autopilot_log WHERE (@area = '' OR area = @area) ORDER BY at DESC, id DESC LIMIT @lim;

-- name: ListAutopilotLogForDownload :many
SELECT * FROM autopilot_log WHERE download_id = ? ORDER BY at, id;

-- CountAutopilotActions counts one item's steps of one kind since a time
-- (the rescues of a film in the last 30 days, say).
-- name: CountAutopilotActions :one
SELECT COUNT(*) FROM autopilot_log
WHERE area = @area AND item_kind = @item_kind AND item_id = @item_id AND action = @action AND at >= @since;

-- name: PruneAutopilotLog :execrows
DELETE FROM autopilot_log WHERE at < ?;

-- name: UpsertAutopilotCard :one
INSERT INTO autopilot_cards (card_key, area, item_kind, item_id, download_id, title, detail, next_step, href, tried_json,
    choices_json, created_at, updated_at)
VALUES (@card_key, @area, @item_kind, @item_id, @download_id, @title, @detail, @next_step, @href, @tried_json, @choices_json, @now, @now)
ON CONFLICT (card_key) DO UPDATE SET title = excluded.title, detail = excluded.detail, next_step = excluded.next_step,
    href = excluded.href, tried_json = excluded.tried_json, choices_json = excluded.choices_json, updated_at = excluded.updated_at
RETURNING *;

-- name: ListAutopilotCards :many
SELECT * FROM autopilot_cards ORDER BY created_at, id;

-- name: GetAutopilotCard :one
SELECT * FROM autopilot_cards WHERE id = ?;

-- name: GetAutopilotCardByKey :one
SELECT * FROM autopilot_cards WHERE card_key = ?;

-- name: DeleteAutopilotCard :execrows
DELETE FROM autopilot_cards WHERE id = ?;

-- name: DeleteAutopilotCardByKey :execrows
DELETE FROM autopilot_cards WHERE card_key = ?;

-- name: SetDownloadStall :exec
UPDATE downloads SET stall_kind = @stall_kind, stall_since = @stall_since WHERE id = @id;

-- SetDownloadRescue changes rescue only from the value read, so a person's
-- "Keep waiting" and the rules can't undo each other.
-- name: SetDownloadRescue :execrows
UPDATE downloads SET rescue = @rescue WHERE id = @id AND rescue = @from_rescue;

-- name: SetDownloadPrivate :exec
UPDATE downloads SET private = @private WHERE id = @id;

-- name: SetDownloadHeal :exec
UPDATE downloads SET heal_tries = @heal_tries, heal_at = @heal_at WHERE id = @id;

-- name: ListHealDue :many
SELECT * FROM downloads WHERE status = 'blocked' AND heal_at > 0 AND heal_at <= ? ORDER BY heal_at;

-- name: AddVPNPaused :exec
INSERT INTO vpn_paused (client_id, hash, title, paused_at) VALUES (?, ?, ?, ?)
ON CONFLICT (client_id, hash) DO NOTHING;

-- name: ListVPNPaused :many
SELECT * FROM vpn_paused ORDER BY paused_at, hash;

-- name: DeleteVPNPaused :exec
DELETE FROM vpn_paused WHERE client_id = ? AND hash = ?;

-- name: CountVPNPaused :one
SELECT COUNT(*) FROM vpn_paused;

-- name: IsVPNPaused :one
-- Whether the VPN guard paused this torrent (audit R2-2): its stoppedUP
-- state then means "paused", not "seeding done".
SELECT COUNT(*) FROM vpn_paused WHERE client_id = @client_id AND hash = lower(@hash);
