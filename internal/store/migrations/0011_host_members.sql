-- Sharing a host with other accounts. The owner (hosts.user_id) can always do everything;
-- an editor can update and manage push tokens, a viewer can only look.
CREATE TABLE host_members (
    host_id    INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('viewer', 'editor')),
    added_by   INTEGER REFERENCES users(id) ON DELETE SET NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY (host_id, user_id)
);
CREATE INDEX host_members_user_idx ON host_members(user_id);

-- Events carry the host they are about, so people a host is shared with see its activity.
ALTER TABLE events ADD COLUMN host_id INTEGER;
CREATE INDEX events_host_idx ON events(host_id, id);
