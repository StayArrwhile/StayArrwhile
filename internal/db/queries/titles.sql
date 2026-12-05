-- v0.3.2: title pages (F24), collections and "Add with" (item 56).

-- name: SetFilmCollection :exec
UPDATE films SET collection_id = @collection_id, tagline = @tagline, collection_checked_at = @now WHERE id = @id;

-- name: CountFilmsNeverCheckedForCollection :one
SELECT count(*) FROM films WHERE collection_checked_at = 0;

-- name: UpsertCollection :exec
INSERT INTO collections (tmdb_id, name, poster_path, backdrop_path)
VALUES (@tmdb_id, @name, @poster_path, @backdrop_path)
ON CONFLICT (tmdb_id) DO UPDATE SET name = excluded.name, poster_path = excluded.poster_path,
    backdrop_path = excluded.backdrop_path;

-- name: SetCollectionParts :exec
UPDATE collections SET overview = @overview, parts_json = @parts_json, refreshed_at = @now WHERE tmdb_id = @tmdb_id;

-- name: GetCollection :one
SELECT * FROM collections WHERE tmdb_id = ?;

-- name: ListCollections :many
SELECT * FROM collections ORDER BY name;

-- name: ListFilmsInCollections :many
-- Every library film that belongs to a collection, newest first: the Films
-- page's Collections row and a film's "2 of 3 here" count from it. "Here"
-- is what Discover calls in the library: followed, or with a file. A film
-- that is only listed (not followed, no file) doesn't count.
SELECT id, tmdb_id, title, collection_id, certification, poster_path, added_at
FROM films WHERE collection_id != 0 AND (monitored = 1 OR file_id IS NOT NULL) ORDER BY added_at DESC;

-- name: ListFilmsOfCollection :many
SELECT id, tmdb_id, title, certification FROM films
WHERE collection_id = ? AND (monitored = 1 OR file_id IS NOT NULL);

-- name: SetRequestOptions :exec
UPDATE requests SET options_json = @options_json, added_by = @added_by WHERE id = @id;

-- name: GetAddChoice :one
SELECT choice_json FROM add_choices WHERE user_id = ? AND kind = ?;

-- name: PutAddChoice :exec
INSERT INTO add_choices (user_id, kind, choice_json, updated_at) VALUES (@user_id, @kind, @choice_json, @now)
ON CONFLICT (user_id, kind) DO UPDATE SET choice_json = excluded.choice_json, updated_at = excluded.updated_at;

-- name: ListFilmsNeverCheckedForCollection :many
SELECT id, title FROM films WHERE collection_checked_at = 0 ORDER BY id;

-- name: GetMigratedItem :one
-- Where a film or series was brought over from (the *arr import), if it was.
-- A series is carried by the import and brought in just after (consumed_at).
SELECT app, title, CAST(max(at, consumed_at) AS INTEGER) AS at FROM migrate_items
WHERE kind = @kind AND target_id = @target_id
  AND (outcome IN ('imported', 'merged') OR (outcome = 'carried' AND consumed_at != 0))
ORDER BY at LIMIT 1;
