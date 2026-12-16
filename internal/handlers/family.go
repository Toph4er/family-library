package handlers

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Toph4er/family-library/internal/models"
	"github.com/Toph4er/family-library/internal/repository"
	"github.com/Toph4er/family-library/internal/validation"
)

// familyRelationOptions is the standard relation dropdown list (the edit
// modal adds a custom option when the stored relation isn't on it).
var familyRelationOptions = []string{"Mom", "Dad", "Daughter", "Son", "Grandma", "Grandpa", "Sister", "Brother", "Aunt", "Uncle", "Other"}

// --- HTMX HTML Handlers ---

// HTMLFamilyMemberFormHandler returns a modal HTML fragment for adding/editing a family member.
func HTMLFamilyMemberFormHandler(familyRepo repository.FamilyMemberRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		isEdit := idStr != ""

		var member models.FamilyMember
		if isEdit {
			id, err := strconv.ParseInt(idStr, 10, 64)
			if err != nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid ID")))
				return
			}
			m, err := familyRepo.GetByID(r.Context(), id)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					http.NotFound(w, r)
					return
				}
				HTMLServerError(w, r)
				return
			}
			member = *m
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")

		// Custom relation not on the standard list gets its own selected option.
		customRelation := ""
		if isEdit && member.Relation != "" {
			isStandard := false
			for _, rel := range familyRelationOptions {
				if member.Relation == rel {
					isStandard = true
					break
				}
			}
			if !isStandard {
				customRelation = member.Relation
			}
		}

		data := struct {
			IsEdit           bool
			ActionURL        string
			Name             string
			RelationOptions  []string
			SelectedRelation string
			CustomRelation   string
		}{
			IsEdit:          isEdit,
			ActionURL:       "/settings/family-members",
			Name:            member.Name,
			RelationOptions: familyRelationOptions,
		}
		if isEdit {
			data.ActionURL = "/settings/family-members/" + idStr
			data.SelectedRelation = member.Relation
		}
		data.CustomRelation = customRelation

		if err := fragmentTemplate("family-form").ExecuteTemplate(w, "partials/family-form", data); err != nil {
			HTMLServerError(w, r)
			return
		}
	}
}

// HTMLCreateFamilyMemberHandler creates a family member via HTMX form POST.
func HTMLCreateFamilyMemberHandler(familyRepo repository.FamilyMemberRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid request")))
			return
		}

		name := strings.TrimSpace(r.FormValue("name"))
		relation := strings.TrimSpace(r.FormValue("relation"))

		var errs validation.Errors
		errs.Required("Name", name)
		errs.Required("Relation", relation)
		if errs.HasErrors() {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody(errs.First())))
			return
		}

		_, err := familyRepo.Create(r.Context(), name, relation)
		if err != nil {
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to create family member")
			return
		}

		w.Header().Set("HX-Redirect", "/settings")
		HTMLResponseNoBody(w, http.StatusOK)
	}
}

// HTMLUpdateFamilyMemberHandler updates a family member via HTMX form PUT.
func HTMLUpdateFamilyMemberHandler(familyRepo repository.FamilyMemberRepository) http.HandlerFunc {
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

		name := strings.TrimSpace(r.FormValue("name"))
		relation := strings.TrimSpace(r.FormValue("relation"))

		var errs validation.Errors
		errs.Required("Name", name)
		errs.Required("Relation", relation)
		if errs.HasErrors() {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody(errs.First())))
			return
		}

		err = familyRepo.Update(r.Context(), id, name, relation)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(HTMLResponseMessageBody("Family member not found")))
				return
			}
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to update family member")
			return
		}

		w.Header().Set("HX-Redirect", "/settings")
		HTMLResponseNoBody(w, http.StatusOK)
	}
}

// HTMLDeleteFamilyMemberHandler deletes a family member via HTMX DELETE.
func HTMLDeleteFamilyMemberHandler(familyRepo repository.FamilyMemberRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid ID")))
			return
		}

		if err := familyRepo.Delete(r.Context(), id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(HTMLResponseMessageBody("Family member not found")))
				return
			}
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to delete family member")
			return
		}

		HTMLResponseDeleted(w)
	}
}
