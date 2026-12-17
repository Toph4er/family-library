-- +goose Up
-- The external-book concept is fully removed; the column is dead.
-- SQLite >= 3.35 supports DROP COLUMN; older builds would need a table rebuild.
ALTER TABLE books DROP COLUMN source;

-- +goose Down
ALTER TABLE books ADD COLUMN source TEXT DEFAULT 'collection' CHECK(source IN ('collection', 'external'));