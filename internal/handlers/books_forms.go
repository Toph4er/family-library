package handlers

import (
	"database/sql"
	"errors"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Toph4er/family-library/internal/models"
	"github.com/Toph4er/family-library/internal/repository"
	"github.com/Toph4er/family-library/internal/validation"
)

// HTMLCreateBookHandler handles POST /books/create.
// The SQL lives in BookRepository.Create (D7): the form only parses and
// validates input.
func HTMLCreateBookHandler(bookRepo repository.BookRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			HTMLResponseMessage(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
		title := strings.TrimSpace(r.FormValue("title"))
		isbn := repository.NormalizeISBN(r.FormValue("isbn"))

		var errs validation.Errors
		errs.Required("Title", title)
		errs.Required("ISBN", isbn)
		if errs.HasErrors() {
			HTMLResponseMessage(w, r, http.StatusBadRequest, errs.First())
			return
		}

		childRatingStr := r.FormValue("child_rating")
		var childRating *int
		if childRatingStr != "" {
			if v, err := strconv.Atoi(childRatingStr); err == nil {
				childRating = &v
			}
		}
		pubYearStr := r.FormValue("publication_year")
		var pubYear *int
		if pubYearStr != "" {
			if v, err := strconv.Atoi(pubYearStr); err == nil {
				pubYear = &v
			}
		}
		pageCountStr := r.FormValue("page_count")
		var pageCount *int
		if pageCountStr != "" {
			if v, err := strconv.Atoi(pageCountStr); err == nil {
				pageCount = &v
			}
		}

		formStr := func(name string) *string {
			s := strings.TrimSpace(r.FormValue(name))
			if s == "" {
				return nil
			}
			return &s
		}

		book := &models.Book{
			ISBN:              &isbn,
			Title:             title,
			Subtitle:          formStr("subtitle"),
			Authors:           formStr("authors"),
			Illustrators:      formStr("illustrators"),
			Publisher:         formStr("publisher"),
			PublicationYear:   pubYear,
			PageCount:         pageCount,
			BookType:          formStr("book_type"),
			ReadingLevels:     formStr("reading_levels"),
			Genres:            formStr("genres"),
			Themes:            formStr("themes"),
			Awards:            formStr("awards"),
			GiftFrom:          formStr("gift_from"),
			GiftRelationship:  formStr("gift_relationship"),
			DateReceived:      formStr("date_received"),
			Condition:         formStr("condition"),
			Location:          formStr("location"),
			Notes:             formStr("notes"),
			ChildRating:       childRating,
			CoverImageURL:     formStr("cover_image_url"),
			DeweyDecimalClass: formStr("dewey_decimal_class"),
			Description:       formStr("description"),
			Language:          formStr("language"),
			SubjectPlaces:     formStr("subject_places"),
			SubjectPeople:     formStr("subject_people"),
			SubjectTimes:      formStr("subject_times"),
			Series:            formStr("series"),
			AgeRange:          formStr("age_range"),
			CoverSource:       func() *string { s := "none"; return &s }(),
		}

		if err := bookRepo.Create(r.Context(), book); err != nil {
			if strings.Contains(err.Error(), "UNIQUE constraint failed") {
				HTMLResponseMessage(w, r, http.StatusConflict, "A book with this ISBN already exists")
				return
			}
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to create book")
			return
		}

		w.Header().Set("HX-Redirect", "/books/"+strconv.FormatInt(book.ID, 10))
		HTMLResponseNoBody(w, http.StatusOK)
	}
}

// HTMLUpdateBookHandler handles POST /books/{id}/update.
// The SQL lives in BookRepository.UpdatePartial (D7): the form only parses
// and validates input. Empty form fields clear the column (nil pointer),
// matching the pre-D7 behavior where every parsed field was always SET.
func HTMLUpdateBookHandler(bookRepo repository.BookRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		if idStr == "" {
			// Dropped RouteCtx (middleware replaced the request context):
			// fall back to the trailing path segment.
			idStr = path.Base(r.URL.Path)
		}
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			HTMLResponseMessage(w, r, http.StatusBadRequest, "Invalid book ID")
			return
		}

		if err := r.ParseForm(); err != nil {
			HTMLResponseMessage(w, r, http.StatusBadRequest, "Invalid request")
			return
		}

		title := strings.TrimSpace(r.FormValue("title"))
		isbn := repository.NormalizeISBN(r.FormValue("isbn"))

		var errs validation.Errors
		errs.Required("Title", title)
		errs.Required("ISBN", isbn)
		if errs.HasErrors() {
			HTMLResponseMessage(w, r, http.StatusBadRequest, errs.First())
			return
		}

		input := &models.UpdateBookRequest{
			ISBN:              &isbn,
			Title:             &title,
			Subtitle:          formFieldPtr(r.FormValue("subtitle")),
			Authors:           formFieldPtr(r.FormValue("authors")),
			Illustrators:      formFieldPtr(r.FormValue("illustrators")),
			Publisher:         formFieldPtr(r.FormValue("publisher")),
			BookType:          checkFieldPtr(r.FormValue("book_type")),
			ReadingLevels:     formFieldPtr(r.FormValue("reading_levels")),
			Genres:            formFieldPtr(r.FormValue("genres")),
			Themes:            formFieldPtr(r.FormValue("themes")),
			Awards:            formFieldPtr(r.FormValue("awards")),
			GiftFrom:          formFieldPtr(r.FormValue("gift_from")),
			GiftRelationship:  formFieldPtr(r.FormValue("gift_relationship")),
			DateReceived:      formFieldPtr(r.FormValue("date_received")),
			Condition:         checkFieldPtr(r.FormValue("condition")),
			Location:          formFieldPtr(r.FormValue("location")),
			Notes:             formFieldPtr(r.FormValue("notes")),
			CoverImageURL:     formFieldPtr(r.FormValue("cover_image_url")),
			DeweyDecimalClass: formFieldPtr(r.FormValue("dewey_decimal_class")),
			Description:       formFieldPtr(r.FormValue("description")),
			Language:          formFieldPtr(r.FormValue("language")),
			SubjectPlaces:     formFieldPtr(r.FormValue("subject_places")),
			SubjectPeople:     formFieldPtr(r.FormValue("subject_people")),
			SubjectTimes:      formFieldPtr(r.FormValue("subject_times")),
			Series:            formFieldPtr(r.FormValue("series")),
			AgeRange:          formFieldPtr(r.FormValue("age_range")),
		}

		// Blank numeric fields clear the column; invalid (non-numeric) input
		// also clears it, matching the pre-D7 behavior.
		formInt := func(name string) *int {
			v := strings.TrimSpace(r.FormValue(name))
			if v != "" {
				if n, err := strconv.Atoi(v); err == nil {
					return &n
				}
			}
			return nil
		}
		input.PublicationYear = formInt("publication_year")
		input.PageCount = formInt("page_count")
		input.ChildRating = formInt("child_rating")

		qv := strings.TrimSpace(r.FormValue("quantity"))
		if qv != "" {
			if n, err := strconv.Atoi(qv); err == nil && n >= 1 {
				input.Quantity = &n
			} else {
				input.Quantity = nil
			}
		} else {
			input.Quantity = nil
		}

		if err := bookRepo.UpdatePartial(r.Context(), id, input); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				HTMLResponseMessage(w, r, http.StatusNotFound, "Book not found")
				return
			}
			if strings.Contains(err.Error(), "UNIQUE constraint failed") {
				HTMLResponseMessage(w, r, http.StatusConflict, "A book with this ISBN already exists")
				return
			}
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to update book")
			return
		}

		w.Header().Set("HX-Redirect", "/books/"+strconv.FormatInt(id, 10))
		HTMLResponseNoBody(w, http.StatusOK)
	}
}

// formFieldPtr ALWAYS returns a non-nil pointer (trimmed) so the HTML form's
// full-field-set semantics hold: a blank input is a deliberate clear (SET
// column = NULL), while UpdatePartial's nil means "field not provided".
// Empty string becomes NULL (not "") so cleared columns stay
// indistinguishable from never-set ones.
func formFieldPtr(v string) *string {
	s := strings.TrimSpace(v)
	if s == "" {
		return strPtrNil()
	}
	return &s
}

// strPtrNil returns a non-nil pointer to the empty string. Named to be
// obvious at call sites that this is deliberate, not an accidental nil.
func strPtrNil() *string {
	s := ""
	return &s
}

// checkFieldPtr returns nil for blank input on CHECK-constrained columns
// (book_type, condition): an empty string would violate the column CHECK,
// so blank means "leave unchanged" there.
func checkFieldPtr(v string) *string {
	s := strings.TrimSpace(v)
	if s == "" {
		return nil
	}
	return &s
}
