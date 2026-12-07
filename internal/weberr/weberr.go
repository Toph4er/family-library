// Package weberr is the canonical HTTP response/error surface for the app.
//
// Both internal/handlers and internal/handlers/pages write HTML fragments and
// JSON errors; this leaf package gives them ONE implementation so status
// codes, content types, and 5xx logging cannot drift apart again. The
// handlers package re-exports these functions under their historical names
// (handlers.JSONResponse, handlers.HTMLResponseMessage, ...); pages uses them
// directly. Do not hand-roll w.WriteHeader + error-fragment writes or call
// http.Error in handlers.
//
//   - HTMLResponse: success HTML fragments (modal forms, row updates).
//   - HTMLResponseMessage: 4xx/5xx HTML fragment carrying a user-visible message.
//   - HTMLResponseDeleted: 200 empty body for hx-swap="outerHTML" row deletes.
//   - HTMLResponseNoBody: status-only HTML response (e.g. after HX-Redirect).
//   - HTMLServerError: log + 500 with no body (HTMX ignores 4xx/5xx bodies).
//   - JSONResponse / JSONError: the JSON API variants. JSONErrorErr attaches
//     the underlying cause (slog attr "err") to the 5xx log line.
package weberr

import (
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
)

// JSONResponse sends a JSON response with the given status code and data.
func JSONResponse(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// JSONError sends a JSON error response. Logs 5xx errors with request context.
func JSONError(w http.ResponseWriter, r *http.Request, status int, message string) {
	logServerError(r, status, message)
	JSONResponse(w, status, map[string]interface{}{
		"success": false,
		"error":   message,
	})
}

// JSONErrorErr is JSONError with the underlying cause attached to the 5xx log
// line as slog attr "err". Use it wherever an internal error is the terminal
// reason for a 500, so the server log keeps a trail; the client still
// receives only the generic message — internal details must never cross the
// response boundary.
func JSONErrorErr(w http.ResponseWriter, r *http.Request, status int, message string, err error) {
	if status >= 500 {
		slog.Error("server error", "method", r.Method, "path", r.URL.Path, "status", status,
			"message", message, "err", err)
	}
	JSONResponse(w, status, map[string]interface{}{
		"success": false,
		"error":   message,
	})
}

// HTMLResponse sends a success HTML fragment with the given status code.
func HTMLResponse(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// HTMLResponseMessage sends an HTML error fragment carrying a user-visible
// message (rendered for display via the request's hx-target). Logs 5xx with
// request context.
func HTMLResponseMessage(w http.ResponseWriter, r *http.Request, status int, message string) {
	logServerError(r, status, message)
	HTMLResponse(w, status, ErrorFragment(message))
}

// ErrorFragment renders the styled HTML error div used by
// HTMLResponseMessage. Exposed for callers that set their own status and
// headers and only need the fragment body.
func ErrorFragment(message string) string {
	return "<div class=\"p-3 rounded-lg bg-error/10 border border-error/20 text-error text-sm\" role=\"alert\">" + template.HTMLEscapeString(message) + "</div>"
}

// HTMLResponseDeleted sends the canonical delete-success response: 200 with
// an empty body, which HTMX's hx-swap="outerHTML" turns into row removal.
func HTMLResponseDeleted(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
}

// HTMLResponseNoBody sends an HTML status response with no body. Used for
// mutations that redirect the client (e.g. after setting HX-Redirect).
func HTMLResponseNoBody(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
}

// HTMLServerError logs and sends a bare 500 with no body. HTMX only cares
// about the status code — the body is ignored unless the swap options render
// it. Prefer HTMLResponseMessage when the client displays the message.
func HTMLServerError(w http.ResponseWriter, r *http.Request) {
	logServerError(r, http.StatusInternalServerError, "")
	w.WriteHeader(http.StatusInternalServerError)
}

// logServerError records 5xx failures with request context.
func logServerError(r *http.Request, status int, message string) {
	if status >= 500 {
		slog.Error("server error", "method", r.Method, "path", r.URL.Path, "status", status, "message", message)
	}
}
