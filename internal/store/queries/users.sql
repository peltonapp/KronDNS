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
