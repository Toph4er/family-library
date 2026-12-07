package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Toph4er/family-library/internal/auth"
	"github.com/Toph4er/family-library/internal/handlers"
)

// Stale/undecodable session cookie regression (prod 2026-12).
//
// gorilla/sessions CookieStore.Get returns a NON-NIL blank session plus a
// decode error whenever the library_session cookie cannot be authenticated —
// the normal case after the B5 cookie-key derivation change (every pre-B5
// cookie is undecodable under the new key), and also for any corrupted or
// expired-at-codec-level cookie. Before the fix, Login/GuestLogin propagated
// that error as a generic 500 and never minted a replacement cookie, so every
// affected browser was locked out permanently: the login POST could never
// clear the cookie it complained about.
//
// The fix: an undecodable cookie is treated as a NEW session (log warn with
// the underlying err), and the normal rotation path saves a fresh cookie over
// the stale one.

// staleCookie mints a library_session cookie signed under a DIFFERENT
// session secret — exactly what a browser carries after the B5 key-derivation
// change — including plausible identity fields from the old era.
func staleCookie(t *testing.T) string {
	t.Helper()
	other := auth.New(nil, []byte("OLD-derivation-secret-not-anymore!"))
	other.Store().Options.Secure = false
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	sess, err := other.Store().New(req, auth.SessionID)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	sess.Values[auth.UserIDKey] = int64(1)
	sess.Values[auth.RoleKey] = "admin"
	sess.Values[auth.UsernameKey] = "someone"
	rec := httptest.NewRecorder()
	if err := sess.Save(req, rec); err != nil {
		t.Fatalf("save stale cookie: %v", err)
	}
	cookie := rec.Header().Get("Set-Cookie")
	if cookie == "" {
		t.Fatal("stale cookie mint produced no Set-Cookie")
	}
	return cookie
}

// postLogin posts an HTMX login form, optionally carrying cookies.
func postLogin(t *testing.T, env *testEnv, cookies ...string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{}
	form.Set("username", testUsername)
	form.Set("password", testPassword)
	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.Header.Add("Cookie", c)
	}
	rec := httptest.NewRecorder()
	handlers.HTMLLoginHandler(env.auth).ServeHTTP(rec, req)
	return rec
}

// postGuestLogin posts an HTMX guest login form, optionally carrying cookies.
func postGuestLogin(t *testing.T, env *testEnv, cookies ...string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{}
	form.Set("password", testGuestPassword)
	req := httptest.NewRequest(http.MethodPost, "/auth/guest-login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.Header.Add("Cookie", c)
	}
	rec := httptest.NewRecorder()
	handlers.HTMLGuestLoginHandler(env.auth).ServeHTTP(rec, req)
	return rec
}

// assertUsableSessionCookie verifies rec emitted a library_session cookie
// that env.auth can actually decode and that carries guest=false plus the
// given username ("" for guest sessions).
func assertUsableSessionCookie(t *testing.T, env *testEnv, rec *httptest.ResponseRecorder, wantUsername string) *http.Cookie {
	t.Helper()
	var out *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionID {
			out = c
		}
	}
	if out == nil {
		t.Fatalf("no %s cookie in response; headers: %v", auth.SessionID, rec.Result().Header)
	}
	req := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	req.AddCookie(out)
	user, ok := env.auth.GetUserFromSession(req)
	if !ok {
		t.Fatalf("minted cookie is not a usable session for authSvc")
	}
	if wantUsername == "" {
		if !user.IsGuest {
			t.Errorf("expected guest session, got user %+v", *user)
		}
		return out
	}
	if user.IsGuest || user.Username != wantUsername {
		t.Errorf("minted session = %+v, want admin %q", *user, wantUsername)
	}
	return out
}

// TestLogin_StaleUndecodableCookie_Succeeds: (a) login carrying a cookie
// signed under a different key must succeed and mint a fresh, usable session
// cookie instead of 500-ing forever.
func TestLogin_StaleUndecodableCookie_Succeeds(t *testing.T) {
	env := setupTestEnv(t)
	logs := captureSlog(t)

	rec := postLogin(t, env, staleCookie(t))

	if rec.Code != http.StatusOK {
		t.Fatalf("stale-cookie login must succeed, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("HX-Redirect") != "/dashboard" {
		t.Errorf("expected HX-Redirect to dashboard, got %q", rec.Header().Get("HX-Redirect"))
	}
	assertUsableSessionCookie(t, env, rec, testUsername)

	// Diagnosability: the decode failure must leave a warn-level trail with
	// the underlying err — the only way to tell "stale cookie recovered"
	// apart from "clean login" in production logs.
	if !logs.has(func(r slog.Record) bool {
		return r.Level == slog.LevelWarn && strings.Contains(r.Message, "session") && logs.attr(r, "err") != ""
	}) {
		t.Errorf("expected warn log with err attr when recovering from stale cookie; got:\n%s", logs.dump())
	}
}

// TestGuestLogin_StaleUndecodableCookie_Succeeds: (b) same guarantee for the
// guest login endpoint.
func TestGuestLogin_StaleUndecodableCookie_Succeeds(t *testing.T) {
	env := setupTestEnv(t)

	rec := postGuestLogin(t, env, staleCookie(t))

	if rec.Code != http.StatusOK {
		t.Fatalf("stale-cookie guest login must succeed, got %d: %s", rec.Code, rec.Body.String())
	}
	assertUsableSessionCookie(t, env, rec, "")
}

// TestLogin_CookieFromCurrentKey_StillWorks: (c) the normal (already covered
// status-wise) path plus a content assertion: the minted cookie decodes to
// the real admin identity.
func TestLogin_CookieFromCurrentKey_StillWorks(t *testing.T) {
	env := setupTestEnv(t)

	rec := postLogin(t, env)
	if rec.Code != http.StatusOK {
		t.Fatalf("normal login failed: %d: %s", rec.Code, rec.Body.String())
	}
	assertUsableSessionCookie(t, env, rec, testUsername)
}

// TestJSONErrorWithErr_LogsUnderlyingErr: (d) the terminal-500 logging
// surface must record the underlying err with slog attr "err" while the
// client keeps seeing only the generic message. Exercised through the real
// login 500 fallthrough: with the database closed, auth.Login returns a raw
// (non-APIError) error and the handler reaches the fallthrough.
func TestJSONErrorWithErr_LogsUnderlyingErr(t *testing.T) {
	env := setupTestEnv(t)
	logs := captureSlog(t)

	// Force a genuine internal error inside auth.Login.
	if err := env.db.Close(); err != nil {
		t.Fatalf("closing test db: %v", err)
	}

	rec := postLogin(t, env)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("closed-db login must be a 500, got %d: %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("expected JSON error body: %v (%s)", err, rec.Body.String())
	}
	if payload["error"] != "Internal server error" {
		t.Errorf("client-facing message must stay generic, got %q", payload["error"])
	}
	if strings.Contains(rec.Body.String(), "closed") {
		t.Errorf("internal error detail leaked to the client: %s", rec.Body.String())
	}
	if !logs.has(func(r slog.Record) bool {
		return r.Level == slog.LevelError && logs.attr(r, "err") != ""
	}) {
		t.Errorf("500 path must log the underlying err (slog attr \"err\"); got:\n%s", logs.dump())
	}
}

// --- slog capture helpers ---

type capturedLog struct {
	time    time.Time
	level   slog.Level
	message string
	attrs   []slog.Attr
}

type logCapture struct {
	mu      sync.Mutex
	records []capturedLog
}

func (c *logCapture) Enabled(context.Context, slog.Level) bool { return true }

func (c *logCapture) Handle(_ context.Context, r slog.Record) error {
	attrs := make([]slog.Attr, 0, r.NumAttrs())
	r.Attrs(func(a slog.Attr) bool {
		attrs = append(attrs, a)
		return true
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	c.records = append(c.records, capturedLog{time: r.Time, level: r.Level, message: r.Message, attrs: attrs})
	return nil
}

func (c *logCapture) WithAttrs(attrs []slog.Attr) slog.Handler { return c }
func (c *logCapture) WithGroup(string) slog.Handler            { return c }

func (c *logCapture) has(pred func(slog.Record) bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, rec := range c.records {
		r := slog.NewRecord(rec.time, rec.level, rec.message, 0)
		r.AddAttrs(rec.attrs...)
		if pred(r) {
			return true
		}
	}
	return false
}

// attr returns the logged value (as string) of the named attribute on the
// given record, or "" when absent.
func (c *logCapture) attr(r slog.Record, name string) string {
	var found string
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == name {
			found = a.Value.String()
			return false
		}
		return true
	})
	return found
}

func (c *logCapture) dump() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var b bytes.Buffer
	for _, rec := range c.records {
		b.WriteString(rec.level.String() + " " + rec.message)
		for _, a := range rec.attrs {
			b.WriteString(" " + a.String())
		}
		b.WriteString("\n")
	}
	return b.String()
}

// captureSlog routes the default slog logger into a capture buffer for the
// duration of the test and restores it on cleanup.
func captureSlog(t *testing.T) *logCapture {
	t.Helper()
	c := &logCapture{}
	prev := slog.Default()
	slog.SetDefault(slog.New(c))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return c
}
