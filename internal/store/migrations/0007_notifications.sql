-- Per-user alert preferences. A user without a row has the defaults below.
CREATE TABLE notification_prefs (
    user_id      INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    on_failed    INTEGER NOT NULL DEFAULT 1 CHECK (on_failed IN (0, 1)),     -- a domain update gave up
    on_ip_change INTEGER NOT NULL DEFAULT 0 CHECK (on_ip_change IN (0, 1)),  -- the address changed
    on_flap      INTEGER NOT NULL DEFAULT 0 CHECK (on_flap IN (0, 1)),       -- it changed too often
    flap_count   INTEGER NOT NULL DEFAULT 3 CHECK (flap_count BETWEEN 2 AND 100),
    flap_hours   INTEGER NOT NULL DEFAULT 24 CHECK (flap_hours BETWEEN 1 AND 720),
    email        INTEGER NOT NULL DEFAULT 1 CHECK (email IN (0, 1)),         -- deliver by email
    updated_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
-- Counting address changes per host inside a time window.
CREATE INDEX events_kind_idx ON events(user_id, kind, created_at);
