package handlers

import (
	"database/sql"
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gorilla/sessions"

	pages "github.com/Toph4er/family-library/internal/handlers/pages"
	"github.com/Toph4er/family-library/internal/models"
	"github.com/Toph4er/family-library/internal/repository"
	"github.com/Toph4er/family-library/internal/validation"
)

// --- HTMX HTML Handlers ---

// HTMLBookSelectorHandler returns a modal HTML fragment listing books for logging a reading session.
// GET /reading-logs/book-selector?q=<search>
// When q is present, uses FTS5 to search book titles and returns only the
// book-list fragment (for the #book-list innerHTML swap inside the modal).
// Otherwise lists the first 50 books alphabetically inside the full modal.
func HTMLBookSelectorHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := strings.TrimSpace(r.URL.Query().Get("q"))

		var rows *sql.Rows
		var err error
		if q != "" {
			rows, err = db.Query(
				"SELECT books.id, books.title FROM books_fts JOIN books ON books_fts.rowid = books.id WHERE books_fts MATCH ? ORDER BY books.title ASC LIMIT 50",
				pages.SafeFTS5Query(q),
			)
		} else {
			rows, err = db.Query("SELECT id, title FROM books ORDER BY title ASC LIMIT 50")
		}
		if err != nil {
			HTMLServerError(w, r)
			return
		}
		defer rows.Close()

		var books []readingLogBookOption
		for rows.Next() {
			var id int64
			var title string
			if err := rows.Scan(&id, &title); err != nil {
				continue
			}
			books = append(books, readingLogBookOption{ID: id, Title: title})
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		data := readingLogSelectorData{Books: books, Query: q}
		name := "partials/reading-log-selector"
		if q != "" {
			// Search from within the modal: HTMX swaps this into #book-list
			// (innerHTML), so return only the book-list items - not the full
			// modal, which would nest a duplicate modal inside the book list.
			// CSP-safe (v1.0.5): no hx-on:click. The base.html delegated click
			// handler binds [data-book-id] items in #book-list to openLogForm().
			name = "partials/reading-log-book-list"
		}
		if err := fragmentTemplate("reading-log-selector").ExecuteTemplate(w, name, data); err != nil {
			HTMLServerError(w, r)
		}
	}
}

// readingLogBookOption is one entry of the selector book list.
type readingLogBookOption struct {
	ID    int64
	Title string
}

// readingLogSelectorData feeds the book-selector modal partial. When Books is
// empty, the template shows the empty-state message (the Query value selects
// the search-empty vs library-empty wording).
type readingLogSelectorData struct {
	Books []readingLogBookOption
	Query string
}

// HTMLReadingLogFormHandler returns a modal HTML fragment for adding/editing a reading log entry.
func HTMLReadingLogFormHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		bookIDStr := chi.URLParam(r, "book_id")
		if bookIDStr == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Book ID is required")))
			return
		}

		bookID, err := strconv.ParseInt(bookIDStr, 10, 64)
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid book ID")))
			return
		}

		// Load book title, page count, and source
		var book models.Book
		err = db.QueryRow("SELECT id, title, page_count, COALESCE(source, 'collection') FROM books WHERE id = ?", bookID).Scan(&book.ID, &book.Title, &book.PageCount, &book.Source)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			HTMLServerError(w, r)
			return
		}

		// Determine initial mode: external if book source is 'external'
		isExternal := book.Source == "external"

		readers, err := loadReadingLogReaders(db)
		if err != nil {
			HTMLServerError(w, r)
			return
		}

		// Load user timezone for the datetime-local default
		tz := loadReadingLogTZ(db)

		maxPage := 0
		endPagePlaceholder := ""
		if book.PageCount != nil && *book.PageCount > 0 {
			maxPage = *book.PageCount
			endPagePlaceholder = strconv.Itoa(*book.PageCount)
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := fragmentTemplate("reading-log-form").ExecuteTemplate(w, "partials/reading-log-form", readingLogFormData{
			BookID:             bookIDStr,
			BookTitle:          book.Title,
			IsExternal:         isExternal,
			MaxPage:            maxPage,
			EndPagePlaceholder: endPagePlaceholder,
			Readers:            readers,
			ReadAtValue:        time.Now().In(tz).Format("2006-01-02T15:04"),
		}); err != nil {
			HTMLServerError(w, r)
		}
	}
}

// readerOption is one entry of the reader dropdown.
type readerOption struct {
	Name     string
	Relation string
}

// loadReadingLogReaders loads the family-member options for the reader dropdown.
func loadReadingLogReaders(db *sql.DB) ([]readerOption, error) {
	fmRows, err := db.Query("SELECT id, name, relation FROM family_members ORDER BY name ASC")
	if err != nil {
		return nil, err
	}
	defer fmRows.Close()

	var readers []readerOption
	for fmRows.Next() {
		var id int64
		var name, relation string
		if err := fmRows.Scan(&id, &name, &relation); err == nil {
			readers = append(readers, readerOption{Name: name, Relation: relation})
		}
	}
	return readers, fmRows.Err()
}

// loadReadingLogTZ loads the configured user timezone (defaults to America/New_York).
func loadReadingLogTZ(db *sql.DB) *time.Location {
	var userTZ string
	if err := db.QueryRow("SELECT value FROM settings WHERE key = ?", "user_timezone").Scan(&userTZ); err != nil || userTZ == "" {
		userTZ = "America/New_York"
	}
	tz, tzErr := time.LoadLocation(userTZ)
	if tzErr != nil {
		return time.Local
	}
	return tz
}

// readingLogFormData feeds the new reading-log modal partial.
type readingLogFormData struct {
	BookID             string
	BookTitle          string
	IsExternal         bool
	MaxPage            int
	EndPagePlaceholder string
	Readers            []readerOption
	ReadAtValue        string
}

// HTMLCreateReadingLogHandler creates a reading log entry via HTMX form POST.
func HTMLCreateReadingLogHandler(db *sql.DB, readingLogRepo repository.ReadingLogRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid request")))
			return
		}

		// Check if this is an external book
		var err error
		externalTitle := strings.TrimSpace(r.FormValue("external_title"))
		externalAuthor := strings.TrimSpace(r.FormValue("external_author"))
		externalLocation := strings.TrimSpace(r.FormValue("external_location"))

		var bookID int64
		if externalTitle != "" {
			// Create a new external book
			err = db.QueryRow(
				"INSERT INTO books (title, authors, location, source) VALUES (?, ?, ?, 'external') RETURNING id",
				externalTitle, externalAuthor, externalLocation,
			).Scan(&bookID)
			if err != nil {
				HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to create external book")
				return
			}

			// The FTS index is maintained automatically by the books_fts_ai
			// trigger (migrations/00017_books_fts_triggers.sql); no manual
			// books_fts write is needed here.
		} else {
			// Use the existing book_id from the form
			bookIDStr := strings.TrimSpace(r.FormValue("book_id"))
			bookID, err = strconv.ParseInt(bookIDStr, 10, 64)
			if err != nil || bookID == 0 {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid book ID")))
				return
			}
		}

		// Handle reader name: use manual input if "other" was selected, otherwise use select value
		readerName := strings.TrimSpace(r.FormValue("reader_name"))
		if readerName == "other" {
			readerName = strings.TrimSpace(r.FormValue("reader_name_manual"))
		}
		if readerName == "" {
			var errs validation.Errors
			errs.Required("reader_name", "")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody(errs.First())))
			return
		}

		// Parse start/end pages
		var startPage, endPage *int
		if sp := strings.TrimSpace(r.FormValue("start_page")); sp != "" {
			v, err := strconv.Atoi(sp)
			if err == nil && v > 0 {
				startPage = &v
			}
		}
		if ep := strings.TrimSpace(r.FormValue("end_page")); ep != "" {
			v, err := strconv.Atoi(ep)
			if err == nil && v > 0 {
				endPage = &v
			}
		}

		entireBook := r.FormValue("entire_book") == "true"
		if entireBook {
			// If entire book, clear page numbers
			startPage = nil
			endPage = nil
		}

		// Calculate total pages
		totalPages := 0
		if startPage != nil && endPage != nil {
			totalPages = *endPage - *startPage + 1
			if totalPages < 0 {
				totalPages = 0
			}
		}

		// Parse read_at — datetime-local inputs are always in the user's local time.
		// We parse them as local time, then convert to UTC for storage.
		readAt := strings.TrimSpace(r.FormValue("read_at"))
		if readAt != "" {
			// datetime-local format: 2006-01-02T15:04
			t, err := time.ParseInLocation("2006-01-02T15:04", readAt, time.Local)
			if err != nil {
				// Try full format: 2006-01-02 15:04:05
				t, err = time.ParseInLocation("2006-01-02 15:04:05", readAt, time.Local)
				if err != nil {
					readAt = time.Now().UTC().Format("2006-01-02 15:04:05")
				} else {
					readAt = t.UTC().Format("2006-01-02 15:04:05")
				}
			} else {
				readAt = t.UTC().Format("2006-01-02 15:04:05")
			}
		} else {
			readAt = time.Now().UTC().Format("2006-01-02 15:04:05")
		}

		notes := strings.TrimSpace(r.FormValue("notes"))
		var notesPtr *string
		if notes != "" {
			notesPtr = &notes
		}

		_, err = readingLogRepo.Create(r.Context(), &models.ReadingLog{
			BookID:     bookID,
			StartPage:  startPage,
			EndPage:    endPage,
			TotalPages: totalPages,
			EntireBook: entireBook,
			ReadAt:     readAt,
			ReaderName: readerName,
			Notes:      notesPtr,
		})
		if err != nil {
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to create reading log entry")
			return
		}

		w.Header().Set("HX-Redirect", "/reading-log")
		HTMLResponseNoBody(w, http.StatusOK)
	}
}

// HTMLDeleteReadingLogHandler deletes a reading log entry via HTMX DELETE.
func HTMLDeleteReadingLogHandler(readingLogRepo repository.ReadingLogRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid ID")))
			return
		}

		if err := readingLogRepo.Delete(r.Context(), id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(HTMLResponseMessageBody("Reading log entry not found")))
				return
			}
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to delete reading log entry")
			return
		}

		// Empty 200 body: hx-swap="outerHTML" on the row turns this into removal.
		HTMLResponseDeleted(w)
	}
}

// HTMLReadingLogEditFormHandler returns a modal HTML fragment for editing a reading log entry.
// GET /reading-logs/:id/edit-form
func HTMLReadingLogEditFormHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid ID")))
			return
		}

		// Load the reading log entry with book info
		var rl models.ReadingLog
		var entireBook int
		err = db.QueryRow(`SELECT rl.id, rl.book_id, rl.start_page, rl.end_page, rl.total_pages, rl.entire_book, rl.read_at, rl.reader_name, rl.notes, rl.created_at, b.title
			FROM reading_logs rl JOIN books b ON b.id = rl.book_id WHERE rl.id = ?`, id).Scan(
			&rl.ID, &rl.BookID, &rl.StartPage, &rl.EndPage, &rl.TotalPages, &entireBook,
			&rl.ReadAt, &rl.ReaderName, &rl.Notes, &rl.CreatedAt, &rl.BookTitle,
		)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			HTMLServerError(w, r)
			return
		}
		rl.EntireBook = entireBook != 0

		readers, err := loadReadingLogReaders(db)
		if err != nil {
			HTMLServerError(w, r)
			return
		}

		tz := loadReadingLogTZ(db)

		// Convert stored UTC time to user's local time for the datetime-local input
		localReadAt := ""
		if rl.ReadAt != "" {
			t, err := time.Parse("2006-01-02 15:04:05", rl.ReadAt)
			if err == nil {
				localReadAt = t.In(tz).Format("2006-01-02T15:04")
			}
		}

		startPageVal := ""
		if rl.StartPage != nil {
			startPageVal = strconv.Itoa(*rl.StartPage)
		}
		endPageVal := ""
		if rl.EndPage != nil {
			endPageVal = strconv.Itoa(*rl.EndPage)
		}

		endPagePlaceholder := ""
		if rl.TotalPages > 0 {
			endPagePlaceholder = strconv.Itoa(rl.TotalPages)
		}

		// Check if there's a page_count on the book for max validation
		maxPage := 0
		var pageCount *int
		_ = db.QueryRow("SELECT page_count FROM books WHERE id = ?", rl.BookID).Scan(&pageCount)
		if pageCount != nil && *pageCount > 0 {
			maxPage = *pageCount
			if endPagePlaceholder == "" {
				endPagePlaceholder = strconv.Itoa(*pageCount)
			}
		}

		// Re-selection: family-member names map to the matching option; a name
		// that is neither a family member nor "other" is a free-form (manual)
		// name, so it is surfaced in the manual input.
		manualReader := ""
		otherSelected := rl.ReaderName == "other"
		selectedReader := rl.ReaderName
		matched := otherSelected
		for _, rd := range readers {
			if rd.Name == rl.ReaderName {
				matched = true
				break
			}
		}
		if !matched && !otherSelected {
			manualReader = rl.ReaderName
			selectedReader = ""
		}

		notes := ""
		if rl.Notes != nil {
			notes = *rl.Notes
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := fragmentTemplate("reading-log-edit-form").ExecuteTemplate(w, "partials/reading-log-edit-form", readingLogEditFormData{
			LogID:               id,
			BookTitle:           rl.BookTitle,
			StartPage:           startPageVal,
			EndPage:             endPageVal,
			EndPagePlaceholder:  endPagePlaceholder,
			MaxPage:             maxPage,
			EntireBook:          rl.EntireBook,
			ReadAtValue:         localReadAt,
			Readers:             readers,
			SelectedReader:      selectedReader,
			OtherReaderSelected: otherSelected,
			ManualReaderName:    manualReader,
			Notes:               notes,
		}); err != nil {
			HTMLServerError(w, r)
		}
	}
}

// readingLogEditFormData feeds the edit reading-log modal partial.
type readingLogEditFormData struct {
	LogID               int64
	BookTitle           string
	StartPage           string
	EndPage             string
	EndPagePlaceholder  string
	MaxPage             int
	EntireBook          bool
	ReadAtValue         string
	Readers             []readerOption
	SelectedReader      string
	OtherReaderSelected bool
	ManualReaderName    string
	Notes               string
}

// HTMLUpdateReadingLogHandler updates a reading log entry via HTMX form PUT.
// PUT /reading-logs/:id
func HTMLUpdateReadingLogHandler(readingLogRepo repository.ReadingLogRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid ID")))
			return
		}

		if err := r.ParseForm(); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid request")))
			return
		}

		// Handle reader name: use manual input if "other" was selected, otherwise use select value
		readerName := strings.TrimSpace(r.FormValue("reader_name"))
		if readerName == "other" {
			readerName = strings.TrimSpace(r.FormValue("reader_name_manual"))
		}
		if readerName == "" {
			var errs validation.Errors
			errs.Required("reader_name", "")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody(errs.First())))
			return
		}

		// Parse start/end pages
		var startPage, endPage *int
		if sp := strings.TrimSpace(r.FormValue("start_page")); sp != "" {
			v, err := strconv.Atoi(sp)
			if err == nil && v > 0 {
				startPage = &v
			}
		}
		if ep := strings.TrimSpace(r.FormValue("end_page")); ep != "" {
			v, err := strconv.Atoi(ep)
			if err == nil && v > 0 {
				endPage = &v
			}
		}

		entireBook := r.FormValue("entire_book") == "true"
		if entireBook {
			startPage = nil
			endPage = nil
		}

		// Parse read_at — same UTC conversion logic as create
		readAt := strings.TrimSpace(r.FormValue("read_at"))
		if readAt != "" {
			t, err := time.ParseInLocation("2006-01-02T15:04", readAt, time.Local)
			if err != nil {
				t, err = time.ParseInLocation("2006-01-02 15:04:05", readAt, time.Local)
				if err != nil {
					readAt = time.Now().UTC().Format("2006-01-02 15:04:05")
				} else {
					readAt = t.UTC().Format("2006-01-02 15:04:05")
				}
			} else {
				readAt = t.UTC().Format("2006-01-02 15:04:05")
			}
		}

		notes := strings.TrimSpace(r.FormValue("notes"))
		var notesPtr *string
		if notes != "" {
			notesPtr = &notes
		}

		// Apply the update through the repository (total_pages recalculation
		// and gap-filling from the existing row live there).
		eb := entireBook
		input := &models.UpdateReadingLogRequest{
			StartPage:  startPage,
			EndPage:    endPage,
			EntireBook: &eb,
			ReadAt:     &readAt,
			ReaderName: &readerName,
			Notes:      notesPtr,
		}
		if err := readingLogRepo.UpdatePartial(r.Context(), id, input); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(HTMLResponseMessageBody("Reading log entry not found")))
				return
			}
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to update reading log entry")
			return
		}

		// Redirect back to reading log page on success
		w.Header().Set("HX-Redirect", "/reading-log")
		HTMLResponseNoBody(w, http.StatusOK)
	}
}

// --- Page Handlers ---

// RenderReadingLogPage renders the reading log page.
func RenderReadingLogPage(tmpl *template.Template, db *sql.DB, store *sessions.CookieStore, sessionName string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		base := pages.BuildBaseContext(r, store, sessionName, db)
		ctx := pages.PageContext{BaseContext: base}

		if !ctx.IsAuthenticated {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}

		// Load reading logs with book titles
		query := `SELECT rl.id, rl.book_id, b.title, rl.start_page, rl.end_page, rl.total_pages, rl.entire_book, rl.read_at, rl.reader_name, rl.notes, rl.created_at FROM reading_logs rl JOIN books b ON b.id = rl.book_id ORDER BY rl.read_at DESC`
		rows, err := db.Query(query)
		if err != nil {
			HTMLServerError(w, r)
			return
		}
		defer rows.Close()

		logs := make([]models.ReadingLog, 0)
		for rows.Next() {
			var rl models.ReadingLog
			var entireBook int
			err := rows.Scan(&rl.ID, &rl.BookID, &rl.BookTitle, &rl.StartPage, &rl.EndPage, &rl.TotalPages, &entireBook, &rl.ReadAt, &rl.ReaderName, &rl.Notes, &rl.CreatedAt)
			if err != nil {
				HTMLServerError(w, r)
				return
			}
			rl.EntireBook = entireBook != 0
			logs = append(logs, rl)
		}
		if err = rows.Err(); err != nil {
			HTMLServerError(w, r)
			return
		}
		ctx.ReadingLogs = logs

		// Load family members for the "Log Reading" modal
		fmRows, err := db.Query("SELECT id, name, relation FROM family_members ORDER BY name ASC")
		if err != nil {
			HTMLServerError(w, r)
			return
		}
		defer fmRows.Close()

		ctx.FamilyMembers = make([]models.FamilyMember, 0)
		for fmRows.Next() {
			var fm models.FamilyMember
			if err := fmRows.Scan(&fm.ID, &fm.Name, &fm.Relation); err == nil {
				ctx.FamilyMembers = append(ctx.FamilyMembers, fm)
			}
		}

		// Load recent books for quick logging
		bookRows, err := db.Query("SELECT id, title FROM books ORDER BY created_at DESC LIMIT 20")
		if err != nil {
			HTMLServerError(w, r)
			return
		}
		defer bookRows.Close()

		type bookSelect struct {
			ID    int64
			Title string
		}
		books := make([]bookSelect, 0)
		for bookRows.Next() {
			var b bookSelect
			if err := bookRows.Scan(&b.ID, &b.Title); err == nil {
				books = append(books, b)
			}
		}
		ctx.RecentBooks = books

		pages.RenderPage(w, r, tmpl, "reading-log.html", ctx)
	}
}
