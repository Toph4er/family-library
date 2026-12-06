package auth

import (
	"database/sql"
	"testing"
)

// TestNew_SecureFlagGatedByEnv pins A10: the session cookie must carry
// Secure only outside development. Dev deployments on plain HTTP must get
// Secure=false, or browsers drop the cookie and login CSRF silently fails.
// ENV=development is the same gate the app uses elsewhere (compose.local.yaml
// sets ENV=development by default; production is ENV unset/production).
func TestNew_SecureFlagGatedByEnv(t *testing.T) {
	var dbNil *sql.DB // New only stores the handle; no queries run here
	secret := []byte("test-session-secret-that-is-32-bytes!!")

	t.Setenv("ENV", "development")
	if a := New(dbNil, secret); a.Store().Options.Secure {
		t.Error("ENV=development: Secure must be false so cookies work over plain HTTP")
	}

	t.Setenv("ENV", "production")
	if a := New(dbNil, secret); !a.Store().Options.Secure {
		t.Error("ENV=production: Secure must be true (HTTPS-only cookies)")
	}

	t.Setenv("ENV", "")
	if a := New(dbNil, secret); !a.Store().Options.Secure {
		t.Error("ENV unset: Secure must default to true (fail-closed)")
	}
}
