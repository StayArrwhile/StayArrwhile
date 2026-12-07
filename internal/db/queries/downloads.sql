-- Indexers

-- name: ListIndexers :many
SELECT * FROM indexers ORDER BY priority, name;

-- name: GetIndexer :one
SELECT * FROM indexers WHERE id = ?;

-- name: CreateIndexer :one
INSERT INTO indexers (name, kind, url, api_path, secret_ref, categories_json, tv_categories_json, priority, enabled,
    enable_rss, enable_search, protocol, min_seeders, tags_json, caps_json, created_at)
VALUES (@name, @kind, @url, @api_path, @secret_ref, @categories_json, @tv_categories_json, @priority, @enabled,
    @enable_rss, @enable_search, @protocol, @min_seeders, @tags_json, @caps_json, @now)
RETURNING *;

-- name: UpdateIndexer :exec
UPDATE indexers SET name = @name, url = @url, api_path = @api_path, secret_ref = @secret_ref, categories_json = @categories_json,
    tv_categories_json = @tv_categories_json, priority = @priority, enabled = @enabled, enable_rss = @enable_rss, enable_search = @enable_search,
    min_seeders = @min_seeders, tags_json = @tags_json
WHERE id = @id;

-- name: SetIndexerCaps :exec
UPDATE indexers SET caps_json = @caps_json WHERE id = @id;

-- name: DeleteIndexer :exec
DELETE FROM indexers WHERE id = ?;

-- name: GetIndexerStatus :one
SELECT * FROM indexer_status WHERE indexer_id = ?;

-- name: ListIndexerStatus :many
SELECT * FROM indexer_status;

-- name: UpsertIndexerStatus :exec
INSERT INTO indexer_status (indexer_id, disabled_until, failure_count, last_error, avg_ms, last_rss_at, last_rss_guid, updated_at)
VALUES (@indexer_id, @disabled_until, @failure_count, @last_error, @avg_ms, @last_rss_at, @last_rss_guid, @updated_at)
ON CONFLICT (indexer_id) DO UPDATE SET disabled_until = excluded.disabled_until, failure_count = excluded.failure_count,
    last_error = excluded.last_error, avg_ms = excluded.avg_ms, last_rss_at = excluded.last_rss_at,
    last_rss_guid = excluded.last_rss_guid, updated_at = excluded.updated_at;

-- Download clients

-- name: ListDownloadClients :many
SELECT * FROM download_clients ORDER BY priority, name;

-- name: GetDownloadClient :one
SELECT * FROM download_clients WHERE id = ?;

-- name: CreateDownloadClient :one
INSERT INTO download_clients (kind, name, host, port, use_ssl, url_base, username, secret_ref, category, tv_category,
    priority, enabled, remove_completed, created_at)
VALUES (@kind, @name, @host, @port, @use_ssl, @url_base, @username, @secret_ref, @category, @tv_category,
    @priority, @enabled, @remove_completed, @now)
RETURNING *;

-- name: UpdateDownloadClient :exec
UPDATE download_clients SET name = @name, host = @host, port = @port, use_ssl = @use_ssl, url_base = @url_base,
    username = @username, secret_ref = @secret_ref, category = @category, tv_category = @tv_category, priority = @priority, enabled = @enabled,
    remove_completed = @remove_completed
WHERE id = @id;

-- name: DeleteDownloadClient :exec
DELETE FROM download_clients WHERE id = ?;

-- Remote path mappings

-- name: ListRemotePathMappings :many
SELECT * FROM remote_path_mappings ORDER BY host, remote_path;

-- name: CreateRemotePathMapping :one
INSERT INTO remote_path_mappings (host, remote_path, local_path) VALUES (@host, @remote_path, @local_path) RETURNING *;

-- name: UpdateRemotePathMapping :exec
UPDATE remote_path_mappings SET host = @host, remote_path = @remote_path, local_path = @local_path WHERE id = @id;

-- name: DeleteRemotePathMapping :exec
DELETE FROM remote_path_mappings WHERE id = ?;

-- Downloads

-- CreateDownload writes a grab's row, its private mark included (v0.4.0,
-- F8): a row seen without it, even for a moment, would be judged by the
-- stalled rescue as an ordinary torrent.
-- name: CreateDownload :one
INSERT INTO downloads (client_id, download_id, protocol, item_kind, item_id, item_ids_json, title, indexer, indexer_id,
    release_json, quality_id, cf_score, status, size, size_left, grabbed_at, updated_at, private)
VALUES (@client_id, @download_id, @protocol, @item_kind, @item_id, @item_ids_json, @title, @indexer, @indexer_id,
    @release_json, @quality_id, @cf_score, 'queued', @size, @size, @now, @now, @private)
RETURNING *;

-- FreeDownloadHash lets a finished-with download's torrent hash (or usenet
-- id) be grabbed again (field notes item 69): a removed, failed or
-- imported row keeps its history under a renamed id ("<id>#<row id>"),
-- and the UNIQUE (client_id, download_id) index is free for the new grab.
-- A download still in the queue keeps its id.
-- name: FreeDownloadHash :execrows
UPDATE downloads SET download_id = download_id || '#' || id
WHERE client_id = @client_id AND download_id = @download_id AND status IN ('removed', 'failed', 'imported');

-- name: GetDownload :one
SELECT * FROM downloads WHERE id = ?;

-- name: GetDownloadByClientID :one
SELECT * FROM downloads WHERE client_id = ? AND download_id = ?;

-- name: ListActiveDownloads :many
SELECT * FROM downloads WHERE status IN ('queued', 'downloading', 'paused', 'completed', 'importing', 'blocked')
ORDER BY grabbed_at;

-- name: ListDownloadsForItem :many
SELECT * FROM downloads WHERE item_kind = ? AND item_id = ? ORDER BY grabbed_at DESC;

-- name: ActiveDownloadForItem :one
SELECT * FROM downloads WHERE item_kind = ? AND item_id = ?
  AND status IN ('queued', 'downloading', 'paused', 'completed', 'importing', 'blocked')
ORDER BY grabbed_at DESC LIMIT 1;

-- name: UpdateDownloadProgress :execrows
-- A poll's view of one download, applied only if its status is still the
-- one the poll read (from_status): the importer or a person may have
-- blocked, claimed or removed it meanwhile (field notes item 28).
UPDATE downloads SET status = @status, progress = @progress, size = @size, size_left = @size_left, eta_s = @eta_s,
    speed_bps = @speed_bps, seeders = @seeders, output_path = @output_path, client_state = @client_state,
    error = @error, updated_at = @now
WHERE id = @id AND status = @from_status;

-- name: RefreshDownloadPath :exec
-- Where the client keeps a download's files now, without touching its
-- status (a blocked or completed download waiting to be imported).
UPDATE downloads SET output_path = @output_path, client_state = @client_state, updated_at = @now
WHERE id = @id;

-- name: MaxDownloadID :one
-- The newest download's id (0 with none): what the size check marks as
-- grabbed before it first ran.
SELECT CAST(COALESCE(MAX(id), 0) AS INTEGER) FROM downloads;

-- name: SetDownloadRelease :execrows
-- The grab judged again at the size its client reports: the release with
-- that size, its formats and score. Only a download still in the client's
-- queue (an import may be reading it), and only if its release is still
-- the one judged (was): a stale judgment writes nothing, and the next poll
-- judges afresh, so it can't undo what the owner chose meanwhile.
UPDATE downloads SET release_json = @release_json, cf_score = @cf_score, updated_at = @now
WHERE id = @id AND status IN ('queued', 'downloading', 'paused') AND release_json = @was;

-- name: MarkDownloadChosen :execrows
-- The owner chose this download's release (a grab by hand, Keep
-- downloading): marked on the stored release, whatever else writes it.
UPDATE downloads SET release_json = json_set(CASE WHEN json_valid(release_json) AND json_type(release_json) = 'object' THEN release_json ELSE '{}' END, '$.ownerChose', json('true')),
    updated_at = @now
WHERE id = @id;

-- name: SetDownloadStatusFrom :execrows
-- Compare-and-set: the status changes only if it is still from_status
-- (field notes item 28).
UPDATE downloads SET status = @status, error = @error, blocked_json = @blocked_json, updated_at = @now,
    finished_at = max(finished_at, CAST(@finished_at AS INTEGER))
WHERE id = @id AND status = @from_status;

-- name: SetDownloadStatusFromUnchosen :execrows
-- SetDownloadStatusFrom for a removal the owner didn't ask for (the size
-- check's Automatic): it doesn't apply once the owner has chosen the
-- download's release (MarkDownloadChosen: a grab by hand), however late
-- that mark lands.
UPDATE downloads SET status = @status, error = @error, blocked_json = @blocked_json, updated_at = @now,
    finished_at = max(finished_at, CAST(@finished_at AS INTEGER))
WHERE id = @id AND status = @from_status
    AND CASE WHEN json_valid(release_json) THEN coalesce(json_type(release_json, '$.ownerChose'), '') <> 'true' ELSE 1 END;

-- name: SetDownloadStatus :exec
UPDATE downloads SET status = @status, error = @error, blocked_json = @blocked_json, updated_at = @now,
    finished_at = max(finished_at, CAST(@finished_at AS INTEGER))
WHERE id = @id;

-- name: ListRecentFinishedDownloads :many
SELECT * FROM downloads WHERE status IN ('imported', 'failed', 'removed') ORDER BY finished_at DESC LIMIT @lim;

-- History

-- name: AddHistory :one
INSERT INTO history (at, item_kind, item_id, event, source_title, quality_id, data_json, download_id, series_id, artist_id)
VALUES (@at, @item_kind, @item_id, @event, @source_title, @quality_id, @data_json, @download_id, @series_id, @artist_id)
RETURNING *;

-- name: ListHistory :many
SELECT * FROM history
WHERE (CAST(sqlc.arg(item_kind) AS TEXT) = '' OR item_kind = CAST(sqlc.arg(item_kind) AS TEXT))
  AND (CAST(sqlc.arg(item_id) AS INTEGER) = 0 OR item_id = CAST(sqlc.arg(item_id) AS INTEGER))
  AND (CAST(sqlc.arg(event) AS TEXT) = '' OR event = CAST(sqlc.arg(event) AS TEXT))
ORDER BY at DESC, id DESC LIMIT @lim OFFSET @off;

-- name: CountHistory :one
SELECT count(*) FROM history
WHERE (CAST(sqlc.arg(item_kind) AS TEXT) = '' OR item_kind = CAST(sqlc.arg(item_kind) AS TEXT))
  AND (CAST(sqlc.arg(item_id) AS INTEGER) = 0 OR item_id = CAST(sqlc.arg(item_id) AS INTEGER))
  AND (CAST(sqlc.arg(event) AS TEXT) = '' OR event = CAST(sqlc.arg(event) AS TEXT));

-- name: HistoryForDownload :many
SELECT * FROM history WHERE download_id = ? ORDER BY at;

-- name: ListCleanupDownloads :many
-- Imported downloads to remove from their client once seeding stops
-- ("Remove after import", field notes item 14), and failed ones their
-- client didn't remove when they were refused or rescued (owed.go).
SELECT * FROM downloads WHERE cleanup = 'waiting' ORDER BY finished_at;

-- name: SetDownloadCleanup :exec
UPDATE downloads SET cleanup = @cleanup, cleanup_note = @cleanup_note WHERE id = @id;

-- name: RecentImportHistory :many
-- The newest imports of one kind (the Films and Series banner, v0.1.3).
SELECT id, at, item_id, series_id, quality_id, data_json, event FROM history
WHERE item_kind = @item_kind AND event IN ('imported', 'upgraded')
ORDER BY at DESC LIMIT @lim;

-- name: RecentAlbumArrivals :many
-- The newest album imports with the album and its artist (Music as rows, v0.3.0).
SELECT h.at, h.event, h.quality_id, al.id AS album_id, al.title AS album_title, al.artist_id, ar.name AS artist_name
FROM history h
JOIN albums al ON al.id = h.item_id
JOIN artists ar ON ar.id = al.artist_id
WHERE h.item_kind = 'album' AND h.event IN ('imported', 'upgraded')
ORDER BY h.at DESC, h.id DESC LIMIT @lim;

-- name: RecentArrivals :many
-- The newest imports of films, episodes and albums (the Overview's Just
-- landed hero and Arrivals board, v0.2.2). The event and release name say
-- whether it was an upgrade, and of what kind (v0.4.1, item 92).
SELECT id, at, item_kind, item_id, series_id, quality_id, data_json, event, source_title FROM history
WHERE item_kind IN ('film', 'episode', 'album') AND event IN ('imported', 'upgraded')
ORDER BY at DESC, id DESC LIMIT @lim;

-- name: ImportsBetween :many
-- Imports and upgrades in [since, until), for the Overview's This week
-- numbers (v0.2.2).
SELECT id, at, item_kind, item_id, series_id, data_json FROM history
WHERE item_kind IN ('film', 'episode', 'album') AND event IN ('imported', 'upgraded')
  AND at >= @since AND at < @until
ORDER BY at;

-- name: CountFailedWithHash :one
-- Whether this torrent (by info hash) already failed for the item: a grab
-- of it again, from any indexer, isn't automatic (audit R2-3). Only a
-- failure of the swarm counts: one whose release went on the blocklist (a
-- failure the client reported, a rescue), while it is there. A download
-- that disappeared from the client, or whose files went, says nothing of
-- its swarm (v0.4.4, item 157 D-1).
SELECT COUNT(*) FROM downloads d
WHERE d.item_kind = @item_kind AND d.item_id = @item_id AND d.status = 'failed'
  AND (d.download_id = @hash OR d.download_id LIKE @hash || '#%')
  AND EXISTS (SELECT 1 FROM blocklist b WHERE b.item_kind = d.item_kind AND b.item_id = d.item_id AND b.source_title = d.title);

-- name: ListDownloadsOfClient :many
-- Every download a client had that said where its files are, newest first
-- (item 124's "Left in the download folder").
SELECT * FROM downloads WHERE client_id = ? AND output_path != '' ORDER BY grabbed_at DESC;

-- name: SetHistoryCleanup :exec
-- What became of a download's files after its import (item 124), on the
-- import's history lines: those since its grab (@since), so the time index
-- serves it.
UPDATE history SET data_json = json_set(CASE WHEN json_valid(data_json) THEN data_json ELSE '{}' END, '$.cleanup', CAST(@note AS TEXT))
WHERE download_id = @download_id AND event IN ('imported', 'upgraded') AND at >= @since;
