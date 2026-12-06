package pages

import (
	"database/sql"
	"html/template"
	"net/http"
	"strconv"

	"github.com/gorilla/sessions"

	"github.com/Toph4er/family-library/internal/models"
	"github.com/Toph4er/family-library/internal/weberr"
)

// --- Page Handlers ---

// RenderReadingLogPage renders the reading log page.
func RenderReadingLogPage(tmpl *template.Template, db *sql.DB, store *sessions.CookieStore, sessionName string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		base := buildBaseContext(r, store, sessionName, db)
		ctx := PageContext{BaseContext: base}

		if !ctx.IsAuthenticated {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}

		// Pagination (E4) — same page/per_page pattern as RenderBooksPage,
		// sharing partials/pagination. Ordering is rl.read_at DESC; the
		// reading_logs(read_at DESC) index from migration 00018 covers it.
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

		var total int
		if err := db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM reading_logs rl JOIN books b ON b.id = rl.book_id").Scan(&total); err != nil {
			weberr.HTMLServerError(w, r)
			return
		}

		totalPages := (total + perPage - 1) / perPage
		if totalPages == 0 {
			totalPages = 1
		}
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
		ctx.TotalResults = total
		ctx.Page = page
		ctx.PerPage = perPage
		ctx.TotalPages = totalPages
		ctx.PaginationStart = startItem
		ctx.PaginationEnd = endItem

		// Load reading logs with book titles (paginated, E4)
		query := `SELECT rl.id, rl.book_id, b.title, rl.start_page, rl.end_page, rl.total_pages, rl.entire_book, rl.read_at, rl.reader_name, rl.notes, rl.created_at FROM reading_logs rl JOIN books b ON b.id = rl.book_id ORDER BY rl.read_at DESC, rl.id DESC LIMIT ? OFFSET ?`
		rows, err := db.QueryContext(r.Context(), query, perPage, offset)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		logs := make([]models.ReadingLog, 0)
		for rows.Next() {
			var rl models.ReadingLog
			var entireBook int
			err := rows.Scan(&rl.ID, &rl.BookID, &rl.BookTitle, &rl.StartPage, &rl.EndPage, &rl.TotalPages, &entireBook, &rl.ReadAt, &rl.ReaderName, &rl.Notes, &rl.CreatedAt)
			if err != nil {
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
			rl.EntireBook = entireBook != 0
			logs = append(logs, rl)
		}
		if err = rows.Err(); err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		ctx.ReadingLogs = logs

		// Load family members for the "Log Reading" modal
		fmRows, err := db.QueryContext(r.Context(), "SELECT id, name, relation FROM family_members ORDER BY name ASC")
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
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
		bookRows, err := db.QueryContext(r.Context(), "SELECT id, title FROM books ORDER BY created_at DESC LIMIT 20")
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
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

		renderPage(w, r, tmpl, "reading-log.html", ctx)
	}
}
