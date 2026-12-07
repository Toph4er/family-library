package handlers

import (
	"net/http"

	"github.com/Toph4er/family-library/internal/weberr"
)

// Response/error helpers. The implementation lives in internal/weberr (a
// leaf package shared with internal/handlers/pages, which cannot import
// handlers). These thin wrappers keep the historical call sites; the
// conventions are documented in internal/weberr/weberr.go.

// JSONResponse sends a JSON response with the given status code and data.
func JSONResponse(w http.ResponseWriter, status int, data interface{}) {
	weberr.JSONResponse(w, status, data)
}

// JSONError sends a JSON error response. Logs 5xx errors with request context.
func JSONError(w http.ResponseWriter, r *http.Request, status int, message string) {
	weberr.JSONError(w, r, status, message)
}

// JSONErrorErr is JSONError plus the underlying cause logged (slog attr
// "err") on 5xx; client-facing message unchanged. See weberr.JSONErrorErr.
func JSONErrorErr(w http.ResponseWriter, r *http.Request, status int, message string, err error) {
	weberr.JSONErrorErr(w, r, status, message, err)
}

// HTMLResponse sends a success HTML fragment with the given status code.
func HTMLResponse(w http.ResponseWriter, status int, body string) {
	weberr.HTMLResponse(w, status, body)
}

// HTMLResponseMessage sends an HTML error fragment carrying a user-visible
// message. Logs 5xx errors with request context.
func HTMLResponseMessage(w http.ResponseWriter, r *http.Request, status int, message string) {
	weberr.HTMLResponseMessage(w, r, status, message)
}

// HTMLResponseMessageBody renders the error fragment string for callers that
// set their own status and headers.
func HTMLResponseMessageBody(message string) string {
	return weberr.ErrorFragment(message)
}

// HTMLResponseDeleted sends the canonical delete-success response: 200 with
// an empty body, which HTMX's hx-swap="outerHTML" turns into row removal.
func HTMLResponseDeleted(w http.ResponseWriter) {
	weberr.HTMLResponseDeleted(w)
}

// HTMLResponseNoBody sends an HTML status response with no body.
func HTMLResponseNoBody(w http.ResponseWriter, status int) {
	weberr.HTMLResponseNoBody(w, status)
}

// HTMLServerError logs and sends a bare 500 with no body.
func HTMLServerError(w http.ResponseWriter, r *http.Request) {
	weberr.HTMLServerError(w, r)
}

// JSONSuccess sends a 200 JSON response with {"success": true} plus the
// given fields (e.g. "message"). Used by the JSON API endpoints.
func JSONSuccess(w http.ResponseWriter, fields map[string]interface{}) {
	if fields == nil {
		fields = map[string]interface{}{}
	}
	fields["success"] = true
	weberr.JSONResponse(w, http.StatusOK, fields)
}
