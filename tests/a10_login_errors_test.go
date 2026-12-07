// Package tests provides integration and unit tests for the library backend.
package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/handlers"
)

// ---------- A10: failed login must be user-visible ----------
//
// validateLoginCSRF previously wrote a 403 JSON error that no client surface
// rendered (HTML fragments at 4xx are not swapped by HTMX, and the login
// page had no inline error rendering for it). Login failures now return the
// JSON shape the app's global toast handler consumes - that is the visible
// path. Assert: CSRF mismatch -> 403 + JSON body with an "error" message.

func TestHTMLLoginHandler_CSRFMismatchVisibleError(t *testing.T) {
	env := setupTestEnv(t)

	// Create a session cookie (valid session, token in session).
	cookie := loginAndGetCookie(t, env)

	form := url.Values{}
	form.Set("username", testUsername)
	form.Set("password", testPassword)
	form.Set("csrf_token", "deadbeef-dead-beef-dead-beefdeadbeef") // wrong token

	req := httptest.NewRequest("POST", "/auth/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", cookie)
	rec := httptest.NewRecorder()

	handlers.HTMLLoginHandler(env.auth).ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rec.Code, rec.Body.String())
	}
	ct := rec.Header().Get("Content-Type")
	if !strings.Contains(ct, "application/json") {
		t.Fatalf("expected JSON error content-type, got %q", ct)
	}
	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("body must be JSON (toast handler consumes it): %v - %q", err, rec.Body.String())
	}
	if payload["error"] == "" {
		t.Fatalf("expected non-empty error message for toast, got %q", rec.Body.String())
	}
}

func TestHTMLLoginHandler_BadCredentialsVisibleError(t *testing.T) {
	env := setupTestEnv(t)

	form := url.Values{}
	form.Set("username", testUsername)
	form.Set("password", "totally-wrong")

	req := httptest.NewRequest("POST", "/auth/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()

	handlers.HTMLLoginHandler(env.auth).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("expected JSON toast payload: %v - %q", err, rec.Body.String())
	}
	if payload["error"] == "" {
		t.Fatalf("expected non-empty error message, got %q", rec.Body.String())
	}
}
