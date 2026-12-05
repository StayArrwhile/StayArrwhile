-- Phase 5: indexer manager

-- name: SetIndexerExtras :exec
UPDATE indexers SET definition_id = @definition_id, settings_json = @settings_json, auth = @auth, flaresolverr = @flaresolverr,
    query_limit = @query_limit, grab_limit = @grab_limit, result_limit = @result_limit, rss_interval_min = @rss_interval_min,
    search_timeout_s = @search_timeout_s, updated_at = @now
WHERE id = @id;

-- name: SetIndexerEnabled :exec
UPDATE indexers SET enabled = @enabled, updated_at = @now WHERE id = @id;

-- name: SetIndexerRSSInterval :exec
UPDATE indexers SET rss_interval_min = @rss_interval_min, rss_interval_before = @rss_interval_before, updated_at = @now WHERE id = @id;

-- name: SetIndexerFlareSolverr :exec
UPDATE indexers SET flaresolverr = @flaresolverr, updated_at = @now WHERE id = @id;

-- name: SetIndexerStatusReason :exec
UPDATE indexer_status SET reason = @reason, last_error_at = @last_error_at, last_ok_at = @last_ok_at WHERE indexer_id = @indexer_id;

-- name: ClearIndexerBackoff :exec
UPDATE indexer_status SET disabled_until = 0, failure_count = 0, reason = '', last_error = '' WHERE indexer_id = ?;

-- name: SetIndexerDisabledByUser :exec
INSERT INTO indexer_status (indexer_id, disabled_by_user_at) VALUES (@indexer_id, @at)
ON CONFLICT (indexer_id) DO UPDATE SET disabled_by_user_at = excluded.disabled_by_user_at;

-- name: AddIndexerCall :exec
INSERT INTO indexer_calls (indexer_id, at, kind, ok, ms, status, results) VALUES (@indexer_id, @at, @kind, @ok, @ms, @status, @results);

-- name: CountIndexerCallsSince :one
SELECT COUNT(*) FROM indexer_calls WHERE indexer_id = @indexer_id AND at >= @since AND kind IN (sqlc.slice('kinds'));

-- name: OldestIndexerCallSince :one
SELECT CAST(COALESCE(MIN(at), 0) AS INTEGER) FROM indexer_calls WHERE indexer_id = @indexer_id AND at >= @since AND kind IN (sqlc.slice('kinds'));

-- name: ListIndexerCallsSince :many
SELECT indexer_id, at, kind, ok, ms, status FROM indexer_calls WHERE at >= @since ORDER BY indexer_id, at;

-- name: PruneIndexerCalls :exec
DELETE FROM indexer_calls WHERE at < @before;

-- name: AddIndexerStat :exec
INSERT INTO indexer_stats (indexer_id, day, queries, grabs, failures, total_ms) VALUES (@indexer_id, @day, @queries, @grabs, @failures, @total_ms)
ON CONFLICT (indexer_id, day) DO UPDATE SET queries = queries + excluded.queries, grabs = grabs + excluded.grabs,
    failures = failures + excluded.failures, total_ms = total_ms + excluded.total_ms;

-- name: ListIndexerStatsSince :many
SELECT * FROM indexer_stats WHERE day >= @day ORDER BY indexer_id, day;
