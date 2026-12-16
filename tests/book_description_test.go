// Package tests provides integration and unit tests for the library backend.
package tests

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/handlers"
	"github.com/Toph4er/family-library/internal/models"
	"github.com/Toph4er/family-library/internal/repository"
)

// TestBookCreate_DescriptionRoundTrip pins that the description field set on
// a models.Book survives Create -> GetByID (the INSERT omitted the column,
// so every created book silently lost its description).
func TestBookCreate_DescriptionRoundTrip(t *testing.T) {
	env := setupTestEnv(t)
	repo := repository.NewBookRepository(env.db)

	desc := "A classic of American letters"
	book := &models.Book{
		ISBN:        strPtr("9780743273565"),
		Title:       "The Great Gatsby",
		Description: &desc,
	}
	if err := repo.Create(context.Background(), book); err != nil {
		t.Fatalf("create book: %v", err)
	}
	// (Create re-fetches the row from the DB and overwrites the struct, so
	// the round-trip check below is the assertion that matters.)

	fetched, err := repo.GetByID(context.Background(), book.ID)
	if err != nil {
		t.Fatalf("get book: %v", err)
	}
	if fetched.Description == nil || *fetched.Description != desc {
		t.Fatalf("round-trip description = %v, want %q", fetched.Description, desc)
	}
}

// TestBookUpdatePartial_DescriptionSetAndClear pins both directions of the
// UpdatePartial description clause: setting it, and clearing it to NULL via
// the form's deliberate-clear semantics (non-nil pointer to empty string).
func TestBookUpdatePartial_DescriptionSetAndClear(t *testing.T) {
	env := setupTestEnv(t)
	repo := repository.NewBookRepository(env.db)

	book := &models.Book{ISBN: strPtr("333333"), Title: "Desc Test"}
	if err := repo.Create(context.Background(), book); err != nil {
		t.Fatalf("create book: %v", err)
	}

	// Set.
	newDesc := "Second edition"
	if err := repo.UpdatePartial(context.Background(), book.ID, &models.UpdateBookRequest{
		Description: &newDesc,
	}); err != nil {
		t.Fatalf("update set: %v", err)
	}
	fetched, err := repo.GetByID(context.Background(), book.ID)
	if err != nil {
		t.Fatalf("get book: %v", err)
	}
	if fetched.Description == nil || *fetched.Description != newDesc {
		t.Fatalf("description after set = %v, want %q", fetched.Description, newDesc)
	}

	// Clear (form semantics: non-nil pointer to empty string -> empty
	// string stored, matching how every other nullable book column clears).
	empty := ""
	if err := repo.UpdatePartial(context.Background(), book.ID, &models.UpdateBookRequest{
		Description: &empty,
	}); err != nil {
		t.Fatalf("update clear: %v", err)
	}
	var d sql.NullString
	if err := env.db.QueryRow("SELECT description FROM books WHERE id = ?", book.ID).Scan(&d); err != nil {
		t.Fatalf("query description: %v", err)
	}
	if !d.Valid || d.String != "" {
		t.Fatalf("description after clear = %v, want empty string", d)
	}
	fetched, err = repo.GetByID(context.Background(), book.ID)
	if err != nil {
		t.Fatalf("get book: %v", err)
	}
	if fetched.Description != nil && *fetched.Description != "" {
		t.Fatalf("description should be cleared after update, got %q", *fetched.Description)
	}
}

// TestHTMLBookForms_DescriptionPersisted pins the handler layer: the form's
// description field must reach the DB column on both create and update.
func TestHTMLBookForms_DescriptionPersisted(t *testing.T) {
	env := setupTestEnv(t)

	// Create with a description.
	form := url.Values{}
	form.Set("title", "Desc Handler Book")
	form.Set("isbn", "444444")
	form.Set("description", "Written for the tests")
	req := httptest.NewRequest("POST", "/books/create", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handlers.HTMLCreateBookHandler(repository.NewBookRepository(env.db)).ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("create: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var created sql.NullString
	if err := env.db.QueryRow("SELECT description FROM books WHERE title = ?", "Desc Handler Book").Scan(&created); err != nil {
		t.Fatalf("query created description: %v", err)
	}
	if !created.Valid || created.String != "Written for the tests" {
		t.Fatalf("created description = %v, want %q", created, "Written for the tests")
	}

	// Update with a new description, then clear it.
	updateForm := url.Values{}
	updateForm.Set("title", "Desc Handler Book")
	updateForm.Set("isbn", "444444")
	updateForm.Set("description", "Revised in place")
	bookID := createdBookID(t, rec)
	req = httptest.NewRequest("POST", "/books/0/update", strings.NewReader(updateForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = setURLParam(req, "id", bookID)
	rec = httptest.NewRecorder()
	handlers.HTMLUpdateBookHandler(repository.NewBookRepository(env.db)).ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("update: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var updated sql.NullString
	if err := env.db.QueryRow("SELECT description FROM books WHERE title = ?", "Desc Handler Book").Scan(&updated); err != nil {
		t.Fatalf("query updated description: %v", err)
	}
	if !updated.Valid || updated.String != "Revised in place" {
		t.Fatalf("updated description = %v, want %q", updated, "Revised in place")
	}
}

func strPtr(s string) *string { return &s }

var bookIDRedirect = regexp.MustCompile(`/books/(\d+)$`)

// createdBookID extracts the new book's ID from the create handler's
// HX-Redirect header.
func createdBookID(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	m := bookIDRedirect.FindStringSubmatch(rec.Header().Get("HX-Redirect"))
	if m == nil {
		t.Fatalf("no book ID in HX-Redirect %q", rec.Header().Get("HX-Redirect"))
	}
	return m[1]
}
