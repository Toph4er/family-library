// Package tests provides integration and unit tests for the library backend.
package tests

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/handlers"
	"github.com/Toph4er/family-library/internal/repository"
)

// TestHTMLUpdateFamilyMemberHandler_NotFound pins the update handler's 404
// mapping: the repository returns raw sql.ErrNoRows for a missing member,
// and the handler used to collapse every error into a 500. The Delete
// sibling already mapped ErrNoRows to 404.
func TestHTMLUpdateFamilyMemberHandler_NotFound(t *testing.T) {
	env := setupTestEnv(t)
	repo := repository.NewFamilyMemberRepository(env.db)
	handler := handlers.HTMLUpdateFamilyMemberHandler(repo)

	form := url.Values{}
	form.Set("name", "Ghost")
	form.Set("relation", "Uncle")
	req := httptest.NewRequest("PUT", "/settings/family-members/99999", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = setURLParam(req, "id", "99999")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for a nonexistent member, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Family member not found") {
		t.Errorf("expected 'Family member not found' message, got %q", excerpt(rec.Body.String()))
	}
}
