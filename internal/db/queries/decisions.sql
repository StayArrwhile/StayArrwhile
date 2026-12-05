-- Quality definitions

-- name: ListQualityDefinitions :many
SELECT * FROM quality_definitions ORDER BY quality_id;

-- name: UpsertQualityDefinition :exec
INSERT INTO quality_definitions (quality_id, title, min_size, preferred_size, max_size)
VALUES (@quality_id, @title, @min_size, @preferred_size, @max_size)
ON CONFLICT (quality_id) DO UPDATE SET title = excluded.title, min_size = excluded.min_size,
    preferred_size = excluded.preferred_size, max_size = excluded.max_size;

-- Quality profiles

-- name: ListQualityProfiles :many
SELECT * FROM quality_profiles ORDER BY name;

-- name: GetQualityProfile :one
SELECT * FROM quality_profiles WHERE id = ?;

-- name: GetQualityProfileByName :one
SELECT * FROM quality_profiles WHERE name = ?;

-- name: CreateQualityProfile :one
INSERT INTO quality_profiles (name, kind, upgrade_allowed, cutoff, items_json, min_format_score, cutoff_format_score,
    min_upgrade_format_score, language, required_formats_json, min_seeders, created_at, updated_at)
VALUES (@name, @kind, @upgrade_allowed, @cutoff, @items_json, @min_format_score, @cutoff_format_score,
    @min_upgrade_format_score, @language, @required_formats_json, @min_seeders, @now, @now)
RETURNING *;

-- name: UpdateQualityProfile :exec
UPDATE quality_profiles SET name = @name, upgrade_allowed = @upgrade_allowed, cutoff = @cutoff, items_json = @items_json,
    min_format_score = @min_format_score, cutoff_format_score = @cutoff_format_score,
    min_upgrade_format_score = @min_upgrade_format_score, language = @language,
    required_formats_json = @required_formats_json, min_seeders = @min_seeders, updated_at = @now
WHERE id = @id;

-- name: SetQualityProfileMinSeeders :exec
UPDATE quality_profiles SET min_seeders = @min_seeders WHERE id = @id;

-- name: DeleteQualityProfile :exec
DELETE FROM quality_profiles WHERE id = ?;

-- name: CountFilmsWithProfile :one
SELECT count(*) FROM films WHERE profile_id = ?;

-- name: ListProfileScores :many
SELECT * FROM profile_format_scores WHERE profile_id = ?;

-- name: ListAllProfileScores :many
SELECT * FROM profile_format_scores;

-- name: ClearProfileScores :exec
DELETE FROM profile_format_scores WHERE profile_id = ?;

-- name: SetProfileScore :exec
INSERT INTO profile_format_scores (profile_id, custom_format_id, score) VALUES (@profile_id, @custom_format_id, @score)
ON CONFLICT (profile_id, custom_format_id) DO UPDATE SET score = excluded.score;

-- Custom formats

-- name: ListCustomFormats :many
SELECT * FROM custom_formats ORDER BY name;

-- name: GetCustomFormat :one
SELECT * FROM custom_formats WHERE id = ?;

-- name: CreateCustomFormat :one
INSERT INTO custom_formats (name, include_when_renaming, specs_json, created_at, updated_at)
VALUES (@name, @include_when_renaming, @specs_json, @now, @now) RETURNING *;

-- name: UpdateCustomFormat :exec
UPDATE custom_formats SET name = @name, include_when_renaming = @include_when_renaming, specs_json = @specs_json, updated_at = @now
WHERE id = @id;

-- name: DeleteCustomFormat :exec
DELETE FROM custom_formats WHERE id = ?;

-- Delay profiles

-- name: ListDelayProfiles :many
SELECT * FROM delay_profiles ORDER BY ord;

-- name: CreateDelayProfile :one
INSERT INTO delay_profiles (ord, preferred_protocol, usenet_delay_min, torrent_delay_min, bypass_if_highest_quality,
    bypass_if_score_above, tags_json)
VALUES (@ord, @preferred_protocol, @usenet_delay_min, @torrent_delay_min, @bypass_if_highest_quality,
    @bypass_if_score_above, @tags_json) RETURNING *;

-- name: UpdateDelayProfile :exec
UPDATE delay_profiles SET ord = @ord, preferred_protocol = @preferred_protocol, usenet_delay_min = @usenet_delay_min,
    torrent_delay_min = @torrent_delay_min, bypass_if_highest_quality = @bypass_if_highest_quality,
    bypass_if_score_above = @bypass_if_score_above, tags_json = @tags_json
WHERE id = @id;

-- name: DeleteDelayProfile :exec
DELETE FROM delay_profiles WHERE id = ?;

-- Blocklist

-- name: AddBlocklist :one
INSERT INTO blocklist (item_kind, item_id, source_title, indexer_id, indexer, protocol, quality_id, size, guid, reason, added_at)
VALUES (@item_kind, @item_id, @source_title, @indexer_id, @indexer, @protocol, @quality_id, @size, @guid, @reason, @added_at)
RETURNING *;

-- name: ListBlocklistForItem :many
SELECT * FROM blocklist WHERE item_kind = ? AND item_id = ?;

-- name: ListBlocklist :many
SELECT * FROM blocklist ORDER BY added_at DESC LIMIT @lim OFFSET @off;

-- name: DeleteBlocklist :exec
DELETE FROM blocklist WHERE id = ?;

-- Pending releases

-- name: UpsertPending :exec
INSERT INTO pending_releases (item_kind, item_id, title, candidate_json, pending_until, added_at)
VALUES (@item_kind, @item_id, @title, @candidate_json, @pending_until, @added_at)
ON CONFLICT (item_kind, item_id, title) DO UPDATE SET candidate_json = excluded.candidate_json, pending_until = excluded.pending_until;

-- name: ListPendingForItem :many
SELECT * FROM pending_releases WHERE item_kind = ? AND item_id = ?;

-- name: ListPendingDue :many
SELECT DISTINCT item_kind, item_id FROM pending_releases WHERE pending_until <= ?;

-- name: ListPending :many
SELECT * FROM pending_releases ORDER BY pending_until;

-- name: ClearPendingForItem :exec
DELETE FROM pending_releases WHERE item_kind = ? AND item_id = ?;

-- What holds a quality profile (field notes item 95: deleting one).

-- name: CountSeriesWithProfile :one
SELECT count(*) FROM series WHERE profile_id = ?;

-- name: CountOpenRequestsWithProfile :one
SELECT count(*) FROM requests WHERE profile_id = ? AND status IN ('pending', 'approved', 'searching');

-- name: ListUsersAllowedProfile :many
SELECT u.id, u.display_name FROM user_profiles up JOIN users u ON u.id = up.user_id
WHERE up.profile_id = ? ORDER BY u.display_name COLLATE NOCASE;

-- name: ListRootFoldersWithDefaultProfile :many
SELECT * FROM root_folders WHERE default_profile_id = ? ORDER BY path;

-- name: MoveFilmsProfile :execrows
UPDATE films SET profile_id = @to_id WHERE profile_id = @from_id;

-- name: MoveSeriesProfile :execrows
UPDATE series SET profile_id = @to_id WHERE profile_id = @from_id;

-- name: MoveArtistsProfile :execrows
UPDATE artists SET profile_id = @to_id WHERE profile_id = @from_id;

-- name: MoveOpenRequestsProfile :execrows
UPDATE requests SET profile_id = @to_id WHERE profile_id = @from_id AND status IN ('pending', 'approved', 'searching');

-- name: MoveRootFolderDefaultProfile :execrows
UPDATE root_folders SET default_profile_id = @to_id WHERE default_profile_id = @from_id;

-- name: MoveUserProfiles :execrows
-- A person allowed both keeps the one row they had for the target.
UPDATE OR IGNORE user_profiles SET profile_id = @to_id WHERE profile_id = @from_id;

-- name: DeleteUserProfilesFor :exec
DELETE FROM user_profiles WHERE profile_id = ?;

-- name: DeleteQualityProfileAssignment :exec
DELETE FROM subtitle_assignments WHERE target_kind = 'quality_profile' AND target_id = ?;

-- name: ClearDuePendingForItem :exec
-- After a due held release was looked at again: one that wasn't grabbed and
-- isn't held anew (its delay is over, so it was rejected) goes (audit R1-7).
DELETE FROM pending_releases WHERE item_kind = @item_kind AND item_id = @item_id AND pending_until <= @now;
