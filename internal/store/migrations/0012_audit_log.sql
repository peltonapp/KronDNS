-- Who did what, and when. Rows are only ever added; the one thing that removes them is
-- the retention setting. Names are copied in, so an entry still reads right after the
-- account or host it names is gone. host_id has no foreign key for the same reason.
CREATE TABLE audit_log (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    actor_id    INTEGER REFERENCES users(id) ON DELETE SET NULL,
    actor       TEXT NOT NULL,                      -- username at the time ("" for an unknown login)
    action      TEXT NOT NULL,                      -- e.g. host.create, user.role, auth.login_failed
    target_type TEXT NOT NULL DEFAULT '',           -- host, user, credential, backup, settings...
    target      TEXT NOT NULL DEFAULT '',           -- its name at the time
    host_id     INTEGER,                            -- set when the entry is about one host
    detail      TEXT NOT NULL DEFAULT '{}',         -- JSON, never secrets
    ip          TEXT NOT NULL DEFAULT ''            -- "cli" when it came from the command line
);
CREATE INDEX audit_at_idx ON audit_log(at);
CREATE INDEX audit_host_idx ON audit_log(host_id, id);
CREATE INDEX audit_actor_idx ON audit_log(actor_id, id);
