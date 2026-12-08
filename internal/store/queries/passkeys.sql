-- name: GetWebAuthnHandle :one
SELECT handle FROM user_webauthn WHERE user_id = ?;

-- name: SetWebAuthnHandle :exec
INSERT INTO user_webauthn (user_id, handle) VALUES (?, ?) ON CONFLICT(user_id) DO NOTHING;

-- name: ListPasskeys :many
SELECT * FROM passkeys WHERE user_id = ? ORDER BY id;

-- name: CreatePasskey :one
INSERT INTO passkeys (user_id, credential_id, name, credential_json) VALUES (?, ?, ?, ?) RETURNING *;

-- name: GetPasskeyByCredential :one
SELECT * FROM passkeys WHERE credential_id = ?;

-- name: TouchPasskey :exec
UPDATE passkeys SET credential_json = ?, last_used_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?;

-- name: DeletePasskey :execrows
DELETE FROM passkeys WHERE id = ? AND user_id = ?;

-- name: CountPasskeys :one
SELECT COUNT(*) FROM passkeys WHERE user_id = ?;
