package handlers

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	sqldb "github.com/Toph4er/family-library/internal/db"
	"github.com/Toph4er/family-library/internal/validation"

	"github.com/go-chi/chi/v5"
)

const wishlistColumns = `
	id, title, author, isbn, reason, priority,
	amazon_url, thriftbooks_url, other_urls,
	cover_image_url, requested_by, requested_at,
	fulfilled, fulfilled_at, notes
`

// DeleteWishlistItemHandler removes a wishlist item.
func DeleteWishlistItemHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			JSONError(w, r, http.StatusBadRequest, "invalid wishlist item ID")
			return
		}

		result, err := db.Exec("DELETE FROM wishlist WHERE id = ?", id)
		if err != nil {
			JSONError(w, r, http.StatusInternalServerError, "database error")
			return
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil {
			JSONError(w, r, http.StatusInternalServerError, "database error")
			return
		}
		if rowsAffected == 0 {
			JSONError(w, r, http.StatusNotFound, "wishlist item not found")
			return
		}

		JSONSuccess(w, map[string]interface{}{
			"message": "wishlist item deleted",
		})
	}
}

// FulfillWishlistItemHandler marks a wishlist item as fulfilled.
func FulfillWishlistItemHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			JSONError(w, r, http.StatusBadRequest, "invalid wishlist item ID")
			return
		}

		query := `UPDATE wishlist SET fulfilled = 1, fulfilled_at = CURRENT_TIMESTAMP WHERE id = ?`

		result, err := db.Exec(query, id)
		if err != nil {
			JSONError(w, r, http.StatusInternalServerError, "database error")
			return
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil {
			JSONError(w, r, http.StatusInternalServerError, "database error")
			return
		}
		if rowsAffected == 0 {
			JSONError(w, r, http.StatusNotFound, "wishlist item not found")
			return
		}

		// Return the updated item
		row := db.QueryRow(`SELECT `+wishlistColumns+` FROM wishlist WHERE id = ?`, id)
		item, err := sqldb.ScanWishlistItem(row)
		if err != nil {
			JSONError(w, r, http.StatusInternalServerError, "database error")
			return
		}

		JSONResponse(w, http.StatusOK, item)
	}
}

// HTMLCreateWishlistItemHandler creates a wishlist item from form-encoded data.
func HTMLCreateWishlistItemHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid request")))
			return
		}

		title := strings.TrimSpace(r.FormValue("title"))

		var errs validation.Errors
		errs.Required("Title", title)
		if errs.HasErrors() {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody(errs.First())))
			return
		}

		author := ptrIfNonEmpty(r.FormValue("author"))
		isbn := ptrIfNonEmpty(r.FormValue("isbn"))
		reason := ptrIfNonEmpty(r.FormValue("reason"))
		notes := ptrIfNonEmpty(r.FormValue("notes"))
		amazonURL := ptrIfNonEmpty(r.FormValue("amazon_url"))
		thriftbooksURL := ptrIfNonEmpty(r.FormValue("thriftbooks_url"))
		coverImageURL := ptrIfNonEmpty(r.FormValue("cover_image_url"))

		priority := 3
		if p := strings.TrimSpace(r.FormValue("priority")); p != "" {
			if parsed, err := strconv.Atoi(p); err == nil {
				if parsed >= 1 && parsed <= 5 {
					priority = parsed
				}
			}
		}

		query := `
			INSERT INTO wishlist (title, author, isbn, reason, priority,
				amazon_url, thriftbooks_url, cover_image_url, notes)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		`
		_, err := db.Exec(query, title, author, isbn, reason, priority,
			amazonURL, thriftbooksURL, coverImageURL, notes)
		if err != nil {
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to add to wishlist")
			return
		}

		w.Header().Set("HX-Redirect", "/wishlist")
		HTMLResponseNoBody(w, http.StatusOK)
	}
}

// HTMLUpdateWishlistItemHandler updates a wishlist item from form-encoded data.
func HTMLUpdateWishlistItemHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Wishlist item not found")))
			return
		}

		if err := r.ParseForm(); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid request")))
			return
		}

		title := strings.TrimSpace(r.FormValue("title"))

		var errs validation.Errors
		errs.Required("Title", title)
		if errs.HasErrors() {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody(errs.First())))
			return
		}

		author := ptrIfNonEmpty(r.FormValue("author"))
		isbn := ptrIfNonEmpty(r.FormValue("isbn"))
		reason := ptrIfNonEmpty(r.FormValue("reason"))
		notes := ptrIfNonEmpty(r.FormValue("notes"))
		amazonURL := ptrIfNonEmpty(r.FormValue("amazon_url"))
		thriftbooksURL := ptrIfNonEmpty(r.FormValue("thriftbooks_url"))
		coverImageURL := ptrIfNonEmpty(r.FormValue("cover_image_url"))

		priority := 3
		if p := strings.TrimSpace(r.FormValue("priority")); p != "" {
			if parsed, err := strconv.Atoi(p); err == nil {
				if parsed >= 1 && parsed <= 5 {
					priority = parsed
				}
			}
		}

		query := `
			UPDATE wishlist SET
				title = ?, author = ?, isbn = ?, reason = ?, priority = ?,
				amazon_url = ?, thriftbooks_url = ?, cover_image_url = ?, notes = ?
			WHERE id = ?
		`
		result, err := db.Exec(query, title, author, isbn, reason, priority,
			amazonURL, thriftbooksURL, coverImageURL, notes, id)
		if err != nil {
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to update wishlist item")
			return
		}

		rowsAffected, _ := result.RowsAffected()
		if rowsAffected == 0 {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Wishlist item not found")))
			return
		}

		w.Header().Set("HX-Redirect", "/wishlist")
		HTMLResponseNoBody(w, http.StatusOK)
	}
}
