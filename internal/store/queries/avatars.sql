-- name: GetAvatarCache :one
SELECT * FROM avatar_cache WHERE user_id = ?;

-- name: UpsertAvatarCache :exec
INSERT INTO avatar_cache (user_id, data, content_type, fetched_at) VALUES (?, ?, ?, ?)
ON CONFLICT(user_id) DO UPDATE SET data = excluded.data,
  content_type = excluded.content_type, fetched_at = excluded.fetched_at;

-- name: DeleteAvatarCache :exec
DELETE FROM avatar_cache WHERE user_id = ?;
