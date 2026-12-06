package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// TestOpen_DSNPragmasPerConnection pins A3: foreign_keys, busy_timeout, and
// journal_mode(WAL) must be applied by the DSN to EVERY connection the pool
// opens — not just the one that happened to execute one-off PRAGMA statements.
// The test drives the pool to open a second distinct connection and asserts
// the PRAGMAs on both.
func TestOpen_DSNPragmasPerConnection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")

	database, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()

	ctx := context.Background()

	// Grab two distinct connections: pin the first, force a second open.
	c1, err := database.Conn(ctx)
	if err != nil {
		t.Fatalf("conn 1: %v", err)
	}
	defer c1.Close()

	c2, err := database.Conn(ctx)
	if err != nil {
		t.Fatalf("conn 2: %v", err)
	}
	defer c2.Close()

	for i, c := range []*sql.Conn{c1, c2} {
		var fk, busy int
		var jm string
		if err := c.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
			t.Fatalf("conn %d foreign_keys: %v", i+1, err)
		}
		if err := c.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil {
			t.Fatalf("conn %d busy_timeout: %v", i+1, err)
		}
		if err := c.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&jm); err != nil {
			t.Fatalf("conn %d journal_mode: %v", i+1, err)
		}
		if fk != 1 {
			t.Errorf("conn %d: foreign_keys = %d, want 1", i+1, fk)
		}
		if busy != 10000 {
			t.Errorf("conn %d: busy_timeout = %d, want 10000", i+1, busy)
		}
		if jm != "wal" {
			t.Errorf("conn %d: journal_mode = %q, want wal", i+1, jm)
		}
	}
}
