// Package tests provides integration and unit tests for the library backend.
package tests

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/handlers"
	"github.com/Toph4er/family-library/internal/repository"
)

// seedReadingLogForValidation creates one book and one reading log entry,
// returning the log's ID and its stored read_at as read back from the DB.
func seedReadingLogForValidation(t *testing.T, env *testEnv) (int64, string) {
	t.Helper()
	seedBook(t, env, "Validation Probe Book", "Probe Author")
	var bookID int64
	if err := env.db.QueryRow("SELECT id FROM books WHERE title = ?", "Validation Probe Book").Scan(&bookID); err != nil {
		t.Fatalf("query book id: %v", err)
	}
	res, err := env.db.Exec(`INSERT INTO reading_logs (book_id, reader_name, read_at, entire_book, start_page, end_page, total_pages)
		VALUES (?, 'Validator', '2024-01-15 10:00:00', 1, 1, 100, 100)`, bookID)
	if err != nil {
		t.Fatalf("insert reading log: %v", err)
	}
	logID, _ := res.LastInsertId()
	return logID, readAtOf(t, env, logID)
}

func readAtOf(t *testing.T, env *testEnv, logID int64) string {
	t.Helper()
	var v string
	if err := env.db.QueryRow("SELECT read_at FROM reading_logs WHERE id = ?", logID).Scan(&v); err != nil {
		t.Fatalf("query read_at: %v", err)
	}
	return v
}

// TestReadingLogCreate_InvalidReadAtRejected pins that an unparseable
// non-empty read_at is a 400 (it used to be silently replaced with "now"),
// while a blank read_at still defaults to now and succeeds.
func TestReadingLogCreate_InvalidReadAtRejected(t *testing.T) {
	env := setupTestEnv(t)
	seedBook(t, env, "Validation Probe Book", "Probe Author")
	var bookID int64
	if err := env.db.QueryRow("SELECT id FROM books WHERE title = ?", "Validation Probe Book").Scan(&bookID); err != nil {
		t.Fatalf("query book id: %v", err)
	}
	repo := repository.NewReadingLogRepository(env.db)
	handler := handlers.HTMLCreateReadingLogHandler(env.db, repo)

	post := func(readAt string) int {
		form := url.Values{}
		form.Set("book_id", strconv.FormatInt(bookID, 10))
		form.Set("reader_name", "Validator")
		form.Set("read_at", readAt)
		req := httptest.NewRequest("POST", "/reading-logs", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := post("not-a-date"); code != http.StatusBadRequest {
		t.Fatalf("garbage read_at: expected 400, got %d", code)
	}
	if code := post("2024-13-45T99:99"); code != http.StatusBadRequest {
		t.Fatalf("impossible date: expected 400, got %d", code)
	}
	if code := post(""); code != http.StatusOK {
		t.Fatalf("blank read_at: expected 200 (defaults to now), got %d", code)
	}
	// Exactly one row created (from the blank case).
	var count int
	if err := env.db.QueryRow("SELECT COUNT(*) FROM reading_logs WHERE book_id = ?", bookID).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 reading log (blank case only), got %d", count)
	}
}

// TestReadingLogUpdate_InvalidReadAtRejected pins the update handler: garbage
// read_at is a 400 and leaves the stored value untouched; blank read_at is a
// 200 and also leaves it untouched (repository skip semantics).
func TestReadingLogUpdate_InvalidReadAtRejected(t *testing.T) {
	env := setupTestEnv(t)
	logID, original := seedReadingLogForValidation(t, env)
	repo := repository.NewReadingLogRepository(env.db)
	handler := handlers.HTMLUpdateReadingLogHandler(repo)

	put := func(readAt string) int {
		form := url.Values{}
		form.Set("reader_name", "Validator")
		form.Set("read_at", readAt)
		req := httptest.NewRequest("PUT", "/reading-logs/0/update", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req = setURLParam(req, "id", strconv.FormatInt(logID, 10))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := put("garbage"); code != http.StatusBadRequest {
		t.Fatalf("garbage read_at: expected 400, got %d", code)
	}
	if got := readAtOf(t, env, logID); got != original {
		t.Fatalf("read_at changed after rejected update: %q -> %q", original, got)
	}

	if code := put(""); code != http.StatusOK {
		t.Fatalf("blank read_at: expected 200, got %d", code)
	}
	if got := readAtOf(t, env, logID); got != original {
		t.Fatalf("read_at changed after blank update: %q -> %q", original, got)
	}
}
