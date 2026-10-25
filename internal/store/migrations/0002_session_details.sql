-- Sessions get a public id (safe to show in the UI) and device details.
ALTER TABLE sessions ADD COLUMN public_id    TEXT;
ALTER TABLE sessions ADD COLUMN user_agent   TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN ip           TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN last_seen_at TEXT NOT NULL DEFAULT '';

UPDATE sessions SET public_id = lower(hex(randomblob(8))) WHERE public_id IS NULL;
UPDATE sessions SET last_seen_at = created_at WHERE last_seen_at = '';
CREATE UNIQUE INDEX sessions_public_id_idx ON sessions(public_id);
