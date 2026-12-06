package auth

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/middleware"
)

// TestLogout_ClearsSessionValues pins B1: after Logout the persisted session
// cookie must not carry any auth-related values — MaxAge=-1 only expires the
// cookie in the browser; the signed values would otherwise survive for any
// component that reads the cookie offline.
func TestLogout_ClearsSessionValues(t *testing.T) {
	var dbNil *sql.DB
	a := New(dbNil, []byte("test-session-secret-that-is-32-bytes!!"))
	a.Store().Options.Secure = false

	// Build an "authenticated" session cookie.
	loginReq := httptest.NewRequest("GET", "/", nil)
	sess, err := a.Store().New(loginReq, SessionID)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	sess.Values[UserIDKey] = int64(7)
	sess.Values[RoleKey] = "admin"
	sess.Values[UsernameKey] = "admin"
	sess.Values[IsGuestKey] = false
	sess.Values[middleware.CSRFTokenKey] = "deadbeef"
	rec := httptest.NewRecorder()
	if err := sess.Save(loginReq, rec); err != nil {
		t.Fatalf("save: %v", err)
	}
	cookie := rec.Header().Get("Set-Cookie")
	if cookie == "" {
		t.Fatal("no session cookie emitted")
	}

	// Log out with that cookie.
	logoutReq := httptest.NewRequest("POST", "/logout", nil)
	logoutReq.AddCookie(parseCookie(t, cookie))
	logoutRec := httptest.NewRecorder()
	if err := a.Logout(logoutRec, logoutReq); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	outCookie := logoutRec.Header().Get("Set-Cookie")
	if outCookie == "" {
		t.Fatal("Logout emitted no Set-Cookie")
	}
	// gorilla/sessions emits Max-Age=0 + epoch Expires for MaxAge=-1.
	if !strings.Contains(outCookie, "Max-Age=0") {
		t.Errorf("logout cookie must expire: %q", outCookie)
	}

	// Re-open the post-logout cookie: no auth values may survive.
	openReq := httptest.NewRequest("GET", "/", nil)
	openReq.AddCookie(parseCookie(t, outCookie))
	opened, err := a.Store().Get(openReq, SessionID)
	if err != nil {
		t.Fatalf("re-open post-logout cookie: %v", err)
	}
	for _, k := range []string{UserIDKey, RoleKey, UsernameKey, IsGuestKey, middleware.CSRFTokenKey} {
		if _, ok := opened.Values[k]; ok {
			t.Errorf("post-logout session still carries %q — B1 violation", k)
		}
	}
}

// parseCookie splits the name=value part out of a Set-Cookie header value.
func parseCookie(t *testing.T, setCookie string) *http.Cookie {
	t.Helper()
	nameValue, _, _ := strings.Cut(setCookie, ";")
	i := strings.Index(nameValue, "=")
	if i < 0 {
		t.Fatalf("malformed Set-Cookie: %q", setCookie)
	}
	return &http.Cookie{Name: nameValue[:i], Value: nameValue[i+1:]}
}
