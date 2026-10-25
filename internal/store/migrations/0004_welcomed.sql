-- The welcome animation plays once per account. Existing accounts have already
-- been through setup, so they are marked as welcomed.
ALTER TABLE users ADD COLUMN welcomed_at TEXT;
UPDATE users SET welcomed_at = created_at;
