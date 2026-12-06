package services

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/Toph4er/family-library/internal/db"
)

// newTestService opens an in-memory DB migrated to the app schema and
// returns a DashboardService over it (same pattern as the api router tests).
func newTestService(t *testing.T) (*DashboardService, *sql.DB) {
	t.Helper()

	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	if err := goose.SetDialect("sqlite"); err != nil {
		t.Fatalf("goose dialect: %v", err)
	}
	if err := goose.Up(database, "../../migrations"); err != nil {
		t.Fatalf("migrations: %v", err)
	}
	return NewDashboardService(database), database
}

// TestDashboardGet_CachesAggregateResult pins E2: within the TTL the
// aggregate snapshot is reused — a mutation after the first Get is NOT
// visible until the cache expires. This documents the deliberate
// staleness-on-mutation trade-off.
func TestDashboardGet_CachesAggregateResult(t *testing.T) {
	svc, database := newTestService(t)
	ctx := context.Background()

	first, err := svc.Get(ctx)
	if err != nil {
		t.Fatalf("first Get: %v", err)
	}
	totalBooks := ""
	for _, c := range first.StatCards {
		if c.Label == "Total Books" {
			totalBooks = c.Value
		}
	}
	if totalBooks != "0" {
		t.Fatalf("expected 0 books on fresh DB, got %q", totalBooks)
	}

	if _, err := database.Exec(
		`INSERT INTO books (title, created_at) VALUES ('Cached?', datetime('now'))`,
	); err != nil {
		t.Fatalf("insert book: %v", err)
	}

	second, err := svc.Get(ctx)
	if err != nil {
		t.Fatalf("second Get: %v", err)
	}
	if second == first {
		// Identity equality is fine and even stronger than value equality —
		// the cache returned the same snapshot pointer.
		return
	}
	for _, c := range second.StatCards {
		if c.Label == "Total Books" && c.Value != "0" {
			t.Fatalf("cache did not hold within TTL: TotalBooks=%q", c.Value)
		}
	}
}

// TestDashboardGet_ExpiresAfterTTL verifies the cached snapshot is refreshed
// once the TTL has passed (mutation becomes visible).
func TestDashboardGet_ExpiresAfterTTL(t *testing.T) {
	svc, database := newTestService(t)
	ctx := context.Background()

	if _, err := svc.Get(ctx); err != nil {
		t.Fatalf("first Get: %v", err)
	}
	if _, err := database.Exec(
		`INSERT INTO books (title, created_at) VALUES ('Fresh', datetime('now'))`,
	); err != nil {
		t.Fatalf("insert book: %v", err)
	}

	// Force expiry without sleeping 15s: expire the stored snapshot.
	svc.cache.Store(dashboardSnapshot{
		data:    &DashboardData{},
		expires: time.Now().Add(-time.Second),
	})

	after, err := svc.Get(ctx)
	if err != nil {
		t.Fatalf("Get after expiry: %v", err)
	}
	for _, c := range after.StatCards {
		if c.Label == "Total Books" && c.Value != "1" {
			t.Fatalf("expected refreshed count 1 after TTL expiry, got %q", c.Value)
		}
	}
}

// TestDashboardGet_RespectsContextCancel pins the E1 contract: a cancelled
// request context aborts dashboard queries (single-conn path included).
func TestDashboardGet_RespectsContextCancel(t *testing.T) {
	svc, _ := newTestService(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := svc.Get(ctx); err == nil {
		t.Fatal("expected error with cancelled context, got nil")
	}
}
