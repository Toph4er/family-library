package tests

import (
	"context"
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Toph4er/family-library/internal/api"
	"github.com/Toph4er/family-library/internal/repository"
	"github.com/Toph4er/family-library/internal/webtpl"
)

// --- D3: guest visibility has ONE source ----------------------------------
//
// The settings-row default_guest_visibility is the canonical guest
// visibility configuration (the per-book guest_visible_fields column is
// deprecated and no longer read). A Guest session must have the marked
// fields stripped on ALL surfaces that serve book data: the books list
// page, the book detail page, and the JSON /books/search endpoint.

// setGuestVisibility writes the default_guest_visibility settings row the
// way the settings-page UI does — through repository.SettingsRepository,
// which also invalidates the E3 webtpl settings micro-cache. (A raw UPDATE
// here would be an out-of-band write: by design the micro-cache would keep
// serving the old blob until its TTL expires.)
func setGuestVisibility(t *testing.T, env *testEnv, blob string) {
	t.Helper()
	repo := repository.NewSettingsRepository(env.db)
	if err := repo.Set(context.Background(), "default_guest_visibility", blob); err != nil {
		t.Fatalf("set default_guest_visibility: %v", err)
	}
}

const guestVisHideNotesAuthors = `{"title":true,"subtitle":true,"authors":false,"illustrators":true,"publisher":true,"publication_year":true,"page_count":true,"book_type":true,"reading_levels":true,"genres":true,"themes":true,"awards":true,"gift_from":true,"gift_relationship":true,"child_rating":true,"read_count":true,"cover_image_url":true,"cover_source":true,"dewey_decimal_class":true,"description":true,"language":true,"subject_places":true,"subject_people":true,"subject_times":true,"series":true,"age_range":true,"source":true,"isbn":false,"condition":false,"location":false,"notes":false,"date_received":false,"last_read_date":false}`

// newTemplates loads the real page templates with the production func map.
func newTemplates(t *testing.T) map[string]*template.Template {
	t.Helper()
	tmpls, err := webtpl.LoadTemplates("../internal/web")
	if err != nil {
		t.Fatalf("load templates: %v", err)
	}
	return tmpls
}

// TestGuestVisibility_StrippedOnListDetailAndJSONSearch pins the end-to-end
// chain: settings row -> ApplyVisibility -> every book-serving surface.
// With authors and notes hidden, a guest must see neither on the list page,
// the detail page, nor in the JSON search — while the admin does.
func TestGuestVisibility_StrippedOnListDetailAndJSONSearch(t *testing.T) {
	env := setupTestEnv(t)
	seedBook(t, env, "Goodnight Gorilla Notes Probe", "P. Intriguing")
	setGuestVisibility(t, env, guestVisHideNotesAuthors)

	// seedBook only sets title/authors; add the hidden fields the test probes.
	if _, err := env.db.Exec("UPDATE books SET notes = ? WHERE title = ?",
		"secret notes", "Goodnight Gorilla Notes Probe"); err != nil {
		t.Fatal(err)
	}
	var bookID int64
	if err := env.db.QueryRow("SELECT id FROM books WHERE title = ?", "Goodnight Gorilla Notes Probe").Scan(&bookID); err != nil {
		t.Fatal(err)
	}
	idStr := strconv.FormatInt(bookID, 10)

	router := api.NewRouter(env.db, env.auth, &api.RouterConfig{Templates: newTemplates(t)})
	guest := guestLoginAndGetCookie(t, env)
	admin := loginAndGetCookie(t, env)

	get := func(cookie, path string) string {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Cookie", cookie)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: expected 200, got %d: %s", path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	// --- list page ---
	guestList := get(guest, "/books")
	if strings.Contains(guestList, "P. Intriguing") {
		t.Errorf("guest /books leaks hidden authors")
	}
	if strings.Contains(guestList, "secret notes") {
		t.Errorf("guest /books leaks hidden notes")
	}
	if !strings.Contains(guestList, "Goodnight Gorilla Notes Probe") {
		t.Errorf("guest /books should still show the visible title")
	}
	if adminList := get(admin, "/books"); !strings.Contains(adminList, "P. Intriguing") {
		t.Errorf("admin /books must still see authors")
	}

	// --- detail page ---
	guestDetail := get(guest, "/books/"+idStr)
	if strings.Contains(guestDetail, "P. Intriguing") {
		t.Errorf("guest book detail leaks hidden authors")
	}
	if strings.Contains(guestDetail, "secret notes") {
		t.Errorf("guest book detail leaks hidden notes")
	}
	if adminDetail := get(admin, "/books/"+idStr); !strings.Contains(adminDetail, "secret notes") {
		t.Errorf("admin book detail must still see notes")
	}

	// --- JSON search ---
	guestJSON := get(guest, "/books/search?q=gorilla")
	var guestBooks []struct {
		Title   string  `json:"title"`
		Authors *string `json:"authors"`
	}
	if err := json.Unmarshal([]byte(guestJSON), &guestBooks); err != nil {
		t.Fatalf("parse guest search JSON: %v (body=%s)", err, guestJSON)
	}
	if len(guestBooks) == 0 {
		t.Fatalf("guest search returned no books for 'gorilla': %s", guestJSON)
	}
	for _, b := range guestBooks {
		if b.Authors != nil {
			t.Errorf("guest JSON search leaks hidden authors: %v", *b.Authors)
		}
	}

	// The JSON search selects only id/title/authors/source, so authors IS the
	// asserted field here. The admin list/detail assertions above cover the
	// other hidden fields.
	adminJSON := get(admin, "/books/search?q=gorilla")
	var adminBooks []struct {
		Authors *string `json:"authors"`
	}
	if err := json.Unmarshal([]byte(adminJSON), &adminBooks); err != nil {
		t.Fatalf("parse admin search JSON: %v", err)
	}
	if len(adminBooks) == 0 || adminBooks[0].Authors == nil {
		t.Errorf("admin JSON search must still see authors: %s", adminJSON)
	}
}

// TestGuestVisibility_ToggleTakesEffect verifies the settings chain is live:
// flipping the authors checkbox (what the settings UI does) makes authors
// reappear for the guest without a restart.
func TestGuestVisibility_ToggleTakesEffect(t *testing.T) {
	env := setupTestEnv(t)
	seedBook(t, env, "Toggle Probe Book", "T. Oggle")
	setGuestVisibility(t, env, guestVisHideNotesAuthors)
	router := api.NewRouter(env.db, env.auth, &api.RouterConfig{Templates: newTemplates(t)})
	guest := guestLoginAndGetCookie(t, env)

	search := func() string {
		req := httptest.NewRequest("GET", "/books/search?q=toggle", nil)
		req.Header.Set("Cookie", guest)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("guest search: %d %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	if body := search(); strings.Contains(body, "T. Oggle") {
		t.Fatalf("author should be hidden while authors=false: %s", body)
	}

	setGuestVisibility(t, env, `{"title":true,"authors":true,"notes":false}`)
	if body := search(); !strings.Contains(body, "T. Oggle") {
		t.Errorf("author should reappear after toggling authors=true: %s", body)
	}
}
