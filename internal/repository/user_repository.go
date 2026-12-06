package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Toph4er/family-library/internal/models"
)

// sqliteUserRepository is the UserRepository implementation over the users
// table. The SQL is the same inline SQL the handlers used before the
// repository migration — moved, not reinvented.
type sqliteUserRepository struct {
	db *sql.DB
}

// NewUserRepository returns a UserRepository backed by the given DB.
func NewUserRepository(db *sql.DB) UserRepository {
	return &sqliteUserRepository{db: db}
}

// userColumns is the shared column list for user SELECTs.
const userColumns = "id, username, role, display_name, created_at"

// List returns all users ordered by username.
func (r *sqliteUserRepository) List(ctx context.Context) ([]*models.User, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+userColumns+" FROM users ORDER BY username ASC")
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var users []*models.User
	for rows.Next() {
		u := &models.User{}
		if err := rows.Scan(&u.ID, &u.Username, &u.Role, &u.DisplayName, &u.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// Create inserts a user with a pre-hashed password and returns the new ID.
// The caller (auth layer) owns password hashing.
func (r *sqliteUserRepository) Create(ctx context.Context, username, passwordHash, role string, displayName *string) (int64, error) {
	result, err := r.db.ExecContext(ctx,
		"INSERT INTO users (username, password_hash, role, display_name) VALUES (?, ?, ?, ?)",
		username, passwordHash, role, displayName)
	if err != nil {
		return 0, fmt.Errorf("create user: %w", err)
	}
	id, _ := result.LastInsertId()
	return id, nil
}

// GetByID returns one user by ID (sql.ErrNoRows when absent).
func (r *sqliteUserRepository) GetByID(ctx context.Context, id int64) (*models.User, error) {
	u := &models.User{}
	err := r.db.QueryRowContext(ctx,
		"SELECT "+userColumns+" FROM users WHERE id = ?", id).
		Scan(&u.ID, &u.Username, &u.Role, &u.DisplayName, &u.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("get user %d: %w", id, err)
	}
	return u, nil
}

// UpdatePartial applies the non-nil fields of the request. Role updates and
// password-hash updates are the handler's concern (the handlers validate the
// role allowlist and hash passwords themselves); this covers the plain
// profile fields plus an optional raw token_version bump.
func (r *sqliteUserRepository) UpdatePartial(ctx context.Context, id int64, displayName *string, role *string) error {
	var sets []string
	var args []interface{}
	if displayName != nil {
		sets = append(sets, "display_name = ?")
		args = append(args, *displayName)
	}
	if role != nil {
		sets = append(sets, "role = ?")
		args = append(args, *role)
	}
	if len(sets) == 0 {
		return errors.New("update user: no fields to update")
	}
	sets = append(sets, "updated_at = CURRENT_TIMESTAMP")
	args = append(args, id)
	// #nosec G202 -- sets contains only hardcoded column names
	query := "UPDATE users SET " + strings.Join(sets, ", ") + " WHERE id = ?"
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// SetPasswordHash sets the password hash and bumps the user's token_version,
// revoking every session issued under the old password (B3).
func (r *sqliteUserRepository) SetPasswordHash(ctx context.Context, id int64, passwordHash string) error {
	result, err := r.db.ExecContext(ctx,
		"UPDATE users SET password_hash = ?, token_version = token_version + 1, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		passwordHash, id)
	if err != nil {
		return fmt.Errorf("set password hash: %w", err)
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// CountOtherAdmins counts admin users other than excludeID.
func (r *sqliteUserRepository) CountOtherAdmins(ctx context.Context, excludeID int64) (int, error) {
	var n int
	if err := r.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM users WHERE role = 'admin' AND id != ?", excludeID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count other admins: %w", err)
	}
	return n, nil
}

// BumpAllTokenVersions rotates every user's session epoch. Admin sessions are
// bearer-style cookies: deleting or demoting an admin revokes only that
// admin's own sessions via the token_version check, but any other fleet
// admin's still-valid cookie would otherwise keep admin rights over them.
// Bumping everyone's token_version on fleet-mutating operations is the cheap,
// correct revocation at this scale; every other admin re-logs in once.
func (r *sqliteUserRepository) BumpAllTokenVersions(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, "UPDATE users SET token_version = token_version + 1")
	if err != nil {
		return fmt.Errorf("bump token versions: %w", err)
	}
	return nil
}

// Delete removes a user by ID. Returns sql.ErrNoRows when nothing was deleted.
func (r *sqliteUserRepository) Delete(ctx context.Context, id int64) error {
	result, err := r.db.ExecContext(ctx, "DELETE FROM users WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return sql.ErrNoRows
	}
	return nil
}
