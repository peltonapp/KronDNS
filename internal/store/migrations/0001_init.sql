-- KronDNS initial schema (SQLite dialect).
-- Portability notes for the PostgreSQL port:
--   * TEXT timestamps (RFC 3339 UTC) -> timestamptz
--   * INTEGER PRIMARY KEY AUTOINCREMENT -> bigint generated always as identity
--   * BLOB -> bytea, partial unique indexes and CHECK constraints carry over as-is

CREATE TABLE users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
    email         TEXT UNIQUE COLLATE NOCASE,      -- optional; NULLs do not collide
    display_name  TEXT NOT NULL,
    password_hash TEXT NOT NULL,                    -- argon2id (PHC string)
    role          TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin','user')),
    avatar_source TEXT NOT NULL DEFAULT 'initials' CHECK (avatar_source IN ('initials','gravatar')),
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

-- Instance-wide key/value settings (JSON values). Secrets inside are AEAD-encrypted.
CREATE TABLE settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

-- Invite links; sent by email or copied by an admin. Only the hash is stored.
CREATE TABLE invites (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    token_hash BLOB NOT NULL UNIQUE,
    email      TEXT,
    created_by INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TEXT NOT NULL,
    used_at    TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

-- Server-side cache of proxied Gravatar images (browsers never contact Gravatar).
CREATE TABLE avatar_cache (
    user_id      INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    data         BLOB,                              -- NULL = Gravatar has no image
    content_type TEXT,
    fetched_at   TEXT NOT NULL
);

CREATE TABLE sessions (
    id_hash    BLOB PRIMARY KEY,                    -- sha256 of the cookie value
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    expires_at TEXT NOT NULL
);
CREATE INDEX sessions_user_idx ON sessions(user_id);
CREATE INDEX sessions_expires_idx ON sessions(expires_at);

-- Registrar / DNS provider accounts. Credentials are AEAD-encrypted.
CREATE TABLE providers (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind            TEXT NOT NULL,                  -- e.g. cloudflare, hetzner, custom_url
    name            TEXT NOT NULL,
    credentials_enc BLOB NOT NULL,                  -- nonce || ciphertext
    key_id          TEXT NOT NULL,                  -- master key version, enables rotation
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (user_id, name)
);

-- A host is the logical thing whose IP we track. mode decides who reports it.
CREATE TABLE hosts (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    mode       TEXT NOT NULL CHECK (mode IN ('detect','push')),
    ipv4       TEXT,
    ipv6       TEXT,
    updated_at TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (user_id, name)
);

-- Push credentials (dyndns2 password / webhook token). Only a hash is stored.
CREATE TABLE host_tokens (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    host_id      INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    prefix       TEXT NOT NULL UNIQUE,              -- public lookup id, shown in UI
    token_hash   BLOB NOT NULL,                     -- sha256 of the secret part
    label        TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    last_used_at TEXT,
    revoked_at   TEXT
);
CREATE INDEX host_tokens_host_idx ON host_tokens(host_id);

-- DNS records kept in sync with a host's address.
CREATE TABLE records (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    host_id         INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    provider_id     INTEGER NOT NULL REFERENCES providers(id) ON DELETE RESTRICT,
    zone            TEXT NOT NULL,
    name            TEXT NOT NULL,                  -- fqdn
    type            TEXT NOT NULL CHECK (type IN ('A','AAAA')),
    ttl             INTEGER NOT NULL DEFAULT 60,
    enabled         INTEGER NOT NULL DEFAULT 1,
    applied_value   TEXT,                           -- last value confirmed at provider
    applied_at      TEXT,
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending','ok','error','drifted')),
    last_error      TEXT,
    UNIQUE (provider_id, name, type)
);
CREATE INDEX records_host_idx ON records(host_id);

-- Queue of record updates. At most one open job per record (dedupe).
CREATE TABLE jobs (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    record_id    INTEGER NOT NULL REFERENCES records(id) ON DELETE CASCADE,
    desired      TEXT NOT NULL,
    state        TEXT NOT NULL DEFAULT 'pending'
                 CHECK (state IN ('pending','running','done','failed')),
    attempts     INTEGER NOT NULL DEFAULT 0,
    run_after    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    locked_by    TEXT,
    locked_until TEXT,
    last_error   TEXT,
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    finished_at  TEXT
);
CREATE UNIQUE INDEX jobs_one_open_per_record
    ON jobs(record_id) WHERE state IN ('pending','running');
CREATE INDEX jobs_claim_idx ON jobs(run_after) WHERE state = 'pending';

-- Append-only history of detected/pushed addresses.
CREATE TABLE ip_history (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    host_id     INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    family      INTEGER NOT NULL CHECK (family IN (4,6)),
    ip          TEXT NOT NULL,
    source      TEXT NOT NULL,                      -- detect | dyndns2 | webhook | agent
    observed_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX ip_history_host_idx ON ip_history(host_id, observed_at);

-- Authoritative-nameserver comparison results.
CREATE TABLE drift_checks (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    record_id  INTEGER NOT NULL REFERENCES records(id) ON DELETE CASCADE,
    expected   TEXT NOT NULL,
    observed   TEXT,
    drifted    INTEGER NOT NULL,
    checked_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX drift_checks_record_idx ON drift_checks(record_id, checked_at);

-- Event log. The autoincrement id doubles as the SSE Last-Event-ID.
CREATE TABLE events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id    INTEGER REFERENCES users(id) ON DELETE CASCADE,  -- NULL = system-wide
    kind       TEXT NOT NULL,                       -- ip.changed, record.updated, job.failed, ...
    payload    TEXT NOT NULL DEFAULT '{}',          -- JSON
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX events_user_idx ON events(user_id, id);
