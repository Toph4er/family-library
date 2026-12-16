package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/gorilla/sessions"
	"golang.org/x/crypto/bcrypt"

	"github.com/Toph4er/family-library/internal/middleware"
)

const (
	SessionID   = "library_session"
	UserIDKey   = "user_id"
	RoleKey     = "role"
	UsernameKey = "username"
	IsGuestKey  = "is_guest"
	// TokenVersionKey holds users.token_version embedded at login; the auth
	// middleware compares it against the live row so revocation is immediate (B3).
	TokenVersionKey = "token_version"
)

// Auth handles authentication operations
type Auth struct {
	db    *sql.DB
	store *sessions.CookieStore
}

// deriveKey maps an arbitrary-length session secret to the 32-byte key
// sessions.NewCookieStore requires. sha256 removes the old copy()-based
// truncation cliff: any secret (short, long, or non-ASCII) derives a
// deterministic full-width key. Deterministic by design — the same secret
// must yield the same key across restarts so existing cookies still open;
// NOTE: changing the derivation itself (as B5 did) invalidates all
// previously issued session cookies once.
func deriveKey(sessionSecret []byte) []byte {
	sum := sha256.Sum256(sessionSecret)
	return sum[:]
}

// New creates a new Auth instance
func New(db *sql.DB, sessionSecret []byte) *Auth {
	store := sessions.NewCookieStore(deriveKey(sessionSecret))
	// Secure=false in development so cookies work over plain HTTP.
	// In production (ENV=production or unset), cookies are HTTPS-only.
	secure := os.Getenv("ENV") != "development"
	store.Options = &sessions.Options{
		Path:     "/",
		MaxAge:   30 * 60, // 30 minutes
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
	return &Auth{db: db, store: store}
}

// Store returns the session store
func (a *Auth) Store() *sessions.CookieStore {
	return a.store
}

// getSession retrieves the session from the request context (set by the CSRF
// middleware) or loads it from the cookie store.  Using the context session
// avoids a second cookie read and prevents save-ordering conflicts when both
// the CSRF middleware and an auth handler touch the session.
// GetSession retrieves the request's session: the one shared via context by
// the CSRF middleware when present, else loaded fresh from the cookie store.
//
// An undecodable cookie — corrupted, expired at codec level, or minted under
// a previous cookie-key derivation (every cookie issued before B5 changed the
// key derivation) — is treated as a NEW session rather than propagated as an
// error. gorilla hands back a blank, fully usable session alongside the
// decode error; callers' normal Save path then mints a fresh cookie that
// overwrites the stale one (same name/path, so the browser replaces it — no
// separate MaxAge=-1 purge is needed; a second Set-Cookie would only be
// overwritten by the fresh value anyway).
//
// Propagating the decode error instead was the prod lockout loop: Login and
// GuestLogin 500'd on the undecodable cookie *without ever setting a new
// one*, so the browser kept re-sending the cookie it was being punished for.
// The decode failure is logged at warn level with the underlying err so the
// recovery stays diagnosable.
func (a *Auth) GetSession(r *http.Request) (*sessions.Session, error) {
	if s := middleware.GetSessionFromContext(r); s != nil {
		return s, nil
	}
	session, err := a.store.Get(r, SessionID)
	if err != nil {
		if session == nil {
			// Defensive: CookieStore.New always hands back a blank session
			// with a decode error; the only nil-session path is an invalid
			// cookie name, which SessionID never trips. If that ever changes,
			// fail loudly instead of nil-dereferencing.
			return nil, err
		}
		slog.Warn("auth: undecodable session cookie, starting new session",
			"cookie", SessionID, "err", err)
	}
	return session, nil
}

func (a *Auth) getSession(r *http.Request) (*sessions.Session, error) {
	return a.GetSession(r)
}

// MinPasswordLength is the minimum number of characters a password may have.
// It is enforced on every password-set path (user create/update handlers and
// the admin/guest seeding below) so a minimum of 8 can't be bypassed on one.
const MinPasswordLength = 8

// ErrPasswordTooShort is returned when a password does not meet
// MinPasswordLength.
var ErrPasswordTooShort = errors.New("password must be at least 8 characters")

// HashPassword hashes a password using bcrypt
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

// CheckPassword compares a password with a hash
func CheckPassword(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

// dummyPasswordHash is a package-level bcrypt hash of a fixed string, used by
// Login to spend an equivalent bcrypt comparison when the username is unknown
// (timing equalizer). No real user hash can ever match it.
var dummyPasswordHash = func() []byte {
	h, err := bcrypt.GenerateFromPassword([]byte("timing-equalizer"), bcrypt.DefaultCost)
	if err != nil {
		panic("auth: failed to generate dummy password hash: " + err.Error())
	}
	return h
}()

// Login authenticates an admin user and creates a session
func (a *Auth) Login(w http.ResponseWriter, r *http.Request, username, password string) (*User, error) {
	var user User
	err := a.db.QueryRowContext(
		r.Context(),
		"SELECT id, username, password_hash, role, display_name, created_at, updated_at, token_version FROM users WHERE username = ?",
		username,
	).Scan(&user.ID, &user.Username, &user.PasswordHash, &user.Role, &user.DisplayName, &user.CreatedAt, &user.UpdatedAt, &user.TokenVersion)

	if errors.Is(err, sql.ErrNoRows) {
		// Timing equalizer: run a bcrypt comparison against a dummy hash so
		// unknown usernames and wrong passwords take the same bcrypt-sized
		// path — response latency must not reveal whether the username
		// exists. The result is discarded; the returned error is unchanged.
		_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(password))
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}

	if !CheckPassword(password, user.PasswordHash) {
		return nil, ErrInvalidCredentials
	}

	// Rotate the session (B2): start from a blank generation so a
	// pre-authentication cookie — attacker-set or a stale logged-out one —
	// cannot carry identity fields into the new session (session fixation),
	// and so the CSRF token below is freshly minted instead of reusing a
	// token baked into pages the pre-auth generation issued (B6).
	a.rotateSession(r)
	session, err := a.getSession(r)
	if err != nil {
		return nil, err
	}

	session.Values[UserIDKey] = user.ID
	session.Values[RoleKey] = user.Role
	session.Values[UsernameKey] = user.Username
	session.Values[IsGuestKey] = false
	session.Values[TokenVersionKey] = user.TokenVersion
	token, err := middleware.GenerateCSRFToken()
	if err != nil {
		return nil, err
	}
	session.Values[middleware.CSRFTokenKey] = token
	session.Options.MaxAge = 30 * 24 * 60 * 60 // 30 days for admin (L8)

	// Don't save here — the CSRF middleware will save the shared session
	// after the handler completes, preserving both the rotated token and
	// the auth fields.  Only save if the session came from the store
	// (no CSRF middleware in the chain, e.g. login endpoint).
	if middleware.GetSessionFromContext(r) == nil {
		if err := session.Save(r, w); err != nil {
			return nil, err
		}
	}

	return &user, nil
}

// GuestLogin authenticates a guest user with shared password
func (a *Auth) GuestLogin(w http.ResponseWriter, r *http.Request, password string) error {
	// Get stored guest password hash from settings
	var guestHash string
	err := a.db.QueryRowContext(r.Context(), "SELECT value FROM settings WHERE key = 'guest_password_hash'").Scan(&guestHash)
	if err != nil || guestHash == "" {
		return ErrGuestNotConfigured
	}

	if !CheckPassword(password, guestHash) {
		return ErrInvalidCredentials
	}

	// Rotate the session on guest login too (B2/B6): same fixation
	// guarantees as admin login — blank generation, fresh CSRF token.
	a.rotateSession(r)
	session, err := a.getSession(r)
	if err != nil {
		return err
	}

	session.Values[IsGuestKey] = true
	session.Values[RoleKey] = "guest"
	token, err := middleware.GenerateCSRFToken()
	if err != nil {
		return err
	}
	session.Values[middleware.CSRFTokenKey] = token
	session.Options.MaxAge = 4 * 60 * 60 // 4 hours for guest

	// Only save if not in the CSRF middleware chain.
	if middleware.GetSessionFromContext(r) == nil {
		return session.Save(r, w)
	}
	return nil
}

// rotateSession drops any session inherited from the current request (e.g.
// via the CSRF middleware's shared session) so the new generation starts
// blank. The rotated session is only written to the response when a caller
// saves it, so inherited values can never be re-emitted.
func (a *Auth) rotateSession(r *http.Request) {
	if s := middleware.GetSessionFromContext(r); s != nil {
		s.ID = ""
		s.IsNew = true
	}
}

// Logout destroys the session. All auth-related values are cleared BEFORE
// saving with MaxAge=-1 (B1): MaxAge only tells the browser to expire the
// cookie, it does not strip the signed values — without clearing, the
// expiration cookie still carries user_id/role/username/csrf_token and any
// component that reads it offline could resurrect the identity.
func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) error {
	session, err := a.store.Get(r, SessionID)
	if err != nil {
		return err
	}

	for _, k := range []string{UserIDKey, RoleKey, UsernameKey, IsGuestKey, middleware.CSRFTokenKey} {
		delete(session.Values, k)
	}
	session.Options.MaxAge = -1
	return session.Save(r, w)
}

// GetUserFromSession retrieves the current user from the session
func (a *Auth) GetUserFromSession(r *http.Request) (*SessionUser, bool) {
	session, err := a.store.Get(r, SessionID)
	if err != nil {
		return nil, false
	}

	isGuest, ok := session.Values[IsGuestKey].(bool)
	if !ok {
		return nil, false
	}

	user := &SessionUser{IsGuest: isGuest}

	if !isGuest {
		if id, ok := session.Values[UserIDKey].(int64); ok {
			user.ID = id
		}
		if role, ok := session.Values[RoleKey].(string); ok {
			user.Role = role
		}
		if username, ok := session.Values[UsernameKey].(string); ok {
			user.Username = username
		}
	}

	return user, true
}

// SessionUser represents a user from session data
type SessionUser struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	IsGuest  bool   `json:"is_guest"`
	// TokenVersion is the users.token_version the session was issued under.
	// The auth middleware compares it against the live row on every request (B3).
	TokenVersion int64 `json:"-"`
}

// User represents a user from the database
type User struct {
	ID           int64   `json:"id"`
	Username     string  `json:"username"`
	PasswordHash string  `json:"-"`
	Role         string  `json:"role"`
	DisplayName  *string `json:"display_name"`
	CreatedAt    string  `json:"created_at"`
	UpdatedAt    string  `json:"updated_at"`
	TokenVersion int64   `json:"-"`
}

// Errors
var (
	ErrInvalidCredentials = &APIError{Code: http.StatusUnauthorized, Message: "Invalid credentials"}
	ErrGuestNotConfigured = &APIError{Code: http.StatusForbidden, Message: "Guest access not configured"}
)

// APIError represents an API error
type APIError struct {
	Code    int    `json:"-"`
	Message string `json:"error"`
}

func (e *APIError) Error() string {
	return e.Message
}

// SeedAdminUser creates the initial admin user if none exists
func (a *Auth) SeedAdminUser(ctx context.Context, username, password string) error {
	var count int
	err := a.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil // Admin already exists
	}

	// Hard failure for the admin seed: a short ADMIN_PASSWORD means the
	// operator is configuring a weak credential on a fresh install, and
	// server.go exits on any seeding error — refusing to boot is the safe
	// mode here (unlike guest, see SeedGuestPassword).
	if len(password) < MinPasswordLength {
		return fmt.Errorf("ADMIN_PASSWORD too short: %w", ErrPasswordTooShort)
	}

	hash, err := HashPassword(password)
	if err != nil {
		return err
	}

	_, err = a.db.ExecContext(
		ctx,
		"INSERT INTO users (username, password_hash, role, display_name) VALUES (?, ?, 'admin', ?)",
		username, hash, username,
	)
	return err
}

// SeedGuestPassword applies the guest password from the GUEST_PASSWORD
// environment variable. The env var is the single source of truth: it is
// (re-)applied on every container start, so rotating the password means
// updating the env and restarting. There is intentionally no in-app editor
// for this setting; generic settings updates to guest_password_hash are
// blocked (see pages.SensitiveKeys).
func (a *Auth) SeedGuestPassword(ctx context.Context, password string) error {
	// Soft failure: guest access is optional, and refusing to boot over a
	// weak GUEST_PASSWORD would take down the whole app. Warn and keep the
	// previous hash instead (server.go exits on any returned error).
	if len(password) < MinPasswordLength {
		slog.Warn("GUEST_PASSWORD is shorter than the minimum length; skipping guest password seeding",
			"min_length", MinPasswordLength)
		return nil
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	_, err = a.db.ExecContext(
		ctx,
		"UPDATE settings SET value = ? WHERE key = 'guest_password_hash'",
		hash,
	)
	return err
}
