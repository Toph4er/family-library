// Package webtpl holds the shared HTML template machinery: the template
// function map and the per-page template loader. Leaf package used by both
// cmd/library (production wiring) and the integration tests, so the funcs
// available to templates cannot drift between the two.
package webtpl

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

// FuncMap returns the custom template functions available to all page
// templates (in addition to html/template's builtins).
func FuncMap() template.FuncMap {
	return template.FuncMap{
		"formatTime": func(s string, tzName string) string {
			if tzName == "" {
				tzName = "America/New_York"
			}
			loc, err := time.LoadLocation(tzName)
			if err != nil {
				return s
			}
			// Try space-separated format first
			t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.UTC)
			if err != nil {
				// Try ISO 8601 with Z suffix (e.g. 2026-07-14T20:37:00Z)
				t, err = time.Parse("2006-01-02T15:04:05Z", s)
				if err != nil {
					// Try ISO 8601 without Z
					t, err = time.Parse("2006-01-02T15:04:05", s)
					if err != nil {
						return s
					}
				}
			}
			return t.In(loc).Format("Jan 2, 2006 at 3:04 PM")
		},
		"formatISBN": func(isbn interface{}) string {
			var s string
			switch v := isbn.(type) {
			case string:
				s = v
			case *string:
				if v == nil {
					return ""
				}
				s = *v
			default:
				return fmt.Sprintf("%v", isbn)
			}
			// Format ISBN-13 with dashes: XXX-X-XX-XXXXX-X-X
			if len(s) == 13 {
				return fmt.Sprintf("%s-%s-%s-%s-%s-%s",
					s[0:3], s[3:4], s[4:6], s[6:11], s[11:12], s[12:13])
			}
			return s
		},
		// --- Sequence helpers ---
		"seq": func(start, end int) []int {
			var s []int
			for i := start; i <= end; i++ {
				s = append(s, i)
			}
			return s
		},
		"sub": func(a, b int) int {
			return a - b
		},
		"add": func(a, b int) int {
			return a + b
		},
		// --- String helpers ---
		"join": func(sep string, parts []string) string {
			return strings.Join(parts, sep)
		},
		"split": func(s interface{}) []string {
			var str string
			switch v := s.(type) {
			case string:
				str = v
			case *string:
				if v == nil {
					return []string{}
				}
				str = *v
			default:
				return []string{}
			}
			if str == "" {
				return []string{}
			}
			// Try JSON array first
			var result []string
			if err := json.Unmarshal([]byte(str), &result); err == nil {
				return result
			}
			// Fall back to comma-separated
			parts := strings.Split(str, ",")
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
			return parts
		},
		// --- Comparison helpers ---
		"eq": func(a, b interface{}) bool {
			return fmt.Sprintf("%v", a) == fmt.Sprintf("%v", b)
		},
		"gt": func(a, b int) bool {
			return a > b
		},
		"lt": func(a, b int) bool {
			return a < b
		},
		"le": func(a, b int) bool {
			return a <= b
		},
		// --- Map helpers ---
		"dict": func(args ...interface{}) (map[string]interface{}, error) {
			if len(args)%2 != 0 {
				return nil, fmt.Errorf("dict expects an even number of arguments, got %d", len(args))
			}
			result := make(map[string]interface{}, len(args)/2)
			for i := 0; i < len(args); i += 2 {
				key, ok := args[i].(string)
				if !ok {
					return nil, fmt.Errorf("dict keys must be strings, got %T", args[i])
				}
				result[key] = args[i+1]
			}
			return result, nil
		},
		// --- Humanize setting keys for display ---
		"humanizeKey": func(key string) string {
			parts := strings.Split(key, "_")
			for i, p := range parts {
				if len(p) > 0 {
					parts[i] = strings.ToUpper(p[:1]) + p[1:]
				}
			}
			return strings.Join(parts, " ")
		},
		// --- Guest visibility fields in a consistent order ---
		"guestVisibilityFields": func() []string {
			return []string{
				"title", "subtitle", "authors", "illustrators",
				"publisher", "publication_year", "page_count", "quantity", "book_type",
				"reading_levels", "genres", "themes", "awards",
				"gift_from", "gift_relationship", "child_rating", "read_count",
				"cover_image_url", "cover_source",
				"isbn", "condition", "location", "notes",
				"date_received", "last_read_date",
			}
		}}
}

// loadTemplates parses each page template in isolation so that {{define}}
// blocks (e.g. "content", "title") do not leak across pages.
// It returns a map keyed by page name (e.g. "login", "wishlist") where each
// value is an independently parsed *template.Template that includes base.html,
// the page's own HTML file, and all shared partials.
func LoadTemplates(dir string) (map[string]*template.Template, error) {
	funcMap := FuncMap()

	// Collect all page templates (exclude base.html which is shared)
	pageFiles, err := filepath.Glob(filepath.Join(dir, "*.html"))
	if err != nil {
		return nil, fmt.Errorf("glob page templates: %w", err)
	}

	// Collect all partial templates
	partialFiles, err := filepath.Glob(filepath.Join(dir, "partials", "*.html"))
	if err != nil {
		return nil, fmt.Errorf("glob partial templates: %w", err)
	}

	// base.html is the shared layout — every page needs it
	baseFile := filepath.Join(dir, "base.html")

	templates := make(map[string]*template.Template)

	for _, pageFile := range pageFiles {
		// Skip base.html — it's the shared layout, not a page
		if pageFile == baseFile {
			continue
		}

		// Derive the page key from the filename (e.g. "login.html" → "login")
		pageName := strings.TrimSuffix(filepath.Base(pageFile), ".html")

		// Build the file list for this page: base + page + partials
		files := append([]string{baseFile, pageFile}, partialFiles...)

		tmpl, err := template.New("").Funcs(funcMap).ParseFiles(files...)
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", pageName, err)
		}

		templates[pageName] = tmpl
	}

	if len(templates) == 0 {
		return nil, fmt.Errorf("no page templates found in %s", dir)
	}

	return templates, nil
}

// LoadFragments parses the HTMX fragment templates (partials/*.html) into a
// standalone template set with the production FuncMap. Handlers that render
// modal/form fragments execute these instead of hand-building HTML with
// fmt.Sprintf + template.HTMLEscapeString (Batch D5). Fragments are parsed
// WITHOUT base.html - they are swapped into #modal-target by HTMX.
func LoadFragments(dir string) (*template.Template, error) {
	pattern := filepath.Join(dir, "partials", "*.html")
	files, err := filepath.Glob(pattern)
	if err != nil {
		return nil, fmt.Errorf("glob fragment templates: %w", err)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no fragment templates found in %s", pattern)
	}
	return template.New("").Funcs(FuncMap()).ParseFiles(files...)
}

// SettingString reads a single settings value, returning fallback when the
// key is missing, empty, or the query fails. Single settings accessor for
// read paths that cannot import the repository package (import-cycle
// constraint: repository -> handlers/pages -> repository is not allowed);
// the repository SettingsRepository uses the same SQL shape.
func SettingString(ctx context.Context, db *sql.DB, key, fallback string) string {
	if db == nil {
		return fallback
	}
	var val string
	err := db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&val)
	if err != nil || val == "" {
		return fallback
	}
	return val
}

// SettingGuestVisibility decodes the default_guest_visibility blob. Returns
// nil when the setting is missing, empty, or malformed (show-all convention).
func SettingGuestVisibility(ctx context.Context, db *sql.DB) map[string]bool {
	if db == nil {
		return nil
	}
	var value string
	if err := db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'default_guest_visibility'").Scan(&value); err != nil || value == "" {
		return nil
	}
	var vis map[string]bool
	if err := json.Unmarshal([]byte(value), &vis); err != nil {
		return nil
	}
	return vis
}

// RenderFragment executes the named template definition with data, writing
// HTML with the shared production FuncMap. Single fragment-render path for
// the HTMX row/modal handlers (D8) so wishlist rows, reading-log fragments,
// and future partials cannot drift in escaping or func availability.
func RenderFragment(w http.ResponseWriter, tmpl *template.Template, name string, data interface{}) error {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	return tmpl.ExecuteTemplate(w, name, data)
}
