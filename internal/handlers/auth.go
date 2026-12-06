package handlers

import (
	"crypto/subtle"
	"database/sql"
	"html/template"
	"net/http"
	"time"

	"github.com/gorilla/sessions"

	"github.com/Toph4er/family-library/internal/auth"
	pages "github.com/Toph4er/family-library/internal/handlers/pages"
	"github.com/Toph4er/family-library/internal/middleware"
	"github.com/Toph4er/family-library/internal/theme"
)

// pageData holds template context for login-related pages.

// validateLoginCSRF checks that the CSRF token from the request matches the
// token stored in the session.  The token is read from the X-CSRF-Token
// header (set by HTMX via hx-headers) or from the csrf_token form field.
// On mismatch the caller (HTMLLoginHandler / HTMLGuestLoginHandler) renders
// a user-visible HTML error fragment.  Failures are kept uniform (missing vs
// invalid tokens are indistinguishable) to preserve the L9 no-probe-oracle
// property.
// Returns true when the token is valid (or when no session cookie is present,
// meaning the login page was never rendered — in which case there is nothing
// to protect against).
func validateLoginCSRF(r *http.Request, store *sessions.CookieStore, sessionName string) bool {
	// HTMX can send the token as a header or as a form field.
	headerToken := r.Header.Get("X-CSRF-Token")
	formToken := r.FormValue("csrf_token")
	tokenFromRequest := headerToken
	if tokenFromRequest == "" {
		tokenFromRequest = formToken
	}

	// If no token was provided at all, check whether a session cookie exists.
	// No cookie means the login page was never loaded → no CSRF protection needed.
	// A cookie without a token means the page was loaded but something went wrong.
	if tokenFromRequest == "" {
		session, err := store.Get(r, sessionName)
		if err != nil || session.IsNew {
			// No existing session cookie — the login page was never rendered.
			return true
		}
		// Session exists but no token — the page was rendered but the token
		// wasn't included in the form.  Treat as invalid.
		return false
	}

	session, err := store.Get(r, sessionName)
	if err != nil {
		return false
	}

	// Read the stored token: prefer the session shared via context (set by
	// the CSRF middleware), else the session loaded from the cookie store.
	stored := session
	if s := middleware.GetSessionFromContext(r); s != nil {
		stored = s
	}
	sessionToken, _ := stored.Values[middleware.CSRFTokenKey].(string)

	// Constant-time compare; an empty stored token can never match the
	// non-empty request token checked above, so "no token in session" fails
	// identically to a wrong token.
	return constantTimeEqual(sessionToken, tokenFromRequest)
}

// constantTimeEqual performs a constant-time string comparison to prevent
// timing side-channel attacks on CSRF token validation.
func constantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// pageData holds template context for login-related pages.
type pageData struct {
	Year            int
	CSRFToken       string
	Nonce           string
	IsAdmin         bool
	IsAuthenticated bool
	ActiveTheme     theme.Theme
}

// getCSRFToken retrieves or generates a CSRF token for the given request.
// It first checks the context (set by CSRF middleware), then falls back to
// loading the session from the cookie store. If no token exists, it generates
// a new one and saves the session to set the cookie.
func getCSRFToken(w http.ResponseWriter, store *sessions.CookieStore, sessionName string, r *http.Request) string {
	// Check context first (set by CSRF middleware)
	if s := middleware.GetSessionFromContext(r); s != nil {
		if token, ok := s.Values[middleware.CSRFTokenKey].(string); ok && token != "" {
			return token
		}
	}

	// Load session from cookie store
	session, err := store.Get(r, sessionName)
	if err != nil {
		return ""
	}

	// Reuse existing token if present
	if token, ok := session.Values[middleware.CSRFTokenKey].(string); ok && token != "" {
		return token
	}

	// Generate a new token
	token, err := middleware.GenerateCSRFToken()
	if err != nil {
		return ""
	}
	session.Values[middleware.CSRFTokenKey] = token
	if err := session.Save(r, w); err != nil {
		return ""
	}
	return token
}

// RenderLoginPage renders the admin login page template.
// Already-authenticated users are redirected to /dashboard.
func RenderLoginPage(tmpl *template.Template, db *sql.DB, store *sessions.CookieStore, sessionName string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// If already authenticated, redirect to dashboard
		if user := auth.GetUserFromContext(r); user != nil {
			http.Redirect(w, r, "/dashboard", http.StatusFound)
			return
		}

		// Also check session directly (context may not be populated for unauthenticated requests)
		session, err := store.Get(r, sessionName)
		if err == nil {
			if _, ok := session.Values[auth.UserIDKey]; ok {
				http.Redirect(w, r, "/dashboard", http.StatusFound)
				return
			}
		}

		token := getCSRFToken(w, store, sessionName, r)
		data := pageData{
			Year:        time.Now().Year(),
			CSRFToken:   token,
			Nonce:       middleware.GetCSPNonce(r),
			ActiveTheme: pages.LoadActiveTheme(db),
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if pages.IsHTMXRequest(r) {
			if err := tmpl.ExecuteTemplate(w, "content", data); err != nil {
				HTMXError(w, r, http.StatusInternalServerError)
			}
		} else {
			if err := tmpl.ExecuteTemplate(w, "login.html", data); err != nil {
				HTMXError(w, r, http.StatusInternalServerError)
			}
		}
	}
}

// RenderGuestLoginPage renders the guest login page template.
// Already-authenticated users are redirected to /dashboard.
func RenderGuestLoginPage(tmpl *template.Template, db *sql.DB, store *sessions.CookieStore, sessionName string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// If already authenticated, redirect to dashboard
		if user := auth.GetUserFromContext(r); user != nil {
			http.Redirect(w, r, "/dashboard", http.StatusFound)
			return
		}

		// Also check session directly (context may not be populated for unauthenticated requests)
		session, err := store.Get(r, sessionName)
		if err == nil {
			if _, ok := session.Values[auth.UserIDKey]; ok {
				http.Redirect(w, r, "/dashboard", http.StatusFound)
				return
			}
		}

		token := getCSRFToken(w, store, sessionName, r)
		data := pageData{
			Year:        time.Now().Year(),
			CSRFToken:   token,
			Nonce:       middleware.GetCSPNonce(r),
			ActiveTheme: pages.LoadActiveTheme(db),
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if pages.IsHTMXRequest(r) {
			if err := tmpl.ExecuteTemplate(w, "content", data); err != nil {
				HTMXError(w, r, http.StatusInternalServerError)
			}
		} else {
			if err := tmpl.ExecuteTemplate(w, "guest-login.html", data); err != nil {
				HTMXError(w, r, http.StatusInternalServerError)
			}
		}
	}
}

// RenderLogoutSuccess renders a simple "logged out" confirmation page.
func RenderLogoutSuccess(tmpl *template.Template, db *sql.DB, authSvc *auth.Auth) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Perform the actual logout first
		_ = authSvc.Logout(w, r)
		data := pageData{
			Year:        time.Now().Year(),
			Nonce:       middleware.GetCSPNonce(r),
			ActiveTheme: pages.LoadActiveTheme(db),
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if pages.IsHTMXRequest(r) {
			if err := tmpl.ExecuteTemplate(w, "content", data); err != nil {
				HTMXError(w, r, http.StatusInternalServerError)
			}
		} else {
			if err := tmpl.ExecuteTemplate(w, "logout.html", data); err != nil {
				HTMXError(w, r, http.StatusInternalServerError)
			}
		}
	}
}

// HTMLLoginHandler handles admin login via HTMX (form-encoded, returns HTML).
// On success: sets HX-Redirect header to /dashboard.
// On failure: returns an HTML error fragment for HTMX to swap into the DOM.
func HTMLLoginHandler(authSvc *auth.Auth) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(htmlErrorFragment("Invalid request")))
			return
		}

		// Validate CSRF token from session (login pages generate one via
		// getCSRFToken).  Failure is reported as JSON: HTMX does not swap 4xx
		// HTML bodies, and the app's base.html after-request handler shows a
		// toast for JSON error responses — that is the user-visible path.
		if !validateLoginCSRF(r, authSvc.Store(), auth.SessionID) {
			JSONResponse(w, http.StatusForbidden, map[string]string{"error": "Your session expired or is invalid. Reload the page and try again."})
			return
		}

		username := r.FormValue("username")
		password := r.FormValue("password")

		if username == "" || password == "" {
			JSONResponse(w, http.StatusBadRequest, map[string]string{"error": "Username and password are required"})
			return
		}

		user, err := authSvc.Login(w, r, username, password)
		if err != nil {
			if apiErr, ok := err.(*auth.APIError); ok {
				JSONResponse(w, apiErr.Code, map[string]string{"error": apiErr.Message})
				return
			}
			JSONError(w, r, http.StatusInternalServerError, "Internal server error")
			return
		}

		// Success — tell HTMX to redirect to /dashboard
		_ = user
		w.Header().Set("HX-Redirect", "/dashboard")
		w.WriteHeader(http.StatusOK)
	}
}

// HTMLGuestLoginHandler handles guest login via HTMX (form-encoded, returns HTML).
// On success: sets HX-Redirect header to /dashboard.
// On failure: returns an HTML error fragment for HTMX to swap into the DOM.
func HTMLGuestLoginHandler(authSvc *auth.Auth) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(htmlErrorFragment("Invalid request")))
			return
		}

		// Validate CSRF token from session (guest-login page generates one via
		// getCSRFToken).  JSON error → toast, same as admin login above.
		if !validateLoginCSRF(r, authSvc.Store(), auth.SessionID) {
			JSONResponse(w, http.StatusForbidden, map[string]string{"error": "Your session expired or is invalid. Reload the page and try again."})
			return
		}

		password := r.FormValue("password")

		if password == "" {
			JSONResponse(w, http.StatusBadRequest, map[string]string{"error": "Password is required"})
			return
		}

		if err := authSvc.GuestLogin(w, r, password); err != nil {
			if apiErr, ok := err.(*auth.APIError); ok {
				JSONResponse(w, apiErr.Code, map[string]string{"error": apiErr.Message})
				return
			}
			JSONError(w, r, http.StatusInternalServerError, "Internal server error")
			return
		}

		// Success — tell HTMX to redirect to /dashboard
		w.Header().Set("HX-Redirect", "/dashboard")
		w.WriteHeader(http.StatusOK)
	}
}
