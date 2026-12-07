package handlers

import (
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

// pageData holds template context for login-related pages.
type pageData struct {
	Year            int
	CSRFToken       string
	Nonce           string
	IsAdmin         bool
	IsAuthenticated bool
	ActiveTheme     theme.Theme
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

		token := middleware.GetCSRFToken(w, r, store, sessionName)
		data := pageData{
			Year:        time.Now().Year(),
			CSRFToken:   token,
			Nonce:       middleware.GetCSPNonce(r),
			ActiveTheme: pages.LoadActiveTheme(r.Context(), db),
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if pages.IsHTMXRequest(r) {
			if err := tmpl.ExecuteTemplate(w, "content", data); err != nil {
				HTMLServerError(w, r)
			}
		} else {
			if err := tmpl.ExecuteTemplate(w, "login.html", data); err != nil {
				HTMLServerError(w, r)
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

		token := middleware.GetCSRFToken(w, r, store, sessionName)
		data := pageData{
			Year:        time.Now().Year(),
			CSRFToken:   token,
			Nonce:       middleware.GetCSPNonce(r),
			ActiveTheme: pages.LoadActiveTheme(r.Context(), db),
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if pages.IsHTMXRequest(r) {
			if err := tmpl.ExecuteTemplate(w, "content", data); err != nil {
				HTMLServerError(w, r)
			}
		} else {
			if err := tmpl.ExecuteTemplate(w, "guest-login.html", data); err != nil {
				HTMLServerError(w, r)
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
			ActiveTheme: pages.LoadActiveTheme(r.Context(), db),
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if pages.IsHTMXRequest(r) {
			if err := tmpl.ExecuteTemplate(w, "content", data); err != nil {
				HTMLServerError(w, r)
			}
		} else {
			if err := tmpl.ExecuteTemplate(w, "logout.html", data); err != nil {
				HTMLServerError(w, r)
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
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid request")))
			return
		}

		// Validate CSRF token from session (login pages generate one via
		// middleware.GetCSRFToken).  Failure is reported as JSON: HTMX does not swap 4xx
		// HTML bodies, and the app's base.html after-request handler shows a
		// toast for JSON error responses — that is the user-visible path.
		if !middleware.ValidateLoginCSRF(r, authSvc.Store(), auth.SessionID) {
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
			// Non-auth errors (db failures, session-save failures) are real
			// internal faults: log the cause, keep the response generic.
			JSONErrorErr(w, r, http.StatusInternalServerError, "Internal server error", err)
			return
		}

		// Success — tell HTMX to redirect to /dashboard
		_ = user
		w.Header().Set("HX-Redirect", "/dashboard")
		HTMLResponseNoBody(w, http.StatusOK)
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
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid request")))
			return
		}

		// Validate CSRF token from session (guest-login page generates one via
		// middleware.GetCSRFToken).  JSON error → toast, same as admin login above.
		if !middleware.ValidateLoginCSRF(r, authSvc.Store(), auth.SessionID) {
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
			// Same treatment as admin login above: log the cause, keep the
			// response generic.
			JSONErrorErr(w, r, http.StatusInternalServerError, "Internal server error", err)
			return
		}

		// Success — tell HTMX to redirect to /dashboard
		w.Header().Set("HX-Redirect", "/dashboard")
		HTMLResponseNoBody(w, http.StatusOK)
	}
}
