-- name: InsertAudit :exec
INSERT INTO audit_log (actor_id, actor, action, target_type, target, host_id, detail, ip)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: PruneAudit :execrows
DELETE FROM audit_log WHERE at < ?;
