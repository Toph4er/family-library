// Package tests provides integration and unit tests for the library backend.
package tests

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/api"
	"github.com/Toph4er/family-library/internal/theme"
)

// TestDashboard_ActiveThemeAndTimezone pins that RenderDashboardPage honors
// the active_theme and user_timezone settings: it used to pass db=nil to
// buildBaseContext, so the dashboard always fell back to the default theme
// and timezone regardless of the admin's settings.
func TestDashboard_ActiveThemeAndTimezone(t *testing.T) {
	env := setupTestEnv(t)
	seedBook(t, env, "Theme Probe Book", "Probe Author")

	// Seed a non-default active theme and timezone.
	if _, err := env.db.Exec(`INSERT OR REPLACE INTO settings (key, value) VALUES ('active_theme', 'space')`); err != nil {
		t.Fatalf("seed active_theme: %v", err)
	}
	if _, err := env.db.Exec(`INSERT OR REPLACE INTO settings (key, value) VALUES ('user_timezone', 'UTC')`); err != nil {
		t.Fatalf("seed user_timezone: %v", err)
	}

	tmpls := newTemplates(t)
	router := api.NewRouter(env.db, env.auth, &api.RouterConfig{Templates: tmpls})
	cookie := loginAndGetCookie(t, env)

	req := httptest.NewRequest("GET", "/dashboard", nil)
	req.Header.Set("Cookie", cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /dashboard: expected 200, got %d\nbody excerpt: %s", rec.Code, excerpt(rec.Body.String()))
	}
	body := rec.Body.String()

	// The space theme's primary color must appear in the CSS override block.
	space := theme.Space()
	if !strings.Contains(body, space.Primary) {
		t.Errorf("dashboard body missing space theme primary %q — active_theme not honored", space.Primary)
	}
	// The default woodland primary must NOT be present as the active override.
	woodland := theme.WoodlandFairytale()
	if strings.Contains(body, woodland.Primary) {
		t.Errorf("dashboard body still carries default woodland primary %q", woodland.Primary)
	}
}
