package handlers

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Toph4er/family-library/internal/models"
	"github.com/Toph4er/family-library/internal/repository"
	"github.com/Toph4er/family-library/internal/validation"

	"github.com/go-chi/chi/v5"
)

// DeleteWishlistItemHandler removes a wishlist item.
func DeleteWishlistItemHandler(wishlistRepo repository.WishlistRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			JSONError(w, r, http.StatusBadRequest, "invalid wishlist item ID")
			return
		}

		if err := wishlistRepo.Delete(r.Context(), id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				JSONError(w, r, http.StatusNotFound, "wishlist item not found")
				return
			}
			JSONError(w, r, http.StatusInternalServerError, "database error")
			return
		}

		JSONSuccess(w, map[string]interface{}{
			"message": "wishlist item deleted",
		})
	}
}

// FulfillWishlistItemHandler marks a wishlist item as fulfilled.
func FulfillWishlistItemHandler(wishlistRepo repository.WishlistRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			JSONError(w, r, http.StatusBadRequest, "invalid wishlist item ID")
			return
		}

		if err := wishlistRepo.Fulfill(r.Context(), id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				JSONError(w, r, http.StatusNotFound, "wishlist item not found")
				return
			}
			JSONError(w, r, http.StatusInternalServerError, "database error")
			return
		}

		// Return the updated item
		item, err := wishlistRepo.GetByID(r.Context(), id)
		if err != nil {
			JSONError(w, r, http.StatusInternalServerError, "database error")
			return
		}

		JSONResponse(w, http.StatusOK, item)
	}
}

// HTMLCreateWishlistItemHandler creates a wishlist item from form-encoded data.
func HTMLCreateWishlistItemHandler(wishlistRepo repository.WishlistRepository) http.HandlerFunc {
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

		_, cerr := wishlistRepo.Create(r.Context(), &models.WishlistItem{
			Title:          title,
			Author:         author,
			ISBN:           isbn,
			Reason:         reason,
			Priority:       priority,
			AmazonURL:      amazonURL,
			ThriftbooksURL: thriftbooksURL,
			CoverImageURL:  coverImageURL,
			Notes:          notes,
		})
		if cerr != nil {
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to add to wishlist")
			return
		}

		w.Header().Set("HX-Redirect", "/wishlist")
		HTMLResponseNoBody(w, http.StatusOK)
	}
}

// HTMLUpdateWishlistItemHandler updates a wishlist item from form-encoded data.
func HTMLUpdateWishlistItemHandler(wishlistRepo repository.WishlistRepository) http.HandlerFunc {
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

		if err := wishlistRepo.UpdatePartial(r.Context(), id, &models.WishlistItem{
			Title:          title,
			Author:         author,
			ISBN:           isbn,
			Reason:         reason,
			Priority:       priority,
			AmazonURL:      amazonURL,
			ThriftbooksURL: thriftbooksURL,
			CoverImageURL:  coverImageURL,
			Notes:          notes,
		}); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(HTMLResponseMessageBody("Wishlist item not found")))
				return
			}
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to update wishlist item")
			return
		}

		w.Header().Set("HX-Redirect", "/wishlist")
		HTMLResponseNoBody(w, http.StatusOK)
	}
}
