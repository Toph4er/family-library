package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestRouter_LogoutRejectsGET pins A6: logout is state-changing and must not
// be reachable via GET (link-prefetchers / crawlers / image tags could
// trigger it). The route is now POST + CSRF, so GET 405s via chi routing.
func TestRouter_LogoutRejectsGET(t *testing.T) {
	router := newTestRouter(t)

	req := httptest.NewRequest("GET", "/logout", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /logout: expected 405, got %d — logout must be POST-only", rec.Code)
	}
}

// TestRouter_LogoutPOSTRequiresCSRF pins A6's CSRF coverage: POST /logout
// without a token must fail CSRF validation (403) before the handler runs.
func TestRouter_LogoutPOSTRequiresCSRF(t *testing.T) {
	router := newTestRouter(t)

	req := httptest.NewRequest("POST", "/logout", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /logout without CSRF: expected 403, got %d", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "CSRF") {
		t.Fatalf("POST /logout without CSRF: expected CSRF error body, got %q", body)
	}
}
