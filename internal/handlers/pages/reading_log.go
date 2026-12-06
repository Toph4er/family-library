package pages

import (
	"database/sql"
	"html/template"
	"net/http"

	"github.com/gorilla/sessions"

	"github.com/Toph4er/family-library/internal/models"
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

		// Load reading logs with book titles
		query := `SELECT rl.id, rl.book_id, b.title, rl.start_page, rl.end_page, rl.total_pages, rl.entire_book, rl.read_at, rl.reader_name, rl.notes, rl.created_at FROM reading_logs rl JOIN books b ON b.id = rl.book_id ORDER BY rl.read_at DESC`
		rows, err := db.QueryContext(r.Context(), query)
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
