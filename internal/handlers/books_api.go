package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Toph4er/family-library/internal/repository"
	"github.com/Toph4er/family-library/internal/validation"
)

// LookupISBNHandler looks up book metadata by ISBN without creating a record.
func LookupISBNHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		isbn := repository.NormalizeISBN(r.URL.Query().Get("isbn"))

		var errs validation.Errors
		errs.Required("isbn", isbn)
		if errs.HasErrors() {
			JSONError(w, r, http.StatusBadRequest, errs.First())
			return
		}
		force := r.URL.Query().Get("force") == "true"

		book, coverSource, apiErr := cachedFetchFromOpenLibrary(r.Context(), db, isbn, force)
		if apiErr != nil {
			slog.Error("Open Library lookup failed", "isbn", isbn, "error", apiErr)
			JSONError(w, r, http.StatusBadGateway, fmt.Sprintf("book lookup unavailable: %v", apiErr))
			return
		}
		if book == nil {
			JSONError(w, r, http.StatusNotFound, "book not found")
			return
		}

		resp := buildLookupResponse(book, coverSource)
		JSONResponse(w, http.StatusOK, resp)
	}
}

// DeleteBookHandler deletes a book by ID.
func DeleteBookHandler(repo repository.BookRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			HTMLResponseMessage(w, r, http.StatusBadRequest, "Invalid book ID")
			return
		}

		err = repo.Delete(r.Context(), id)
		if err != nil {
			if strings.Contains(err.Error(), "no rows affected") {
				HTMLResponseMessage(w, r, http.StatusNotFound, "Book not found")
				return
			}
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to delete book")
			return
		}

		w.Header().Set("HX-Redirect", "/books")
		HTMLResponseNoBody(w, http.StatusOK)
	}
}

// RateChildHandler updates the child_rating for a book.
func RateChildHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var bookID int64
		var rating int

		if r.Header.Get("Content-Type") == "application/json" {
			var req struct {
				BookID int64 `json:"book_id"`
				Rating int   `json:"rating"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				JSONError(w, r, http.StatusBadRequest, "invalid request body")
				return
			}
			bookID = req.BookID
			rating = req.Rating
		} else {
			var err error
			bookID, err = strconv.ParseInt(r.FormValue("book_id"), 10, 64)
			if err != nil || bookID <= 0 {
				JSONError(w, r, http.StatusBadRequest, "book_id is required")
				return
			}
			rating, err = strconv.Atoi(r.FormValue("rating"))
			if err != nil || rating < 1 || rating > 5 {
				JSONError(w, r, http.StatusBadRequest, "rating must be between 1 and 5")
				return
			}
		}

		var errs validation.Errors
		errs.Positive("book_id", bookID)
		if rating != 0 {
			errs.InRange("rating", rating, 1, 5)
		} else {
			errs.Required("rating", "")
		}
		if errs.HasErrors() {
			JSONError(w, r, http.StatusBadRequest, errs.First())
			return
		}

		result, err := db.ExecContext(r.Context(), "UPDATE books SET child_rating = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?", rating, bookID)
		if err != nil {
			JSONErrorErr(w, r, http.StatusInternalServerError, "database error", err)
			return
		}

		rowsAffected, _ := result.RowsAffected()
		if rowsAffected == 0 {
			JSONError(w, r, http.StatusNotFound, "book not found")
			return
		}

		JSONSuccess(w, map[string]interface{}{
			"message": "rating updated",
		})
	}
}
