// Package repository defines data access interfaces for the library application.
package repository

import (
	"context"

	"github.com/Toph4er/family-library/internal/models"
)

// BookRepository handles all database operations for books.
type BookRepository interface {
	Create(ctx context.Context, book *models.Book) error
	GetByID(ctx context.Context, id int64) (*models.Book, error)
	GetByISBN(ctx context.Context, isbn string) (*models.Book, error)
	UpdatePartial(ctx context.Context, id int64, input *models.UpdateBookRequest) error
	List(ctx context.Context, filter string, page, perPage int) ([]models.Book, int, error)
	Search(ctx context.Context, query string, fields []string, page, perPage int) ([]models.Book, int, error)
	Delete(ctx context.Context, id int64) error
	GetDistinctTags(ctx context.Context, column string) ([]string, error)
}

// WishlistRepository handles all database operations for wishlist items.
// Mutations return sql.ErrNoRows when the item does not exist.
type WishlistRepository interface {
	List(ctx context.Context) ([]models.WishlistItem, error)
	Create(ctx context.Context, item *models.WishlistItem) (int64, error)
	GetByID(ctx context.Context, id int64) (*models.WishlistItem, error)
	UpdatePartial(ctx context.Context, id int64, item *models.WishlistItem) error
	Delete(ctx context.Context, id int64) error
	Fulfill(ctx context.Context, id int64) error
}

// UserRepository handles all database operations for user accounts.
// Password hashing stays in the auth layer: Create takes the pre-hashed
// password. Role allowlist validation is the handler's job.
type UserRepository interface {
	List(ctx context.Context) ([]*models.User, error)
	Create(ctx context.Context, username, passwordHash, role string, displayName *string) (int64, error)
	GetByID(ctx context.Context, id int64) (*models.User, error)
	UpdatePartial(ctx context.Context, id int64, displayName, role *string) error
	Delete(ctx context.Context, id int64) error
	// SetPasswordHash sets the user's password hash and bumps their
	// token_version (revoking that user's sessions).
	SetPasswordHash(ctx context.Context, id int64, passwordHash string) error
	// CountOtherAdmins counts admins other than the given ID (last-admin guard).
	CountOtherAdmins(ctx context.Context, excludeID int64) (int, error)
	// BumpAllTokenVersions rotates every user's session epoch (fleet revocation).
	BumpAllTokenVersions(ctx context.Context) error
}

// FamilyMemberRepository handles all database operations for family members.
type FamilyMemberRepository interface {
	List(ctx context.Context) ([]*models.FamilyMember, error)
	Create(ctx context.Context, name, relation string) (int64, error)
	GetByID(ctx context.Context, id int64) (*models.FamilyMember, error)
	Update(ctx context.Context, id int64, name, relation string) error
	Delete(ctx context.Context, id int64) error
}

// ReadingLogRepository handles all database operations for reading logs.
// Mutations return sql.ErrNoRows when the entry does not exist.
type ReadingLogRepository interface {
	List(ctx context.Context) ([]models.ReadingLog, error)
	Create(ctx context.Context, entry *models.ReadingLog) (int64, error)
	GetByID(ctx context.Context, id int64) (models.ReadingLog, error)
	UpdatePartial(ctx context.Context, id int64, input *models.UpdateReadingLogRequest) error
	Delete(ctx context.Context, id int64) error
}

// SettingsRepository handles all database operations for application settings.
type SettingsRepository interface {
	GetByKey(ctx context.Context, key string) (*models.Setting, error)
	Set(ctx context.Context, key, value string) error
	List(ctx context.Context) ([]*models.Setting, error)
	// GuestVisibility decodes the default_guest_visibility blob into a
	// field -> visible map (nil map = show-all convention).
	GuestVisibility(ctx context.Context) (map[string]bool, error)
	// UpdateGuestVisibility merges one field's visibility into the blob.
	UpdateGuestVisibility(ctx context.Context, field string, visible bool) error
	// GetValueOrDefault is the single settings accessor for scalar reads with
	// a fallback (user_timezone, active_theme, site_name, site_tagline).
	// Returns the fallback when the key is missing, empty, or the DB errors.
	GetValueOrDefault(ctx context.Context, key, fallback string) string
}
