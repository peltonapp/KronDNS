-- name: CreateSession :exec
INSERT INTO sessions (id_hash, public_id, user_id, user_agent, ip, last_seen_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = sqlc.arg(now) WHERE id_hash = sqlc.arg(id_hash) AND last_seen_at < sqlc.arg(stale_before);

-- name: ListSessions :many
SELECT id_hash, public_id, user_agent, ip, created_at, last_seen_at, expires_at
FROM sessions WHERE user_id = ? AND expires_at > ? ORDER BY last_seen_at DESC;

-- name: DeleteSessionByPublicID :execrows
DELETE FROM sessions WHERE public_id = ? AND user_id = ?;

-- name: DeleteAllSessions :exec
DELETE FROM sessions WHERE user_id = ?;

-- name: GetSessionUser :one
SELECT u.* FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.id_hash = ? AND s.expires_at > ?;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE id_hash = ?;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= ?;

-- name: DeleteOtherSessions :exec
DELETE FROM sessions WHERE user_id = ? AND id_hash != ?;
