package pages

import (
	"context"
	"database/sql"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/Toph4er/family-library/internal/weberr"
	"github.com/Toph4er/family-library/internal/webtpl"

	"github.com/go-chi/chi/v5"
	"github.com/gorilla/sessions"

	"github.com/Toph4er/family-library/internal/auth"
	sqldb "github.com/Toph4er/family-library/internal/db"
	"github.com/Toph4er/family-library/internal/models"
)

// RenderBooksPage renders the books listing page (auth required).
// Supports ?q= search parameter for filtering books.
func RenderBooksPage(tmpl *template.Template, db *sql.DB, store *sessions.CookieStore, sessionName string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		base := buildBaseContext(r, store, sessionName, db)
		ctx := pageContext{BaseContext: base}

		if !ctx.IsAuthenticated {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}

		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if q != "" {
			ctx.CurrentQuery = q
		}

		// Pagination params
		page := 1
		perPage := 20
		if p := r.URL.Query().Get("page"); p != "" {
			if v, err := strconv.Atoi(p); err == nil && v > 0 {
				page = v
			}
		}
		if p := r.URL.Query().Get("per_page"); p != "" {
			if v, err := strconv.Atoi(p); err == nil && v > 0 && v <= 100 {
				perPage = v
			}
		}
		offset := (page - 1) * perPage

		// Count query — use FTS5 when searching.
		var total int
		if q != "" {
			err := db.QueryRowContext(
				r.Context(),
				"SELECT COUNT(*) FROM books_fts JOIN books ON books_fts.rowid = books.id WHERE books_fts MATCH ?",
				SafeFTS5Query(q),
			).Scan(&total)
			if err != nil {
				weberr.HTMLServerError(w, r)
				return
			}
		} else {
			err := db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM books").Scan(&total)
			if err != nil {
				weberr.HTMLServerError(w, r)
				return
			}
		}

		totalPages := (total + perPage - 1) / perPage
		if totalPages == 0 {
			totalPages = 1
		}
		// Clamp page to valid range
		if page > totalPages {
			page = totalPages
			offset = (page - 1) * perPage
		}

		startItem := offset + 1
		endItem := offset + perPage
		if endItem > total {
			endItem = total
		}
		if total == 0 {
			startItem = 0
			endItem = 0
		}

		// Data query with LIMIT/OFFSET — use FTS5 when searching.
		var rows *sql.Rows
		var err error
		if q != "" {
			rows, err = db.QueryContext(
				r.Context(),
				"SELECT books.id, books.title, books.authors, books.isbn, books.cover_image_url, books.created_at FROM books_fts JOIN books ON books_fts.rowid = books.id WHERE books_fts MATCH ? ORDER BY books.title ASC LIMIT ? OFFSET ?",
				SafeFTS5Query(q), perPage, offset,
			)
		} else {
			rows, err = db.QueryContext(
				r.Context(),
				"SELECT id, title, authors, isbn, cover_image_url, created_at FROM books ORDER BY title ASC LIMIT ? OFFSET ?",
				perPage, offset,
			)
		}
		if err != nil {
			weberr.HTMLServerError(w, r)
			return
		}
		defer rows.Close()

		books := make([]models.Book, 0)
		for rows.Next() {
			var book models.Book
			var author, isbn, coverImage sql.NullString
			var createdAt string
			if err := rows.Scan(&book.ID, &book.Title, &author, &isbn, &coverImage, &createdAt); err != nil {
				weberr.HTMLServerError(w, r)
				return
			}
			if author.Valid {
				book.Authors = &author.String
			}
			if isbn.Valid {
				book.ISBN = &isbn.String
			}
			if coverImage.Valid {
				book.CoverImageURL = &coverImage.String
			}
			book.CreatedAt = createdAt
			books = append(books, book)
		}
		if err = rows.Err(); err != nil {
			weberr.HTMLServerError(w, r)
			return
		}

		ctx.Books = books
		ctx.TotalResults = total
		ctx.Page = page
		ctx.PerPage = perPage
		ctx.TotalPages = totalPages
		ctx.PaginationStart = startItem
		ctx.PaginationEnd = endItem

		// Apply the admin's guest visibility to guests only: pointer fields
		// the admin marked non-visible are nulled so the templates' {{if}}
		// guards hide them. Admins see the full record (ctx.IsGuest is false).
		if ctx.IsGuest {
			if vis := loadGuestVisibility(r.Context(), db); vis != nil {
				for i := range books {
					books[i].ApplyVisibility(vis)
				}
			}
		}

		renderPage(w, r, tmpl, "books.html", ctx)
	}
}

// RenderBookDetailPage renders the book detail page (auth required).
func RenderBookDetailPage(tmpl *template.Template, db *sql.DB, store *sessions.CookieStore, sessionName string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		base := buildBaseContext(r, store, sessionName, db)
		ctx := pageContext{BaseContext: base}

		// Defense-in-depth: reject unauthenticated requests before querying the DB.
		if !ctx.IsAuthenticated {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}

		id := chi.URLParam(r, "id")

		var book models.Book
		row := db.QueryRowContext(r.Context(), `SELECT `+sqldb.BookColumns+` FROM books WHERE id = ?`, id) // #nosec G202 -- BookColumns is a constant
		b, err := sqldb.ScanBook(row)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		book = *b

		ctx.Book = &book
		// Apply the admin's guest visibility to guests only — pointer fields
		// the admin marked non-visible are nulled so the template's {{if}}
		// guards hide them. Admins see the full record (ctx.IsGuest is false).
		if ctx.IsGuest {
			if vis := loadGuestVisibility(r.Context(), db); vis != nil {
				book.ApplyVisibility(vis)
			}
		}

		renderPage(w, r, tmpl, "book-detail.html", ctx)
	}
}

// RenderBookFormPage renders the add/edit book form as a full page.
func RenderBookFormPage(tmpl *template.Template, db *sql.DB, store *sessions.CookieStore, sessionName string, isEdit bool, bookID int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		base := buildBaseContext(r, store, sessionName, db)
		ctx := pageContext{BaseContext: base}

		if !ctx.IsAuthenticated {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}
		if !ctx.IsAdmin {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}

		var book models.Book
		bookTitle := ""
		cancelURL := "/books"

		if isEdit {
			row := db.QueryRowContext(r.Context(), `SELECT `+sqldb.BookColumns+` FROM books WHERE id = ?`, bookID) // #nosec G202 -- BookColumns is a constant
			b, err := sqldb.ScanBook(row)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			book = *b
			bookTitle = book.Title
			cancelURL = "/books/" + strconv.FormatInt(bookID, 10)
		}

		data := pageContext{
			BaseContext: ctx.BaseContext,
			BookFormContext: BookFormContext{
				BookID:    bookID,
				IsEdit:    isEdit,
				BookTitle: bookTitle,
				CancelURL: cancelURL,
				ActionURL: func() string {
					if isEdit {
						return "/books/" + strconv.FormatInt(bookID, 10) + "/update"
					}
					return "/books/create"
				}(),
				Title:        derefString(&book.Title),
				Subtitle:     derefString(book.Subtitle),
				Authors:      derefString(book.Authors),
				Illustrators: derefString(book.Illustrators),
				ISBN:         derefString(book.ISBN),
				Publisher:    derefString(book.Publisher),
				PublicationYear: func() string {
					if book.PublicationYear != nil {
						return strconv.Itoa(*book.PublicationYear)
					}
					return ""
				}(),
				PageCount: func() string {
					if book.PageCount != nil {
						return strconv.Itoa(*book.PageCount)
					}
					return ""
				}(),
				BookType:          derefString(book.BookType),
				Condition:         derefString(book.Condition),
				Genres:            derefString(book.Genres),
				Themes:            derefString(book.Themes),
				Awards:            derefString(book.Awards),
				ReadingLevels:     derefString(book.ReadingLevels),
				DeweyDecimalClass: derefString(book.DeweyDecimalClass),
				Language:          derefString(book.Language),
				Series:            derefString(book.Series),
				AgeRange:          derefString(book.AgeRange),
				SubjectPlaces:     derefString(book.SubjectPlaces),
				SubjectPeople:     derefString(book.SubjectPeople),
				SubjectTimes:      derefString(book.SubjectTimes),
				Description:       derefString(book.Description),
				GiftFrom:          derefString(book.GiftFrom),
				GiftRelationship:  derefString(book.GiftRelationship),
				DateReceived:      derefString(book.DateReceived),
				Location:          derefString(book.Location),
				CoverImageURL:     derefString(book.CoverImageURL),
				Notes:             derefString(book.Notes),
				ChildRating:       derefInt(book.ChildRating),
				Quantity: func() int {
					if book.Quantity > 0 {
						return book.Quantity
					}
					return 1
				}(),
			},
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := tmpl.ExecuteTemplate(w, "book-form.html", data); err != nil {
			weberr.HTMLServerError(w, r)
		}
	}
}

// loadGuestVisibility reads the admin's default_guest_visibility setting -
// the same blob the settings UI edits under "Guest book visibility". It maps
// each book field to whether it is visible to guests. Returns nil when the
// setting is absent, empty, or malformed, in which case callers leave the
// book unfiltered (show-all convention).
//
// NOTE: pages cannot import internal/repository (repository imports pages
// for SafeFTS5Query), so this reads the settings row directly with the same
// SQL the SettingsRepository uses. The repository wiring lives one layer up
// (api/router.go -> handlers -> repository.SettingsRepository).
func loadGuestVisibility(ctx context.Context, db *sql.DB) map[string]bool {
	return webtpl.SettingGuestVisibility(ctx, db)
}

// isGuestRequest reports whether the request comes from a guest session.
// It checks the auth middleware's context user first, then falls back to the
// session cookie store (this endpoint is reached through RequireAuthHTML,
// which attaches the user to the context - but the fallback keeps the helper
// correct when called without the wrapper, e.g. in tests).
func isGuestRequest(r *http.Request) bool {
	if user := auth.GetUserFromContext(r); user != nil {
		return user.IsGuest
	}
	return false
}

// BookSearchHandler returns a JSON list of books matching the FTS5 search query.
// GET /books/search?q=...
func BookSearchHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			weberr.JSONError(w, r, http.StatusMethodNotAllowed, "method not allowed")
			return
		}

		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if q == "" {
			weberr.JSONResponse(w, http.StatusOK, []models.Book{})
			return
		}

		rows, err := db.QueryContext(
			r.Context(),
			"SELECT books.id, books.title, books.authors, books.source FROM books_fts JOIN books ON books_fts.rowid = books.id WHERE books_fts MATCH ? ORDER BY books.title ASC LIMIT 20",
			SafeFTS5Query(q),
		)
		if err != nil {
			// Cause goes into the log as slog attr "err" (replaces the old
			// hand-rolled log.Printf; weberr is the single 5xx log surface).
			weberr.JSONErrorErr(w, r, http.StatusInternalServerError, "internal server error", err)
			return
		}
		defer rows.Close()

		var books []models.Book
		for rows.Next() {
			var b models.Book
			var authors sql.NullString
			if err := rows.Scan(&b.ID, &b.Title, &authors, &b.Source); err != nil {
				continue
			}
			if authors.Valid {
				b.Authors = &authors.String
			}
			books = append(books, b)
		}
		if books == nil {
			books = []models.Book{}
		}

		// Guest visibility: the admin's default_guest_visibility setting is
		// the single source (same ApplyVisibility filtering as the books list
		// and detail pages). Only guests are filtered - admins see the full
		// records, matching the list/detail pages. Absent/malformed setting =
		// show-all convention.
		if isGuestRequest(r) {
			if vis := loadGuestVisibility(r.Context(), db); vis != nil {
				for i := range books {
					books[i].ApplyVisibility(vis)
				}
			}
		}

		weberr.JSONResponse(w, http.StatusOK, books)
	}
}
