-- name: ListChannels :many
SELECT * FROM notification_channels WHERE user_id = ? ORDER BY id;

-- name: CreateChannel :one
INSERT INTO notification_channels (user_id, kind, name, config_enc) VALUES (?, ?, ?, ?) RETURNING *;

-- name: GetChannel :one
SELECT * FROM notification_channels WHERE id = ? AND user_id = ?;

-- name: DeleteChannel :execrows
DELETE FROM notification_channels WHERE id = ? AND user_id = ?;

-- name: CountChannels :one
SELECT COUNT(*) FROM notification_channels WHERE user_id = ?;

-- name: PutAlertState :exec
INSERT INTO alert_state (key, seen_at) VALUES (?, ?)
ON CONFLICT(key) DO UPDATE SET seen_at = excluded.seen_at;

-- name: DropAlertState :exec
DELETE FROM alert_state WHERE key = ?;

-- name: ListAlertState :many
SELECT key, seen_at FROM alert_state WHERE seen_at >= ?;

-- name: PruneAlertState :exec
DELETE FROM alert_state WHERE seen_at < ?;
