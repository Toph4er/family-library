package webtpl

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite" // register the sqlite driver for the test DSN
)

func newSettingsDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	// One connection = one shared in-memory dataset for the whole test.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT)`); err != nil {
		t.Fatal(err)
	}
	return db
}

func putSetting(t *testing.T, db *sql.DB, key, value string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		t.Fatal(err)
	}
	InvalidateSetting(key)
}

// TestSettingString_CachesUntilInvalidated pins E3: the second read is
// served from the micro-cache (DB write invisible), and InvalidateSetting
// makes the new value visible again.
func TestSettingString_CachesUntilInvalidated(t *testing.T) {
	db := newSettingsDB(t)
	ctx := context.Background()

	putSetting(t, db, "active_theme", "theme-a")
	if got := SettingString(ctx, db, "active_theme", "fallback"); got != "theme-a" {
		t.Fatalf("first read = %q, want theme-a", got)
	}

	// Raw write bypassing invalidation: the cached value must persist.
	if _, err := db.Exec(`UPDATE settings SET value = 'theme-b' WHERE key = 'active_theme'`); err != nil {
		t.Fatal(err)
	}
	if got := SettingString(ctx, db, "active_theme", "fallback"); got != "theme-a" {
		t.Fatalf("cached read = %q, want stale theme-a", got)
	}

	InvalidateSetting("active_theme")
	if got := SettingString(ctx, db, "active_theme", "fallback"); got != "theme-b" {
		t.Fatalf("after invalidate = %q, want theme-b", got)
	}
}

// TestSettingString_FallbackAndNegativeCache verifies missing/empty keys
// return the fallback (and negative-cache rather than error-storm).
func TestSettingString_FallbackAndNegativeCache(t *testing.T) {
	db := newSettingsDB(t)
	ctx := context.Background()

	if got := SettingString(ctx, db, "missing_key", "fb"); got != "fb" {
		t.Fatalf("missing key = %q, want fb", got)
	}
	// Second read comes from the negative cache — same fallback.
	if got := SettingString(ctx, db, "missing_key", "fb"); got != "fb" {
		t.Fatalf("negative-cache read = %q, want fb", got)
	}
}

// TestSettingGuestVisibility_Invalidate pins the guest-visibility toggle
// path: repository-style Set + InvalidateSetting makes a toggle immediate.
func TestSettingGuestVisibility_Invalidate(t *testing.T) {
	db := newSettingsDB(t)
	ctx := context.Background()

	putSetting(t, db, "default_guest_visibility", `{"title":true,"isbn":false}`)
	vis := SettingGuestVisibility(ctx, db)
	if vis == nil || !vis["title"] || vis["isbn"] {
		t.Fatalf("initial visibility wrong: %v", vis)
	}

	// Simulate the repository toggle: write + invalidate.
	if _, err := db.Exec(`UPDATE settings SET value = '{"title":true,"isbn":true}' WHERE key = 'default_guest_visibility'`); err != nil {
		t.Fatal(err)
	}
	if v := SettingGuestVisibility(ctx, db); v["isbn"] {
		t.Fatal("isbn should still be hidden from cache before invalidation")
	}
	InvalidateSetting("default_guest_visibility")
	if v := SettingGuestVisibility(ctx, db); !v["isbn"] {
		t.Fatalf("isbn should be visible after invalidation: %v", v)
	}
}
