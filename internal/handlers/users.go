package handlers

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Toph4er/family-library/internal/auth"
	"github.com/Toph4er/family-library/internal/repository"
)

// userResponse is the user data returned in API responses (without password_hash).
type userResponse struct {
	ID          int64   `json:"id"`
	Username    string  `json:"username"`
	Role        string  `json:"role"`
	DisplayName *string `json:"display_name"`
	CreatedAt   string  `json:"created_at"`
}

// isUniqueConstraintError checks if an error is a SQLite UNIQUE constraint violation.
func isUniqueConstraintError(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "unique")
}

// sessionUserID extracts the authenticated user's id from the request context
// set by the auth middleware. Returns 0 when the context user is absent (e.g.
// a guest session, which cannot reach admin routes anyway).
func sessionUserID(r *http.Request) int64 {
	if u := auth.GetUserFromContext(r); u != nil {
		return u.ID
	}
	return 0
}

// HTMLUserFormHandler returns a modal HTML fragment for creating or editing a user.
// For new users: GET /settings/users/new-form
// For editing: GET /settings/users/{id}/edit
func HTMLUserFormHandler(userRepo repository.UserRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idStr := chi.URLParam(r, "id")
		isEdit := idStr != ""

		var user userResponse
		if isEdit {
			id, err := strconv.ParseInt(idStr, 10, 64)
			if err != nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid user ID")))
				return
			}
			fetched, err := userRepo.GetByID(r.Context(), id)
			if err != nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(HTMLResponseMessageBody("User not found")))
				return
			}
			user = userResponse{
				ID:          fetched.ID,
				Username:    fetched.Username,
				Role:        fetched.Role,
				DisplayName: fetched.DisplayName,
				CreatedAt:   fetched.CreatedAt,
			}
		}

		actionURL := "/settings/users"
		if isEdit {
			actionURL = "/settings/users/" + idStr
		}
		displayName := ""
		if user.DisplayName != nil {
			displayName = *user.DisplayName
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := fragmentTemplate("user-form").ExecuteTemplate(w, "partials/user-form", userFormData{
			IsEdit:      isEdit,
			ActionURL:   actionURL,
			Username:    user.Username,
			DisplayName: displayName,
		}); err != nil {
			HTMLServerError(w, r)
		}
	}
}

// userFormData carries the fields the user-form modal partial needs.
type userFormData struct {
	IsEdit      bool
	ActionURL   string
	Username    string
	DisplayName string
}

// HTMLCreateUserHandler creates a new admin user via HTMX (form-encoded).
// On success: returns a success toast trigger.
// On failure: returns an HTML error fragment.
func HTMLCreateUserHandler(userRepo repository.UserRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid request")))
			return
		}

		username := r.FormValue("username")
		password := r.FormValue("password")
		displayName := r.FormValue("display_name")

		if username == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Username is required")))
			return
		}
		if password == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Password is required")))
			return
		}
		if len(password) < auth.MinPasswordLength {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Password must be at least 8 characters")))
			return
		}

		hash, err := auth.HashPassword(password)
		if err != nil {
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to hash password")
			return
		}

		var displayNamePtr *string
		if displayName != "" {
			displayNamePtr = &displayName
		}

		_, err = userRepo.Create(r.Context(), username, hash, "admin", displayNamePtr)
		if err != nil {
			if isUniqueConstraintError(err) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(HTMLResponseMessageBody("Username already exists")))
				return
			}
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to create user")
			return
		}

		// The new admin needs their own login; rotating everyone else's epoch
		// invalidates their sessions, so they simply re-login once.
		if err := userRepo.BumpAllTokenVersions(r.Context()); err != nil {
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to finalize user creation")
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("HX-Trigger", `{"userCreated": true}`)
		w.Header().Set("HX-Redirect", "/settings")
		HTMLResponseNoBody(w, http.StatusOK)
	}
}

// HTMLUpdateUserHandler updates a user via HTMX (form-encoded).
// On success: returns a success toast trigger.
// On failure: returns an HTML error fragment.
func HTMLUpdateUserHandler(userRepo repository.UserRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid user ID")))
			return
		}

		if err := r.ParseForm(); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid request")))
			return
		}

		displayName := r.FormValue("display_name")
		role := r.FormValue("role")
		password := r.FormValue("password")

		// B4: role must be on the schema allowlist (users.role CHECK constraint;
		// today only 'admin'). Blank means "keep current".
		if role != "" && role != "admin" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid role")))
			return
		}

		if displayName == "" && role == "" && password == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("No fields to update")))
			return
		}

		// Same minimum as the create path: a non-blank password means "set a
		// new password", and it must satisfy the policy before anything is
		// written.
		if password != "" && len(password) < auth.MinPasswordLength {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Password must be at least 8 characters")))
			return
		}

		// Profile fields go through the repository's partial update.
		var dnPtr, rolePtr *string
		if displayName != "" {
			dnPtr = &displayName
		}
		if role != "" {
			rolePtr = &role
		}
		if dnPtr != nil || rolePtr != nil {
			if err := userRepo.UpdatePartial(r.Context(), id, dnPtr, rolePtr); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(HTMLResponseMessageBody("User not found")))
					return
				}
				HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to update user")
				return
			}
		}

		if password != "" {
			// A non-blank password means "set a new password"; a blank one means
			// "keep current" (matches the "(leave blank to keep current)" label in
			// the edit modal). Hashing is identical to the create path. SetPasswordHash
			// bumps that user's token_version, so every session issued under the
			// old password (including the caller's own) is revoked (B3). Other
			// admins re-login once via the fleet bump below.
			hash, err := auth.HashPassword(password)
			if err != nil {
				HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to hash password")
				return
			}
			if err := userRepo.SetPasswordHash(r.Context(), id, hash); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(HTMLResponseMessageBody("User not found")))
					return
				}
				HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to update user")
				return
			}
			if err := userRepo.BumpAllTokenVersions(r.Context()); err != nil {
				HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to update user")
				return
			}
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("HX-Trigger", `{"userUpdated": true}`)
		w.Header().Set("HX-Redirect", "/settings")
		HTMLResponseNoBody(w, http.StatusOK)
	}
}

// HTMLDeleteUserHandler deletes a user via HTMX.
// On success: returns empty string (HTMX removes the row via outerHTML swap).
// On failure: returns an HTML error fragment.
func HTMLDeleteUserHandler(userRepo repository.UserRepository) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Invalid user ID")))
			return
		}

		// B4 guards: no self-delete (the caller would lose their own session
		// mid-request) and no deletion of the last remaining admin (the fleet
		// could otherwise lock itself out completely).
		if sessionUserID(r) == id {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("You cannot delete your own account")))
			return
		}
		remainingAdmins, err := userRepo.CountOtherAdmins(r.Context(), id)
		if err != nil {
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to check remaining admins")
			return
		}
		if remainingAdmins == 0 {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(HTMLResponseMessageBody("Cannot delete the last admin")))
			return
		}

		if err := userRepo.Delete(r.Context(), id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(HTMLResponseMessageBody("User not found")))
				return
			}
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to delete user")
			return
		}

		// Revocation: the deleted user's own sessions die via the B3 existence
		// check; rotate the remaining admins' epochs so no surviving cookie
		// retains admin rights over the fleet mutation.
		if err := userRepo.BumpAllTokenVersions(r.Context()); err != nil {
			HTMLResponseMessage(w, r, http.StatusInternalServerError, "Failed to finalize user deletion")
			return
		}

		// Return empty — HTMX's outerHTML swap on closest tr will remove the row
		HTMLResponseDeleted(w)
	}
}
