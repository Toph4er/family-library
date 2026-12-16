package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
)

// TestSecurityHeadersCSP_Tightened pins M6: the CSP must NOT contain
// 'unsafe-eval' (no script may need eval — Alpine was removed in v1.0.5), and
// connect-src must be 'self' only (the app makes no cross-origin fetches),
// while still carrying a per-request nonce and the CDN script origins.
func TestSecurityHeadersCSP_Tightened(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	h := GenerateCSPNonce(SecurityHeaders(next))

	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	csp := rec.Header().Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("missing Content-Security-Policy header")
	}

	// M6: unsafe-eval must be gone.
	if strings.Contains(csp, "unsafe-eval") {
		t.Errorf("CSP must not contain 'unsafe-eval': %s", csp)
	}
	// M6: connect-src must be 'self' only (no CDN hosts).
	if !strings.Contains(csp, "connect-src 'self'") {
		t.Errorf("connect-src should be 'self' only: %s", csp)
	}
	if strings.Contains(csp, "connect-src 'self' http") {
		t.Errorf("connect-src must not include CDN hosts: %s", csp)
	}
	// script-src must still allow the CDN origins (HTMX/qrcode; jsdelivr is
	// retained after Alpine's removal — tightening CSP is a separate call) and
	// carry a per-request nonce for inline scripts.
	if !strings.Contains(csp, "https://cdn.jsdelivr.net") || !strings.Contains(csp, "https://unpkg.com") {
		t.Errorf("script-src must allow the CDN origins: %s", csp)
	}
	if !strings.Contains(csp, "nonce-") {
		t.Errorf("script-src must carry a per-request nonce: %s", csp)
	}
	// Sanity: the other hardening directives are still present.
	for _, want := range []string{
		"default-src 'self'",
		"frame-ancestors 'none'",
		"base-uri 'self'",
		"form-action 'self'",
	} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP missing directive %q: %s", want, csp)
		}
	}
}

// TestSecurityHeaders_OtherHeaders pins the non-CSP security headers so they
// are not accidentally dropped while editing the CSP block.
func TestSecurityHeaders_OtherHeaders(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	h := GenerateCSPNonce(SecurityHeaders(next))

	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	wantHeaders := map[string]string{
		"X-Content-Type-Options":     "nosniff",
		"X-Frame-Options":            "DENY",
		"Referrer-Policy":            "strict-origin-when-cross-origin",
		"Cross-Origin-Opener-Policy": "same-origin",
	}
	for header, want := range wantHeaders {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("header %s = %q, want %q", header, got, want)
		}
	}
	if rec.Header().Get("Strict-Transport-Security") == "" {
		t.Error("missing Strict-Transport-Security header")
	}
}

// TestSecurityHeaders_CacheControlNoStore pins the non-static cache policy:
// app responses (pages, JSON, fragments) carry Cache-Control: no-store so
// browsers/proxies never persist session-bearing responses. The /static
// route handler overwrites the header with its own freshness policy after
// this middleware runs (pinned in internal/api/router_test.go).
func TestSecurityHeaders_CacheControlNoStore(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	h := SecurityHeaders(next)

	for _, path := range []string{"/", "/login", "/books", "/api/v1/books"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("GET %s: Cache-Control = %q, want %q", path, cc, "no-store")
		}
	}
}

// TestRequestLoggerIncludesRequestID pins A5: RequestLogger must log the
// chi RequestID. The old code read r.Context().Value("request.id"), which
// never matches chi's untyped context key, so the field was always nil.
func TestRequestLoggerIncludesRequestID(t *testing.T) {
	// Capture slog records emitted while serving the request.
	var got []any
	handler := captureHandler{onRecord: func(as []any) { got = as }}
	prev := slog.Default()
	slog.SetDefault(slog.New(&handler))
	defer slog.SetDefault(prev)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	h := chimiddleware.RequestID(RequestLogger(next))

	req := httptest.NewRequest("GET", "/books", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	// scan attrs: "request_id" followed by value
	for i := 0; i+1 < len(got); i++ {
		if k, ok := got[i].(string); ok && k == "request_id" {
			v, ok := got[i+1].(slog.Value)
			if !ok || v.String() == "" || v.Kind() != slog.KindString {
				t.Fatalf("request_id attr present but empty/nil: %#v", got[i+1])
			}
			return
		}
	}
	t.Fatalf("request log record missing request_id attr: %#v", got)
}

// captureHandler is a minimal slog.Handler that flattens attrs and hands the
// full attr list to onRecord for each record.
type captureHandler struct {
	onRecord func([]any)
}

func (c *captureHandler) Enabled(context.Context, slog.Level) bool { return true }
func (c *captureHandler) Handle(_ context.Context, r slog.Record) error {
	as := make([]any, 0, r.NumAttrs()*2)
	r.Attrs(func(a slog.Attr) bool {
		as = append(as, a.Key, a.Value)
		return true
	})
	c.onRecord(as)
	return nil
}
func (c *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c *captureHandler) WithGroup(string) slog.Handler      { return c }

// TestGenerateCSPNonce_SkipsStatic pins E6: /static/* requests do not get a
// nonce (no crypto/rand per asset request); HTML routes still do.
func TestGenerateCSPNonce_SkipsStatic(t *testing.T) {
	var gotStatic, gotHTML string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/static/styles.css":
			gotStatic = GetCSPNonce(r)
		default:
			gotHTML = GetCSPNonce(r)
		}
	})
	h := GenerateCSPNonce(next)

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/static/styles.css", nil))
	if gotStatic != "" {
		t.Errorf("static request should skip the nonce, got %q", gotStatic)
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/books", nil))
	if gotHTML == "" {
		t.Error("HTML request must still carry a nonce")
	}
}
