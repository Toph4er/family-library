// Package tests provides integration and unit tests for the library backend.
package tests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Toph4er/family-library/internal/auth"
	"github.com/Toph4er/family-library/internal/handlers"
	"github.com/Toph4er/family-library/internal/repository"
)

// --- B4: role allowlist on the user write paths ---------------------------
//
// users.role has a schema CHECK constraint (currently: only 'admin'). The
// handlers must reject any non-blank role outside that allowlist with 400
// BEFORE reaching SQL — the previous behavior forwarded the form value and
// surfaced a raw constraint error (500). Blank role means "keep current" on
// update and is handled by the create path's hardcoded 'admin'.

// userRoleRouter builds the admin-guarded user routes the same way
// html_handlers_test.go wires them elsewhere.
func userRoleRouter(t *testing.T, env *testEnv) chi.Router {
	t.Helper()
	r := chi.NewRouter()
	users := repository.NewUserRepository(env.db)
	r.Handle("/settings/users", env.auth.RequireAdminHTML(handlers.HTMLCreateUserHandler(users)))
	r.Handle("/settings/users/{id}", env.auth.RequireAdminHTML(handlers.HTMLUpdateUserHandler(users)))
	return r
}

func TestCreateUserHandler_InvalidRoleRejected(t *testing.T) {
	env := setupTestEnv(t)
	r := userRoleRouter(t, env)

	for i, role := range []string{"superuser", "ADMIN", "admin ", "patron", "reader"} {
		// Each successful create calls BumpAllTokenVersions, which logs the
		// acting admin out — get a fresh session per iteration.
		cookie := loginAndGetCookie(t, env)
		form := url.Values{}
		form.Set("username", fmt.Sprintf("roleprobe%d", i)) // unique, never 'admin'
		form.Set("password", "somepassword")
		form.Set("role", role)

		req := httptest.NewRequest("POST", "/settings/users", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Cookie", cookie)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		// The create handler hardcodes 'admin' and ignores the form role, so
		// creation still succeeds — pin that no non-allowlisted role was
		// persisted either way.
		if rec.Code != http.StatusOK && rec.Code != http.StatusBadRequest {
			t.Fatalf("role %q: unexpected status %d: %s", role, rec.Code, rec.Body.String())
		}
		var stored string
		if err := env.db.QueryRow("SELECT role FROM users WHERE username = ?",
			form.Get("username")).Scan(&stored); err != nil {
			if rec.Code == http.StatusOK {
				t.Fatalf("role %q: create returned 200 but user missing: %v", role, err)
			}
			continue // rejected with 400 and not created — also fine
		}
		if stored != "admin" {
			t.Errorf("role %q: stored role = %q, want 'admin'", role, stored)
		}
	}
}

func TestUpdateUserHandler_InvalidRoleRejected(t *testing.T) {
	env := setupTestEnv(t)
	r := userRoleRouter(t, env)
	cookie := loginAndGetCookie(t, env)

	// Dedicated user so the seeded admin session stays intact.
	hash, err := auth.HashPassword("pw-before")
	if err != nil {
		t.Fatal(err)
	}
	res, err := env.db.Exec(
		"INSERT INTO users (username, password_hash, role, display_name) VALUES (?, ?, 'admin', ?)",
		"roleupdate", hash, "Role Update")
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()

	for _, role := range []string{"superuser", "ADMIN", "admin ", "patron", ""} {
		form := url.Values{}
		form.Set("role", role)
		form.Set("display_name", "Changed Name")

		req := httptest.NewRequest("PUT", fmt.Sprintf("/settings/users/%d", id), strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Cookie", cookie)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if role == "" {
			// Blank = keep current role — display_name update must go through.
			if rec.Code != http.StatusOK {
				t.Fatalf("blank role: expected 200, got %d: %s", rec.Code, rec.Body.String())
			}
			continue
		}
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("role %q: expected 400, got %d: %s", role, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "Invalid role") {
			t.Errorf("role %q: expected 'Invalid role' message, got %s", role, rec.Body.String())
		}

		// The rejection must be atomic: the same request carried a display_name
		// change — nothing may have been written.
		var storedRole, storedName string
		if err := env.db.QueryRow("SELECT role, display_name FROM users WHERE id = ?", id).
			Scan(&storedRole, &storedName); err != nil {
			t.Fatal(err)
		}
		if storedRole != "admin" {
			t.Errorf("role %q: stored role = %q, want 'admin'", role, storedRole)
		}
		if storedName != "Role Update" {
			t.Errorf("role %q: rejected request leaked display_name change: %q", role, storedName)
		}
	}

	// Sanity: the allowlisted value still updates.
	form := url.Values{}
	form.Set("role", "admin")
	req := httptest.NewRequest("PUT", fmt.Sprintf("/settings/users/%d", id), strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", cookie)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("role admin: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}
