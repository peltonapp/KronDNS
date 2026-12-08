-- Passkeys (WebAuthn). The handle is the opaque id a passkey stores for the account, so
-- signing in needs no username. credential_json is the library's record of the credential
-- (public key, sign counter, flags); credential_id is kept apart to look it up.
CREATE TABLE user_webauthn (
    user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    handle  BLOB NOT NULL UNIQUE
);

CREATE TABLE passkeys (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    credential_id   BLOB NOT NULL UNIQUE,
    name            TEXT NOT NULL,
    credential_json TEXT NOT NULL,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    last_used_at    TEXT
);
CREATE INDEX passkeys_user_idx ON passkeys(user_id);
