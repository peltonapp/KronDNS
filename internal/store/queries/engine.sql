-- ---- providers ----
-- name: CreateProvider :one
INSERT INTO providers (user_id, kind, name, credentials_enc, key_id)
VALUES (?, ?, ?, ?, ?) RETURNING *;

-- name: ListProviders :many
SELECT * FROM providers WHERE user_id = ? ORDER BY name;

-- name: UpdateProvider :execrows
UPDATE providers SET name = ?, credentials_enc = ?, key_id = ? WHERE id = ? AND user_id = ?;

-- name: GetProvider :one
SELECT * FROM providers WHERE id = ?;

-- name: CountRecordsForProvider :one
SELECT COUNT(*) FROM records WHERE provider_id = ?;

-- name: DeleteProvider :execrows
DELETE FROM providers WHERE id = ? AND user_id = ?;

-- ---- hosts ----
-- name: CreateHost :one
INSERT INTO hosts (user_id, name, mode) VALUES (?, ?, ?) RETURNING *;

-- name: ListHosts :many
SELECT * FROM hosts WHERE user_id = ? ORDER BY name;

-- name: ListDetectHosts :many
SELECT * FROM hosts WHERE mode = 'detect';

-- name: GetHost :one
SELECT * FROM hosts WHERE id = ?;

-- name: SetHostIPv4 :exec
UPDATE hosts SET ipv4 = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?;

-- name: SetHostIPv6 :exec
UPDATE hosts SET ipv6 = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?;

-- name: DeleteHost :execrows
DELETE FROM hosts WHERE id = ? AND user_id = ?;

-- ---- host tokens ----
-- name: CreateHostToken :one
INSERT INTO host_tokens (host_id, prefix, token_hash, label) VALUES (?, ?, ?, ?) RETURNING *;

-- name: GetHostTokenByPrefix :one
SELECT * FROM host_tokens WHERE prefix = ? AND revoked_at IS NULL;

-- name: TouchHostToken :exec
UPDATE host_tokens SET last_used_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?;

-- name: ListHostTokens :many
SELECT * FROM host_tokens WHERE host_id = ? ORDER BY id;

-- name: RevokeHostToken :execrows
UPDATE host_tokens SET revoked_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
WHERE host_tokens.id = ? AND host_tokens.revoked_at IS NULL
  AND host_tokens.host_id IN (SELECT hosts.id FROM hosts WHERE hosts.user_id = ?);

-- ---- records ----
-- name: CreateRecord :one
INSERT INTO records (host_id, provider_id, zone, name, type, ttl) VALUES (?, ?, ?, ?, ?, ?) RETURNING *;

-- name: ListRecordsForUser :many
SELECT r.* FROM records r JOIN hosts h ON h.id = r.host_id WHERE h.user_id = ? ORDER BY r.name, r.type;

-- name: ListEnabledRecordsForHost :many
SELECT * FROM records WHERE host_id = ? AND type = ? AND enabled = 1;

-- name: GetRecord :one
SELECT * FROM records WHERE id = ?;

-- name: SetRecordApplied :exec
UPDATE records SET applied_value = ?, applied_at = strftime('%Y-%m-%dT%H:%M:%fZ','now'),
  status = 'ok', last_error = NULL WHERE id = ?;

-- name: SetRecordStatus :exec
UPDATE records SET status = ?, last_error = ? WHERE id = ?;

-- name: DeleteRecord :execrows
DELETE FROM records WHERE records.id = ? AND records.host_id IN (SELECT hosts.id FROM hosts WHERE hosts.user_id = ?);

-- ---- jobs ----
-- name: UpsertJob :exec
INSERT INTO jobs (record_id, desired, run_after) VALUES (?, ?, ?)
ON CONFLICT(record_id) WHERE state IN ('pending','running')
DO UPDATE SET desired = excluded.desired,
  -- a new value should not wait out the backoff of an older failure
  run_after = CASE WHEN jobs.state = 'pending' THEN excluded.run_after ELSE jobs.run_after END;

-- name: ClaimJob :one
UPDATE jobs SET state = 'running', locked_by = sqlc.arg(worker), locked_until = sqlc.arg(lease_until),
  attempts = attempts + 1
WHERE id = (
  SELECT j.id FROM jobs j
  WHERE (j.state = 'pending' AND j.run_after <= sqlc.arg(now))
     OR (j.state = 'running' AND j.locked_until < sqlc.arg(now))
  ORDER BY j.run_after LIMIT 1)
RETURNING *;

-- name: CompleteJob :execrows
UPDATE jobs SET state = 'done', finished_at = strftime('%Y-%m-%dT%H:%M:%fZ','now'),
  locked_by = NULL, locked_until = NULL, last_error = NULL
WHERE id = ? AND desired = ?;

-- name: RequeueJob :exec
UPDATE jobs SET state = 'pending', run_after = ?, locked_by = NULL, locked_until = NULL, last_error = ?
WHERE id = ?;

-- name: FailJob :exec
UPDATE jobs SET state = 'failed', finished_at = strftime('%Y-%m-%dT%H:%M:%fZ','now'),
  locked_by = NULL, locked_until = NULL, last_error = ?
WHERE id = ?;

-- ---- history and events ----
-- name: InsertIPHistory :exec
INSERT INTO ip_history (host_id, family, ip, source) VALUES (?, ?, ?, ?);

-- name: InsertEvent :one
INSERT INTO events (user_id, host_id, kind, payload) VALUES (?, ?, ?, ?) RETURNING id;

-- name: ListEventsAfter :many
SELECT * FROM events WHERE id > sqlc.arg(after) AND (user_id IS NULL OR user_id = sqlc.arg(user_id))
ORDER BY id LIMIT 200;

-- ---- dashboard ----
-- name: CountHosts :one
SELECT COUNT(*) FROM hosts WHERE user_id = ?;

-- name: RecordStatusCounts :many
SELECT r.status AS status, COUNT(*) AS n FROM records r JOIN hosts h ON h.id = r.host_id
WHERE h.user_id = ? GROUP BY r.status;

-- name: ListRecentEvents :many
SELECT * FROM events WHERE user_id = ? ORDER BY id DESC LIMIT ?;

-- name: EventCountsByDay :many
SELECT substr(created_at, 1, 10) AS day, kind, COUNT(*) AS n FROM events
WHERE user_id = ? AND created_at >= ? AND kind IN ('record.updated', 'ip.changed', 'job.failed')
GROUP BY day, kind;

-- name: CountProviders :one
SELECT COUNT(*) FROM providers WHERE user_id = ?;

-- ---- api tokens (trigger webhook) ----
-- name: CreateAPIToken :one
INSERT INTO api_tokens (user_id, prefix, token_hash, label) VALUES (?, ?, ?, ?) RETURNING *;

-- name: ListAPITokens :many
SELECT * FROM api_tokens WHERE user_id = ? ORDER BY id;

-- name: GetAPITokenByPrefix :one
SELECT * FROM api_tokens WHERE prefix = ? AND revoked_at IS NULL;

-- name: TouchAPIToken :exec
UPDATE api_tokens SET last_used_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?;

-- name: RevokeAPIToken :execrows
UPDATE api_tokens SET revoked_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
WHERE id = ? AND user_id = ? AND revoked_at IS NULL;
