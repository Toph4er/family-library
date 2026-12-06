package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestRouter_RateChildRequiresCSRF pins A7: POST /api/v1/books/rate-child
// must sit inside the CSRF sub-mux like its sibling mutating routes. An
// anonymous tokenless POST must fail with the CSRF error - before the fix it
// reached RequireAdmin first and returned the "Admin access required" body.
func TestRouter_RateChildRequiresCSRF(t *testing.T) {
	router := newTestRouter(t)

	req := httptest.NewRequest("POST", "/api/v1/books/rate-child", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /api/v1/books/rate-child without CSRF: expected 403, got %d", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "CSRF") {
		t.Fatalf("POST rate-child: expected CSRF error body (route must be inside the CSRF sub-mux), got %q", body)
	}
}
