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

// ---------- A1: missing `return` after generic db.Exec error ----------
//
// books_forms.go HTMLCreateBookHandler / HTMLUpdateBookHandler handled a
// non-UNIQUE db.Exec error by writing the 500 response and then FALLING
// THROUGH to result.LastInsertId()/result.RowsAffected() on a nil result —
// a nil-interface panic that also double-wrote the response. The regression
// trigger is any non-UNIQUE constraint violation; the books.book_type CHECK
// constraint (00002) is the convenient one.

func TestHTMLCreateBookHandler_NonUniqueConstraintError(t *testing.T) {
	env := setupTestEnv(t)

	form := url.Values{}
	form.Set("title", "Bad Type Book")
	form.Set("isbn", "9781400031168")
	form.Set("book_type", "not-a-valid-type") // violates CHECK(book_type IN ...)

	req := httptest.NewRequest("POST", "/books/create", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	r := buildAdminHTMLRouter(t, env, "POST", "/books/create", handlers.HTMLCreateBookHandler(repository.NewBookRepository(env.db)))

	cookie := loginAndGetCookie(t, env)
	req.Header.Set("Cookie", cookie)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	// Before the fix this panicked (nil result) or wrote a second body.
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Failed to create book") {
		t.Fatalf("expected generic create-failure message, got %q", body)
	}
	// Exactly one error fragment — no double write-through.
	if strings.Count(body, "role=\"alert\"") != 1 {
		t.Fatalf("expected exactly one error fragment, got %d in %q", strings.Count(body, "role=\"alert\""), body)
	}
	// Must NOT have fallen through to the success path (HX-Redirect).
	if loc := rec.Header().Get("HX-Redirect"); loc != "" {
		t.Fatalf("unexpected HX-Redirect on failure path: %q", loc)
	}
}

func TestHTMLUpdateBookHandler_NonUniqueConstraintError(t *testing.T) {
	env := setupTestEnv(t)

	res, err := env.db.Exec("INSERT INTO books (isbn, title, book_type) VALUES (?, ?, ?)", "9780061120084", "Good Book", "paperback")
	if err != nil {
		t.Fatalf("seed book: %v", err)
	}
	id, _ := res.LastInsertId()

	form := url.Values{}
	form.Set("title", "Edited Book")
	form.Set("isbn", "9780061120084")
	form.Set("book_type", "also-invalid") // CHECK violation on UPDATE

	req := httptest.NewRequest("POST", "/books/"+strconv.FormatInt(id, 10)+"/update", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	r := buildAdminHTMLRouter(t, env, "POST", "/books/{id}/update", handlers.HTMLUpdateBookHandler(repository.NewBookRepository(env.db)))

	cookie := loginAndGetCookie(t, env)
	req.Header.Set("Cookie", cookie)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Failed to update book") {
		t.Fatalf("expected generic update-failure message, got %q", body)
	}
	if strings.Count(body, "role=\"alert\"") != 1 {
		t.Fatalf("expected exactly one error fragment, got %d in %q", strings.Count(body, "role=\"alert\""), body)
	}
	if loc := rec.Header().Get("HX-Redirect"); loc != "" {
		t.Fatalf("unexpected HX-Redirect on failure path: %q", loc)
	}
}
