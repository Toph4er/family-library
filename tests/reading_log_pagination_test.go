// Package tests provides integration and unit tests for the library backend.
package tests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/api"
)

// --- E4: /reading-log pagination ------------------------------------------
//
// RenderReadingLogPage paginates with the shared page/per_page pattern:
//   - page defaults to 1; non-positive/garbage values fall back to 1
//   - per_page defaults to 20; only 1..100 is accepted, else the default
//   - page beyond the last page clamps down to the last page
//   - rows come back via LIMIT ? OFFSET ? ordered by rl.read_at DESC, rl.id DESC
//
// These tests drive the full router (page + auth guard) with a real session
// cookie, so they pin the query wiring and the rendered pagination footer.

// seedReadingLogs creates one book and n reading logs with distinct reader
// names and read_at values, Reader-01 .. Reader-NN in ascending read_at order
// (so DESC order is Reader-NN first).
func seedReadingLogs(t *testing.T, env *testEnv, n int) {
	t.Helper()
	seedBook(t, env, "Pagination Probe Book", "Probe Author")
	for i := 1; i <= n; i++ {
		_, err := env.db.Exec(`INSERT INTO reading_logs (book_id, reader_name, read_at, entire_book, start_page, end_page, total_pages)
			VALUES ((SELECT id FROM books WHERE title = ?), ?, printf('2024-01-%02d 10:00:00', ?), 1, 1, 100, 100)`,
			"Pagination Probe Book", fmt.Sprintf("Reader-%02d", i), i, i)
		if err != nil {
			t.Fatalf("insert reading log %d: %v", i, err)
		}
	}
}

func TestReadingLogPagination(t *testing.T) {
	env := setupTestEnv(t)
	seedReadingLogs(t, env, 25)

	router := api.NewRouter(env.db, env.auth, &api.RouterConfig{Templates: newTemplates(t)})
	cookie := loginAndGetCookie(t, env)

	get := func(path string) (int, string) {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Cookie", cookie)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	// present pins that exactly one reader name in the list shows on the page
	// and every other reader count is zero — i.e. LIMIT/OFFSET selected the
	// right window and nothing bled across pages.
	present := func(t *testing.T, body string, want []int) {
		t.Helper()
		wantSet := map[int]bool{}
		for _, w := range want {
			wantSet[w] = true
		}
		for i := 1; i <= 25; i++ {
			n := strings.Count(body, fmt.Sprintf("Reader-%02d", i))
			if wantSet[i] && n != 1 {
				t.Errorf("Reader-%02d: expected exactly 1 occurrence, got %d", i, n)
			}
			if !wantSet[i] && n != 0 {
				t.Errorf("Reader-%02d: expected 0 occurrences, got %d", i, n)
			}
		}
	}

	page := func(query string, footer string, rows []int) func(*testing.T) {
		return func(t *testing.T) {
			code, body := get(query)
			if code != http.StatusOK {
				t.Fatalf("GET %s: expected 200, got %d\nbody excerpt: %s", query, code, excerpt(body))
			}
			if footer != "" && !strings.Contains(body, footer) {
				t.Errorf("GET %s: expected pagination footer %q\nbody excerpt: %s",
					query, footer, excerpt(body))
			}
			if footer == "" && strings.Contains(body, "Showing ") {
				t.Errorf("GET %s: single-page result should render no pagination footer", query)
			}
			present(t, body, rows)
		}
	}

	// 25 logs, ordering read_at DESC → page 1 = Reader-25..16, page 2 = 15..6,
	// page 3 = 5..1.
	tests := []struct {
		name   string
		query  string
		footer string
		rows   []int
	}{
		{"page1 default", "/reading-log", "Showing 1-20 of 25 results", seqRange(25, 6)},
		{"page1 explicit", "/reading-log?page=1&per_page=10", "Showing 1-10 of 25 results", seqRange(25, 16)},
		{"page2", "/reading-log?page=2&per_page=10", "Showing 11-20 of 25 results", seqRange(15, 6)},
		{"page3 last", "/reading-log?page=3&per_page=10", "Showing 21-25 of 25 results", seqRange(5, 1)},
		// Clamping.
		{"page=0 falls back to 1", "/reading-log?page=0&per_page=10", "Showing 1-10 of 25 results", seqRange(25, 16)},
		{"page=gARBAGE falls back to 1", "/reading-log?page=xyz&per_page=10", "Showing 1-10 of 25 results", seqRange(25, 16)},
		{"page beyond last clamps", "/reading-log?page=99&per_page=10", "Showing 21-25 of 25 results", seqRange(5, 1)},
		{"per_page=0 falls back to default 20", "/reading-log?page=1&per_page=0", "Showing 1-20 of 25 results", seqRange(25, 6)},
		{"per_page=101 clamps to default", "/reading-log?page=1&per_page=101", "Showing 1-20 of 25 results", seqRange(25, 6)},
		{"per_page=100 accepted (max)", "/reading-log?page=1&per_page=100", "", seqRange(25, 1)}, // single page → footer hidden (TotalPages==1)
		{"per_page=negative falls back", "/reading-log?page=1&per_page=-5", "Showing 1-20 of 25 results", seqRange(25, 6)},
	}
	for _, tc := range tests {
		t.Run(tc.name, page(tc.query, tc.footer, tc.rows))
	}
}

// seqRange returns [hi, hi-1, ..., lo] — the reader indices shown on a page,
// in DESC read_at order.
func seqRange(hi, lo int) []int {
	out := make([]int, 0, hi-lo+1)
	for i := hi; i >= lo; i-- {
		out = append(out, i)
	}
	return out
}

func excerpt(s string) string {
	if len(s) > 300 {
		return s[:300] + "..."
	}
	return s
}
