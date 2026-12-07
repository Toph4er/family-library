// Package tests provides integration and unit tests for the library backend.
package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	pages "github.com/Toph4er/family-library/internal/handlers/pages"
)

// ---------- A2: empty-query search must return exactly one JSON body ----------
//
// pages/books.go BookSearchHandler encoded [] for q=="" but did not return,
// falling through into the FTS query and appending a second JSON document to
// the same response.

func TestBookSearchHandler_EmptyQuerySingleJSONBody(t *testing.T) {
	env := setupTestEnv(t)

	h := pages.BookSearchHandler(env.db)

	for _, q := range []string{"", url.QueryEscape("   "), "%20"} {
		req := httptest.NewRequest("GET", "/books/search?q="+q, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("q=%q: expected 200, got %d: %s", q, rec.Code, rec.Body.String())
		}
		body := rec.Body.String()

		// Must decode as exactly one JSON value — decode with a Decoder and
		// assert there is no second token (the double-encode bug produced
		// "[]\n[]\n").
		dec := json.NewDecoder(strings.NewReader(body))
		var out []json.RawMessage
		if err := dec.Decode(&out); err != nil {
			t.Fatalf("q=%q: body is not valid JSON: %v (%q)", q, err, body)
		}
		if dec.More() {
			t.Fatalf("q=%q: body contains more than one JSON document: %q", q, body)
		}
	}
}
