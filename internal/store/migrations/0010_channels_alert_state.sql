-- Extra ways to be alerted (ntfy, Pushover). The settings hold keys and tokens, so they are
-- sealed with the master key like provider credentials.
CREATE TABLE notification_channels (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL,
    name       TEXT NOT NULL,
    config_enc BLOB NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX notification_channels_user_idx ON notification_channels(user_id);

-- What was already alerted about, so a restart does not repeat a failure alert that went
-- out an hour ago. key is "fail|user|record" or "flap|user|host".
CREATE TABLE alert_state (
    key     TEXT PRIMARY KEY,
    seen_at TEXT NOT NULL
);
