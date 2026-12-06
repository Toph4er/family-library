-- +goose Up
-- Batch A (A8): missing indexes for the reading-log joins/sorts and the
-- default books listing sort order.
--   * reading_logs.book_id    — FK join/filter (books page detail, log by book)
--   * reading_logs.read_at    — reading-log page orders newest-first
--   * books.created_at DESC   — books list default sort (newest first)
CREATE INDEX IF NOT EXISTS idx_reading_logs_book_id ON reading_logs(book_id);
CREATE INDEX IF NOT EXISTS idx_reading_logs_read_at ON reading_logs(read_at DESC);
CREATE INDEX IF NOT EXISTS idx_books_created_at_desc ON books(created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_reading_logs_book_id;
DROP INDEX IF EXISTS idx_reading_logs_read_at;
DROP INDEX IF EXISTS idx_books_created_at_desc;
