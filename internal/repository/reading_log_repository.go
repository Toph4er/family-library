package repository

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Toph4er/family-library/internal/models"
)

// sqliteReadingLogRepository is the ReadingLogRepository implementation over
// the reading_logs table. The SQL is the same inline SQL the handlers used
// before the repository migration — moved, not reinvented.
type sqliteReadingLogRepository struct {
	db *sql.DB
}

// NewReadingLogRepository returns a ReadingLogRepository backed by the DB.
func NewReadingLogRepository(db *sql.DB) ReadingLogRepository {
	return &sqliteReadingLogRepository{db: db}
}

// readingLogColumns is the shared column list (joined with the book title).
const readingLogColumns = `rl.id, rl.book_id, b.title, rl.start_page, rl.end_page,
	rl.total_pages, rl.entire_book, rl.read_at, rl.reader_name, rl.notes, rl.created_at`

// scanReadingLogRow scans one joined reading-log row.
func scanReadingLogRow(s interface {
	Scan(dest ...interface{}) error
}) (models.ReadingLog, error) {
	var rl models.ReadingLog
	var entireBook int
	err := s.Scan(&rl.ID, &rl.BookID, &rl.BookTitle, &rl.StartPage, &rl.EndPage,
		&rl.TotalPages, &entireBook, &rl.ReadAt, &rl.ReaderName, &rl.Notes, &rl.CreatedAt)
	if err != nil {
		return rl, err
	}
	rl.EntireBook = entireBook != 0
	return rl, nil
}

// List returns all reading log entries with their book titles, newest first
// (the reading-log page listing).
func (r *sqliteReadingLogRepository) List(ctx context.Context) ([]models.ReadingLog, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+readingLogColumns+` FROM reading_logs rl
		 JOIN books b ON b.id = rl.book_id ORDER BY rl.read_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list reading logs: %w", err)
	}
	defer rows.Close()

	logs := make([]models.ReadingLog, 0)
	for rows.Next() {
		rl, err := scanReadingLogRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scan reading log: %w", err)
		}
		logs = append(logs, rl)
	}
	return logs, rows.Err()
}

// Create inserts a reading log entry and returns the new ID.
func (r *sqliteReadingLogRepository) Create(ctx context.Context, entry *models.ReadingLog) (int64, error) {
	entireBook := 0
	if entry.EntireBook {
		entireBook = 1
	}
	result, err := r.db.ExecContext(ctx,
		`INSERT INTO reading_logs (book_id, start_page, end_page, total_pages, entire_book, read_at, reader_name, notes)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.BookID, entry.StartPage, entry.EndPage, entry.TotalPages, entireBook,
		entry.ReadAt, entry.ReaderName, entry.Notes)
	if err != nil {
		return 0, fmt.Errorf("create reading log: %w", err)
	}
	id, _ := result.LastInsertId()
	return id, nil
}

// GetByID returns one reading log entry with its book title (sql.ErrNoRows
// when absent).
func (r *sqliteReadingLogRepository) GetByID(ctx context.Context, id int64) (models.ReadingLog, error) {
	rl, err := scanReadingLogRow(r.db.QueryRowContext(ctx,
		`SELECT `+readingLogColumns+` FROM reading_logs rl
		 JOIN books b ON b.id = rl.book_id WHERE rl.id = ?`, id))
	if err != nil {
		return rl, fmt.Errorf("get reading log %d: %w", id, err)
	}
	return rl, nil
}

// UpdatePartial applies the non-nil fields of the update request. total_pages
// is recalculated from start/end pages (existing values fill the gaps),
// matching the handler's historical behavior.
func (r *sqliteReadingLogRepository) UpdatePartial(ctx context.Context, id int64, input *models.UpdateReadingLogRequest) error {
	var setClauses []string
	var args []interface{}

	if input.StartPage != nil || input.EndPage != nil {
		// Recalculate total_pages, filling gaps from the existing row.
		var sp, ep *int
		if input.StartPage != nil {
			sp = input.StartPage
		} else {
			var existing int
			if err := r.db.QueryRowContext(ctx,
				"SELECT start_page FROM reading_logs WHERE id = ?", id).Scan(&existing); err == nil {
				sp = &existing
			}
		}
		if input.EndPage != nil {
			ep = input.EndPage
		} else {
			var existing int
			if err := r.db.QueryRowContext(ctx,
				"SELECT end_page FROM reading_logs WHERE id = ?", id).Scan(&existing); err == nil {
				ep = &existing
			}
		}
		if sp != nil && ep != nil {
			tot := *ep - *sp + 1
			if tot < 0 {
				tot = 0
			}
			setClauses = append(setClauses, "total_pages = ?")
			args = append(args, tot)
		}
	}

	if input.StartPage != nil {
		setClauses = append(setClauses, "start_page = ?")
		args = append(args, *input.StartPage)
	}
	if input.EndPage != nil {
		setClauses = append(setClauses, "end_page = ?")
		args = append(args, *input.EndPage)
	}
	if input.EntireBook != nil {
		eb := 0
		if *input.EntireBook {
			eb = 1
		}
		setClauses = append(setClauses, "entire_book = ?")
		args = append(args, eb)
	}
	if input.ReadAt != nil && *input.ReadAt != "" {
		setClauses = append(setClauses, "read_at = ?")
		args = append(args, *input.ReadAt)
	}
	if input.ReaderName != nil {
		setClauses = append(setClauses, "reader_name = ?")
		args = append(args, *input.ReaderName)
	}
	if input.Notes != nil {
		setClauses = append(setClauses, "notes = ?")
		args = append(args, *input.Notes)
	}

	if len(setClauses) == 0 {
		return nil // nothing to update — not an error
	}

	args = append(args, id)
	// #nosec G202 -- setClauses contains only hardcoded column names
	query := "UPDATE reading_logs SET " + joinClauses(setClauses) + " WHERE id = ?"
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("update reading log: %w", err)
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// Delete removes a reading log entry by ID.
func (r *sqliteReadingLogRepository) Delete(ctx context.Context, id int64) error {
	result, err := r.db.ExecContext(ctx, "DELETE FROM reading_logs WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete reading log: %w", err)
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// joinClauses joins SET clauses with ", ".
func joinClauses(clauses []string) string {
	out := ""
	for i, c := range clauses {
		if i > 0 {
			out += ", "
		}
		out += c
	}
	return out
}
