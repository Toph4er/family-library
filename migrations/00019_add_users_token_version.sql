-- +goose Up
-- B3: per-user session epoch. Embedded in the session at login and compared
-- against the users row on every auth check, so deleting or demoting a user
-- revokes their sessions immediately (bump token_version). Existing rows get 1.
ALTER TABLE users ADD COLUMN token_version INTEGER NOT NULL DEFAULT 1;

-- +goose Down
-- SQLite >= 3.35 supports DROP COLUMN; older builds would need a table rebuild.
ALTER TABLE users DROP COLUMN token_version;