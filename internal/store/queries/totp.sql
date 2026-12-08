-- name: GetTOTP :one
SELECT * FROM user_totp WHERE user_id = ?;

-- name: StartTOTP :exec
INSERT INTO user_totp (user_id, secret_enc, enabled_at, last_step) VALUES (?, ?, NULL, 0)
ON CONFLICT(user_id) DO UPDATE SET secret_enc = excluded.secret_enc, enabled_at = NULL, last_step = 0;

-- name: EnableTOTP :exec
UPDATE user_totp SET enabled_at = strftime('%Y-%m-%dT%H:%M:%fZ','now'), last_step = ? WHERE user_id = ?;

-- A code is accepted once: the step must be newer than the last one used.
-- name: UseTOTPStep :execrows
UPDATE user_totp SET last_step = sqlc.arg(step)
WHERE user_id = sqlc.arg(user_id) AND enabled_at IS NOT NULL AND last_step < sqlc.arg(step);

-- name: DeleteTOTP :exec
DELETE FROM user_totp WHERE user_id = ?;

-- name: AddRecoveryCode :exec
INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?);

-- name: UseRecoveryCode :execrows
UPDATE recovery_codes SET used_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
WHERE user_id = ? AND code_hash = ? AND used_at IS NULL;

-- name: CountRecoveryCodes :one
SELECT COUNT(*) FROM recovery_codes WHERE user_id = ? AND used_at IS NULL;

-- name: DeleteRecoveryCodes :exec
DELETE FROM recovery_codes WHERE user_id = ?;
