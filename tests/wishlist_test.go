package tests

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/handlers"
	"github.com/Toph4er/family-library/internal/repository"
)

func TestDeleteWishlistItemHandler_Success(t *testing.T) {
	env := setupTestEnv(t)

	// Insert a wishlist item
	result, err := env.db.Exec("INSERT INTO wishlist (title, priority) VALUES (?, ?)", "To Delete", 5)
	if err != nil {
		t.Fatalf("failed to insert wishlist item: %v", err)
	}
	id, _ := result.LastInsertId()

	handler := handlers.DeleteWishlistItemHandler(repository.NewWishlistRepository(env.db))
	req := httptest.NewRequest("DELETE", "/wishlist/1", nil)
	req = setURLParam(req, "id", fmt.Sprintf("%d", id))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// D8: delete now returns 200 with an empty body (HTMX delete-swap
	// convention: hx-swap="outerHTML" removes the row element).
	if body := rec.Body.String(); body != "" {
		t.Fatalf("expected empty body for row-removal delete, got %q", body)
	}

	// Verify the item is actually deleted
	var count int
	err = env.db.QueryRow("SELECT COUNT(*) FROM wishlist WHERE title = ?", "To Delete").Scan(&count)
	if err != nil {
		t.Fatalf("failed to query: %v", err)
	}
	if count != 0 {
		t.Fatal("expected wishlist item to be deleted")
	}
}

func TestDeleteWishlistItemHandler_NotFound(t *testing.T) {
	env := setupTestEnv(t)

	handler := handlers.DeleteWishlistItemHandler(repository.NewWishlistRepository(env.db))
	req := httptest.NewRequest("DELETE", "/wishlist/999", nil)
	req = setURLParam(req, "id", "999")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestDeleteWishlistItemHandler_InvalidID(t *testing.T) {
	env := setupTestEnv(t)

	handler := handlers.DeleteWishlistItemHandler(repository.NewWishlistRepository(env.db))
	req := httptest.NewRequest("DELETE", "/wishlist/abc", nil)
	req = setURLParam(req, "id", "abc")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestFulfillWishlistItemHandler_Success(t *testing.T) {
	env := setupTestEnv(t)

	// Insert a wishlist item
	result, err := env.db.Exec("INSERT INTO wishlist (title, priority) VALUES (?, ?)", "To Fulfill", 5)
	if err != nil {
		t.Fatalf("failed to insert wishlist item: %v", err)
	}
	id, _ := result.LastInsertId()

	handler := handlers.FulfillWishlistItemHandler(repository.NewWishlistRepository(env.db), newTemplates(t)["wishlist"])
	req := httptest.NewRequest("POST", "/wishlist/1/fulfill", nil)
	req = setURLParam(req, "id", fmt.Sprintf("%d", id))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s: %s", rec.Code, rec.Body.String(), rec.Body.String())
	}

	// D8: fulfill returns the re-rendered row fragment (partials/wishlist-item)
	// with the Fulfilled state, for hx-swap="outerHTML" row replacement.
	body := rec.Body.String()
	if !strings.Contains(body, `id="wishlist-item-`) {
		t.Fatalf("expected a wishlist-item row fragment, got: %s", body)
	}
	if !strings.Contains(body, "Fulfilled") {
		t.Fatalf("expected Fulfilled state in fragment, got: %s", body)
	}

	// And the database row is actually fulfilled with a timestamp
	var fulfilled bool
	var fulfilledAt sql.NullString
	if err := env.db.QueryRow("SELECT fulfilled, fulfilled_at FROM wishlist WHERE id = ?", id).Scan(&fulfilled, &fulfilledAt); err != nil {
		t.Fatalf("failed to query: %v", err)
	}
	if !fulfilled {
		t.Fatal("expected fulfilled=true in DB")
	}
	if !fulfilledAt.Valid {
		t.Fatal("expected fulfilled_at to be set in DB")
	}
}

func TestFulfillWishlistItemHandler_NotFound(t *testing.T) {
	env := setupTestEnv(t)

	handler := handlers.FulfillWishlistItemHandler(repository.NewWishlistRepository(env.db), newTemplates(t)["wishlist"])
	req := httptest.NewRequest("POST", "/wishlist/999/fulfill", nil)
	req = setURLParam(req, "id", "999")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestFulfillWishlistItemHandler_InvalidID(t *testing.T) {
	env := setupTestEnv(t)

	handler := handlers.FulfillWishlistItemHandler(repository.NewWishlistRepository(env.db), newTemplates(t)["wishlist"])
	req := httptest.NewRequest("POST", "/wishlist/abc/fulfill", nil)
	req = setURLParam(req, "id", "abc")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d: %s", rec.Code, rec.Body.String())
	}
}
