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
