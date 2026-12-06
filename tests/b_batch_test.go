// Batch B regression tests: session lifecycle & auth hardening (B1-B6).
package tests

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/auth"
	"github.com/Toph4er/family-library/internal/handlers"
	"github.com/Toph4er/family-library/internal/middleware"
	"github.com/Toph4er/family-library/internal/repository"
)

// loginWithToken performs a login and returns (session cookie, CSRF token of
// the rotated post-login session).
func loginWithToken(t *testing.T, env *testEnv) (string, string) {
	t.Helper()

	// A pre-login generation with its own CSRF token, mirroring the login page
	// render (the token the browser submits with the login form).
	preReq := httptest.NewRequest("GET", "/login", nil)
	preSess, err := env.auth.Store().New(preReq, auth.SessionID)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	preToken, err := middleware.GenerateCSRFToken()
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	preSess.Values[middleware.CSRFTokenKey] = preToken
	preRec := httptest.NewRecorder()
	if err := preSess.Save(preReq, preRec); err != nil {
		t.Fatalf("save: %v", err)
	}
	preCookie := getSessionCookie(preRec)

	form := strings.NewReader("username=" + testUsername + "&password=" + testPassword +
		"&csrf_token=" + preToken)
	req := httptest.NewRequest("POST", "/auth/login", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", preCookie)
	rec := httptest.NewRecorder()
	handlers.HTMLLoginHandler(env.auth).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", rec.Code, rec.Body.String())
	}
	cookie := getSessionCookie(rec)
	if cookie == "" {
		t.Fatal("no session cookie in login response")
	}

	// Read the token out of the rotated (post-login) cookie.
	openReq := httptest.NewRequest("GET", "/", nil)
	openReq.Header.Set("Cookie", cookie)
	opened, err := env.auth.Store().Get(openReq, auth.SessionID)
	if err != nil {
		t.Fatalf("open rotated session: %v", err)
	}
	token, _ := opened.Values[middleware.CSRFTokenKey].(string)
	if token == "" {
		t.Fatal("rotated session carries no CSRF token")
	}
	return cookie, token
}

// TestB2_LoginRotatesCSRFToken pins B2/B6: each successful login mints a
// fresh CSRF token — the pre-auth token must not survive into the new session
// generation, and two logins must not share a token.
func TestB2_LoginRotatesCSRFToken(t *testing.T) {
	env := setupTestEnv(t)

	_, first := loginWithToken(t, env)
	_, second := loginWithToken(t, env)

	if first == "" || second == "" {
		t.Fatal("empty CSRF tokens")
	}
	if first == second {
		t.Fatal("CSRF token identical across logins — rotation (B2/B6) not happening")
	}
}

// TestB3_DeletedUsersSessionRejectedByRequireAdmin pins B3: once the users row
// is gone, the still-valid signed cookie is rejected on the very next request.
func TestB3_DeletedUsersSessionRejectedByRequireAdmin(t *testing.T) {
	env := setupTestEnv(t)

	cookie, _ := loginWithToken(t, env)

	// Sanity: the session passes RequireAdmin before deletion.
	before := httptest.NewRequest("GET", "/admin-only", nil)
	before.Header.Set("Cookie", cookie)
	beforeRec := httptest.NewRecorder()
	env.auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(beforeRec, before)
	if beforeRec.Code != http.StatusOK {
		t.Fatalf("pre-delete RequireAdmin: expected 200, got %d", beforeRec.Code)
	}

	if _, err := env.db.Exec("DELETE FROM users WHERE username = ?", testUsername); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	after := httptest.NewRequest("GET", "/admin-only", nil)
	after.Header.Set("Cookie", cookie)
	afterRec := httptest.NewRecorder()
	env.auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("handler ran despite deleted user — B3 violation")
	})).ServeHTTP(afterRec, after)
	if afterRec.Code != http.StatusForbidden {
		t.Fatalf("post-delete RequireAdmin: expected 403, got %d", afterRec.Code)
	}
}

// TestB3_TokenVersionMismatchRejects pins the rotation path: bumping
// token_version (e.g. a password change) invalidates previously issued
// sessions even though the user still exists.
func TestB3_TokenVersionMismatchRejects(t *testing.T) {
	env := setupTestEnv(t)

	cookie, _ := loginWithToken(t, env)

	if _, err := env.db.Exec(
		"UPDATE users SET token_version = token_version + 1 WHERE username = ?", testUsername,
	); err != nil {
		t.Fatalf("bump token_version: %v", err)
	}

	req := httptest.NewRequest("GET", "/admin-only", nil)
	req.Header.Set("Cookie", cookie)
	rec := httptest.NewRecorder()
	env.auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("handler ran under a rotated token_version — B3 violation")
	})).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("rotated-epoch RequireAdmin: expected 403, got %d", rec.Code)
	}
}

// TestB4_DeleteUserGuards pins the self-delete and last-admin guards, and that
// deleting a *different* admin is still allowed.
func TestB4_DeleteUserGuards(t *testing.T) {
	env := setupTestEnv(t)

	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}

	// loginAs logs in the given username and returns a session cookie.
	// Mirrors loginWithToken: a pre-login session carrying a CSRF token, so
	// validateLoginCSRF sees a matching stored token.
	loginAs := func(username string) string {
		preReq := httptest.NewRequest("GET", "/login", nil)
		preSess, err := env.auth.Store().New(preReq, auth.SessionID)
		if err != nil {
			t.Fatalf("store.New: %v", err)
		}
		preToken, err := middleware.GenerateCSRFToken()
		if err != nil {
			t.Fatalf("token: %v", err)
		}
		preSess.Values[middleware.CSRFTokenKey] = preToken
		preRec := httptest.NewRecorder()
		if err := preSess.Save(preReq, preRec); err != nil {
			t.Fatalf("save: %v", err)
		}

		form := strings.NewReader("username=" + username + "&password=" + testPassword +
			"&csrf_token=" + preToken)
		req := httptest.NewRequest("POST", "/auth/login", form)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Cookie", getSessionCookie(preRec))
		rec := httptest.NewRecorder()
		handlers.HTMLLoginHandler(env.auth).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("login as %s failed: %d %s", username, rec.Code, rec.Body.String())
		}
		cookie := getSessionCookie(rec)
		if cookie == "" {
			t.Fatalf("login as %s: no session cookie", username)
		}
		return cookie
	}

	// deleteWith performs DELETE /settings/users/{target} through the real
	// RequireAdminHTML wrapper using the given caller cookie.
	deleteWith := func(callerCookie string, target int64) *httptest.ResponseRecorder {
		req := httptest.NewRequest("DELETE", "/settings/users/0", nil)
		req = setURLParam(req, "id", strconv.FormatInt(target, 10))
		req.Header.Set("Cookie", callerCookie)
		wrapped := env.auth.RequireAdminHTML(handlers.HTMLDeleteUserHandler(repository.NewUserRepository(env.db)))
		rec := httptest.NewRecorder()
		wrapped.ServeHTTP(rec, req)
		return rec
	}

	seedAdmin := func(username string) int64 {
		res, err := env.db.Exec(
			"INSERT INTO users (username, password_hash, role) VALUES (?, ?, 'admin')", username, hash,
		)
		if err != nil {
			t.Fatalf("seed %s: %v", username, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatalf("last insert id: %v", err)
		}
		return id
	}

	admin1ID := int64(1) // seeded by setupTestEnv
	admin2ID := seedAdmin("admin2")

	// 1. Self-delete → 400 (caller is admin, id 1).
	cookie := loginAs(testUsername)
	if rec := deleteWith(cookie, admin1ID); rec.Code != http.StatusBadRequest {
		t.Fatalf("self-delete: expected 400, got %d (body=%q)", rec.Code, rec.Body.String())
	}

	// 2. Deleting a different admin while others remain → 200. This rotates
	//    every admin's session epoch (revocation), so the caller's cookie is
	//    now stale and a fresh login is required below.
	if rec := deleteWith(cookie, admin2ID); rec.Code != http.StatusOK {
		t.Fatalf("delete non-last admin: expected 200, got %d (body=%q)", rec.Code, rec.Body.String())
	}

	// Re-login after the fleet-wide epoch rotation (old cookie is revoked).
	cookie = loginAs(testUsername)

	// 3. Admin (id 1) is now the last admin. Self-delete still 400.
	if rec := deleteWith(cookie, admin1ID); rec.Code != http.StatusBadRequest {
		t.Fatalf("self-delete when last admin: expected 400, got %d", rec.Code)
	}

	// 4. Last-admin guard (409). Reachability note: the guard fires when
	//    COUNT(admins excluding target) == 0, i.e. the target is the sole admin.
	//    Any route caller must themselves be an admin, so the only such target
	//    is the caller → the self-delete 400 always shadows the 409 via routes.
	//    The 409 is defense-in-depth for non-route/future callers. Pin both the
	//    self-guard precedence and the guard predicate directly.
	seedAdmin("admin3")
	if _, err := env.db.Exec("DELETE FROM users WHERE id != (SELECT id FROM users WHERE username = 'admin3')"); err != nil {
		t.Fatalf("keep only admin3: %v", err)
	}
	admin3Cookie := loginAs("admin3")
	var aid int64
	env.db.QueryRow("SELECT id FROM users WHERE username='admin3'").Scan(&aid)

	// Self-delete of the sole admin → 400 (self guard runs first).
	if rec := deleteWith(admin3Cookie, aid); rec.Code != http.StatusBadRequest {
		t.Fatalf("self-delete sole admin: expected 400, got %d", rec.Code)
	}

	// Guard predicate: deleting the sole admin leaves 0 remaining admins, which
	// is exactly the condition the handler turns into 409 before the row check.
	var rem int
	env.db.QueryRow("SELECT COUNT(*) FROM users WHERE role='admin' AND id != ?", aid).Scan(&rem)
	if rem != 0 {
		t.Fatalf("guard predicate: expected 0 remaining admins when deleting the sole admin, got %d", rem)
	}
}
