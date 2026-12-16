package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Toph4er/family-library/internal/db"
)

// TestCachedFetchFromOpenLibrary_HitsCache verifies that a cached entry is
// returned without calling the OL API.
func TestCachedFetchFromOpenLibrary_HitsCache(t *testing.T) {
	// Use an in-memory DB.
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("failed to open test database: %v", err)
	}
	defer database.Close()

	// Create the isbn_cache table.
	_, err = database.Exec(`
		CREATE TABLE IF NOT EXISTS isbn_cache (
			isbn TEXT PRIMARY KEY,
			data TEXT NOT NULL,
			fetched_at TEXT NOT NULL
		)
	`)
	if err != nil {
		t.Fatalf("failed to create cache table: %v", err)
	}

	testISBN := "9780061120084"
	cacheData := map[string]interface{}{
		"title":        "To Kill a Mockingbird",
		"authors":      `["Harper Lee"]`,
		"publisher":    "HarperCollins",
		"cover_source": "open_library",
	}
	dataJSON, _ := json.Marshal(cacheData)

	_, err = database.Exec(
		`INSERT INTO isbn_cache (isbn, data, fetched_at) VALUES (?, ?, ?)`,
		testISBN, string(dataJSON), time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		t.Fatalf("failed to seed cache: %v", err)
	}

	// Fetch without force — should hit the cache.
	book, coverSource, err := cachedFetchFromOpenLibrary(context.Background(), database, testISBN, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if book == nil {
		t.Fatal("expected a book from cache, got nil")
	}
	if book.Title != "To Kill a Mockingbird" {
		t.Errorf("expected title 'To Kill a Mockingbird', got %q", book.Title)
	}
	if coverSource != "open_library" {
		t.Errorf("expected cover_source 'open_library', got %q", coverSource)
	}
}

// TestCachedFetchFromOpenLibrary_ForceBypassesCache verifies that force=true
// skips the cache. (We can't easily verify it hits the real OL API, but we
// can verify it doesn't return the cached data when the cache is stale.)
func TestCachedFetchFromOpenLibrary_StaleCache(t *testing.T) {
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("failed to open test database: %v", err)
	}
	defer database.Close()

	_, err = database.Exec(`
		CREATE TABLE IF NOT EXISTS isbn_cache (
			isbn TEXT PRIMARY KEY,
			data TEXT NOT NULL,
			fetched_at TEXT NOT NULL
		)
	`)
	if err != nil {
		t.Fatalf("failed to create cache table: %v", err)
	}

	testISBN := "9780061120084"
	cacheData := map[string]interface{}{
		"title":        "Stale Book",
		"cover_source": "open_library",
	}
	dataJSON, _ := json.Marshal(cacheData)

	// Insert a cache entry that is 48 hours old (beyond the 24h TTL).
	staleTime := time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339)
	_, err = database.Exec(
		`INSERT INTO isbn_cache (isbn, data, fetched_at) VALUES (?, ?, ?)`,
		testISBN, string(dataJSON), staleTime,
	)
	if err != nil {
		t.Fatalf("failed to seed cache: %v", err)
	}

	// A stale cache entry should be bypassed. Since we can't hit the real
	// OL API in tests, we expect an error (the API call will fail).
	// The important thing is that it doesn't return the stale cached data.
	book, _, err := cachedFetchFromOpenLibrary(context.Background(), database, testISBN, false)
	if err == nil && book != nil && book.Title == "Stale Book" {
		t.Fatal("stale cache entry should not have been returned")
	}
	// Either we got an error (API unavailable) or we got fresh data.
	// In a test environment without network, we expect an error.
	if err == nil {
		// If we somehow got a response, it should NOT be the stale data.
		if book != nil && book.Title == "Stale Book" {
			t.Fatal("stale cache entry was returned despite being expired")
		}
	}
}

// TestCachedFetchFromOpenLibrary_FreshCache returns cached data.
func TestCachedFetchFromOpenLibrary_FreshCache(t *testing.T) {
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("failed to open test database: %v", err)
	}
	defer database.Close()

	_, err = database.Exec(`
		CREATE TABLE IF NOT EXISTS isbn_cache (
			isbn TEXT PRIMARY KEY,
			data TEXT NOT NULL,
			fetched_at TEXT NOT NULL
		)
	`)
	if err != nil {
		t.Fatalf("failed to create cache table: %v", err)
	}

	testISBN := "9780743273565"
	cacheData := map[string]interface{}{
		"title":        "The Great Gatsby",
		"authors":      `["F. Scott Fitzgerald"]`,
		"cover_source": "open_library",
	}
	dataJSON, _ := json.Marshal(cacheData)

	// Insert a fresh cache entry.
	_, err = database.Exec(
		`INSERT INTO isbn_cache (isbn, data, fetched_at) VALUES (?, ?, ?)`,
		testISBN, string(dataJSON), time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		t.Fatalf("failed to seed cache: %v", err)
	}

	book, _, err := cachedFetchFromOpenLibrary(context.Background(), database, testISBN, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if book == nil {
		t.Fatal("expected a book from cache, got nil")
	}
	if book.Title != "The Great Gatsby" {
		t.Errorf("expected title 'The Great Gatsby', got %q", book.Title)
	}
}

// TestCachedFetchFromOpenLibrary_MissWithNoNetwork verifies that a cache miss
// when the API is unreachable returns an error (not a nil book silently).
// The API is simulated with an httptest server that always fails the
// connection, so the test never touches the real openlibrary.org.
func TestCachedFetchFromOpenLibrary_MissWithNoNetwork(t *testing.T) {
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("failed to open test database: %v", err)
	}
	defer database.Close()

	_, err = database.Exec(`
		CREATE TABLE IF NOT EXISTS isbn_cache (
			isbn TEXT PRIMARY KEY,
			data TEXT NOT NULL,
			fetched_at TEXT NOT NULL
		)
	`)
	if err != nil {
		t.Fatalf("failed to create cache table: %v", err)
	}

	// Point olConfig at a server whose handler closes connections abruptly.
	origBaseURL := olConfig.BaseURL
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Hijack and close without a response — simulates an unreachable API.
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	defer server.Close()
	olConfig.BaseURL = server.URL
	defer func() { olConfig.BaseURL = origBaseURL }()

	// Non-existent ISBN — no cache entry, and the fetch fails.
	book, _, err := cachedFetchFromOpenLibrary(context.Background(), database, "0000000000000", false)
	if err == nil {
		t.Fatalf("expected an error when the OL API is unreachable, got book=%v", book)
	}
	if book != nil {
		t.Fatalf("expected nil book on a failed fetch, got %+v", book)
	}
}

// Suppress unused import warning for sql.
var _ = sql.Open
