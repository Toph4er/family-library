package auth

import (
	"crypto/sha256"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/middleware"
)

// TestDeriveKey_Sha256Stable pins B5: the 32-byte cookie key is
// sha256(sessionSecret) — deterministic (same secret → same key across
// "restarts") and full-width for any secret length, removing the old
// copy()-based truncation cliff.
func TestDeriveKey_Sha256Stable(t *testing.T) {
	secret := []byte("some-session-secret") // shorter than 32 bytes

	k1 := deriveKey(secret)
	k2 := deriveKey(secret)

	if len(k1) != 32 {
		t.Fatalf("derived key length = %d, want 32", len(k1))
	}
	if string(k1) != string(k2) {
		t.Error("deriveKey is not deterministic — sessions would break across restarts")
	}
	want := sha256.Sum256(secret)
	if string(k1) != string(want[:]) {
		t.Error("deriveKey must equal sha256(secret)")
	}

	// Long secret: the old copy() truncated at 32 bytes; sha256 keeps the
	// full entropy and never collides with a truncated prefix.
	long := []byte(strings.Repeat("x", 100))
	if string(deriveKey(long)) == string(deriveKey(long[:32])) {
		t.Error("deriveKey must not behave like copy()-truncation for long secrets")
	}
}

// TestDeriveKey_DifferentSecretsDifferentKeys is a sanity companion.
func TestDeriveKey_DifferentSecretsDifferentKeys(t *testing.T) {
	if string(deriveKey([]byte("secret-a"))) == string(deriveKey([]byte("secret-b"))) {
		t.Error("distinct secrets must derive distinct keys")
	}
}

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
