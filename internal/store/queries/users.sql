-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: CreateUser :one
INSERT INTO users (username, email, display_name, password_hash, role, avatar_source)
VALUES (?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = ?;

-- name: GetUserByLogin :one
SELECT * FROM users WHERE username = ?1 OR email = ?1 LIMIT 1;

-- name: UpdateUserProfile :one
UPDATE users SET display_name = ?, email = ?, avatar_source = ? WHERE id = ? RETURNING *;

-- name: UpdateUserPassword :exec
UPDATE users SET password_hash = ? WHERE id = ?;

-- name: ListUsers :many
SELECT * FROM users ORDER BY username;

-- name: DeleteUser :execrows
DELETE FROM users WHERE id = ?;

-- name: CountAdmins :one
SELECT COUNT(*) FROM users WHERE role = 'admin';

-- name: UpdateUserRole :exec
UPDATE users SET role = ? WHERE id = ?;

-- name: CreateInvite :one
INSERT INTO invites (token_hash, email, role, created_by, expires_at) VALUES (?, ?, ?, ?, ?) RETURNING *;

-- name: ListPendingInvites :many
SELECT * FROM invites WHERE used_at IS NULL AND expires_at > ? ORDER BY id DESC;

-- name: GetInviteByHash :one
SELECT * FROM invites WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?;

-- name: MarkInviteUsed :execrows
UPDATE invites SET used_at = ? WHERE id = ? AND used_at IS NULL;

-- name: DeleteInvite :execrows
DELETE FROM invites WHERE id = ? AND used_at IS NULL;

-- name: MarkWelcomed :exec
UPDATE users SET welcomed_at = ? WHERE id = ? AND welcomed_at IS NULL;

-- name: SetUserTheme :exec
UPDATE users SET theme = ? WHERE id = ?;

-- name: GetNotificationPrefs :one
SELECT * FROM notification_prefs WHERE user_id = ?;

-- name: UpsertNotificationPrefs :exec
INSERT INTO notification_prefs (user_id, on_failed, on_ip_change, on_flap, flap_count, flap_hours, email, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ','now'))
ON CONFLICT(user_id) DO UPDATE SET
    on_failed = excluded.on_failed, on_ip_change = excluded.on_ip_change, on_flap = excluded.on_flap,
    flap_count = excluded.flap_count, flap_hours = excluded.flap_hours, email = excluded.email,
    updated_at = excluded.updated_at;

-- name: CountIPChanges :one
SELECT COUNT(*) FROM events
WHERE user_id = ? AND kind = 'ip.changed' AND created_at >= ? AND json_extract(payload, '$.host') = ?
  AND COALESCE(json_extract(payload, '$.old'), '') <> '';  -- the first address a host gets is not a change
