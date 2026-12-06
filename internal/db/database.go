// Package db provides database initialization and connection management.
package db

import (
	"github.com/jmoiron/sqlx"

	_ "modernc.org/sqlite"
)

// Open opens a SQLite connection pool at the given path.
//
// WAL mode, foreign-key enforcement, and the busy timeout are per-connection
// PRAGMAs, so they are set through the modernc driver's `_pragma` DSN
// parameters — every connection the pool opens applies them at connect time.
// (Issuing them as one-off Exec statements would only ever configure the
// single connection that happened to execute them.)
//
// The returned *sqlx.DB wraps *sql.DB and adds struct-mapping support.
func Open(path string) (*sqlx.DB, error) {
	dsn := path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)"

	database, err := sqlx.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}

	// Verify the connection is alive.
	if err := database.Ping(); err != nil {
		database.Close() // #nosec G104 — cleanup on error path, primary error is returned
		return nil, err
	}

	// Configure connection pool. SQLite is a file-based database that uses
	// file-level locking for concurrency; WAL mode allows concurrent readers
	// alongside one writer, and writes that hit a held lock wait on the
	// DSN's busy_timeout (10s) instead of failing. 8 open connections give
	// concurrent page renders room without serializing behind a 2-conn pool.
	database.SetMaxOpenConns(8)
	database.SetMaxIdleConns(8)

	return database, nil
}
