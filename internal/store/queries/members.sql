-- name: ListMembers :many
SELECT m.user_id, u.username, u.display_name, m.role, m.created_at
FROM host_members m JOIN users u ON u.id = m.user_id
WHERE m.host_id = ? ORDER BY u.username COLLATE NOCASE;

-- name: GetMemberRole :one
SELECT role FROM host_members WHERE host_id = ? AND user_id = ?;

-- name: SetMember :exec
INSERT INTO host_members (host_id, user_id, role, added_by) VALUES (?, ?, ?, ?)
ON CONFLICT(host_id, user_id) DO UPDATE SET role = excluded.role;

-- name: RemoveMember :execrows
DELETE FROM host_members WHERE host_id = ? AND user_id = ?;

-- name: ListEditorIDs :many
SELECT user_id FROM host_members WHERE host_id = ? AND role = 'editor';

-- name: GetHostTokenHost :one
SELECT host_id FROM host_tokens WHERE id = ?;

-- name: RevokeHostTokenByID :execrows
UPDATE host_tokens SET revoked_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ? AND revoked_at IS NULL;
