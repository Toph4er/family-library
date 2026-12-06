package db

import (
	"path/filepath"
	"testing"
)

// TestOpen_PoolSize pins A4: the pool must allow more than the old 2-connection
// limit now that WAL applies to every connection.
func TestOpen_PoolSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pool.db")

	database, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer database.Close()

	if got := database.Stats().MaxOpenConnections; got != 8 {
		t.Fatalf("MaxOpenConns = %d, want 8", got)
	}
}
