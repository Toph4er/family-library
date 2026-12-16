// Package tests provides integration and unit tests for the library backend.
package tests

import (
	"context"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/repository"
)

// TestUpdateGuestVisibility_PropagatesReadError pins the fix where
// UpdateGuestVisibility swallowed the error from its initial
// GuestVisibility read and merged into an empty map instead, silently
// dropping every other field's setting on write. A read failure (settings
// table dropped) must surface as an error and leave the blob untouched.
func TestUpdateGuestVisibility_PropagatesReadError(t *testing.T) {
	env := setupTestEnv(t)
	repo := repository.NewSettingsRepository(env.db)

	// Existing blob with two fields already configured.
	const existing = `{"title":true,"isbn":false}`
	if err := repo.Set(context.Background(), "default_guest_visibility", existing); err != nil {
		t.Fatalf("seed blob: %v", err)
	}

	// Force a non-ErrNoRows read failure.
	if _, err := env.db.Exec(`DROP TABLE settings`); err != nil {
		t.Fatalf("drop settings table: %v", err)
	}

	err := repo.UpdateGuestVisibility(context.Background(), "notes", true)
	if err == nil {
		t.Fatal("expected an error when the settings read fails, got nil")
	}
	if !strings.Contains(err.Error(), "read guest visibility") {
		t.Errorf("expected the read failure to be wrapped, got %q", err.Error())
	}
	// Blob untouched: the table is gone, so a write would have failed too —
	// the error path must never reach it.
}
