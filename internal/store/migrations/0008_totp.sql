-- Two-factor sign-in with an authenticator app (TOTP).
CREATE TABLE user_totp (
    user_id    INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    secret_enc BLOB NOT NULL,                       -- the shared secret, sealed with the master key
    enabled_at TEXT,                                -- NULL while the person is still scanning the code
    last_step  INTEGER NOT NULL DEFAULT 0,          -- newest time step accepted: a code works once
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

-- Single-use codes for a lost phone. Only a hash is stored.
CREATE TABLE recovery_codes (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash BLOB NOT NULL,
    used_at   TEXT,
    UNIQUE (user_id, code_hash)
);
