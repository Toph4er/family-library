package repository

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Toph4er/family-library/internal/db"
	"github.com/Toph4er/family-library/internal/models"
)

// sqliteWishlistRepository is the WishlistRepository implementation over the
// wishlist table. The SQL is the same inline SQL the handlers used before the
// repository migration — moved, not reinvented.
type sqliteWishlistRepository struct {
	db *sql.DB
}

// NewWishlistRepository returns a WishlistRepository backed by the given DB.
func NewWishlistRepository(db *sql.DB) WishlistRepository {
	return &sqliteWishlistRepository{db: db}
}

// WishlistColumns is the shared column list for wishlist SELECTs (exported
// for the wishlist row-fragment renderer in handlers, D8).
const WishlistColumns = `
	id, title, author, isbn, reason, priority,
	amazon_url, thriftbooks_url, other_urls,
	cover_image_url, requested_by, requested_at,
	fulfilled, fulfilled_at, notes
`

// scanWishlistRows collects query rows into a slice of WishlistItems.
func scanWishlistRows(rows *sql.Rows) ([]models.WishlistItem, error) {
	if rows == nil {
		return nil, fmt.Errorf("nil rows")
	}
	defer rows.Close()
	var items []models.WishlistItem
	for rows.Next() {
		item, err := db.ScanWishlistItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

// List returns all wishlist items ordered by priority then title.
func (r *sqliteWishlistRepository) List(ctx context.Context) ([]models.WishlistItem, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+WishlistColumns+" FROM wishlist ORDER BY priority ASC, title ASC")
	if err != nil {
		return nil, fmt.Errorf("list wishlist: %w", err)
	}
	return scanWishlistRows(rows)
}

// Create inserts a wishlist item and returns the new ID.
func (r *sqliteWishlistRepository) Create(ctx context.Context, item *models.WishlistItem) (int64, error) {
	result, err := r.db.ExecContext(ctx,
		`INSERT INTO wishlist (title, author, isbn, reason, priority,
			amazon_url, thriftbooks_url, other_urls, cover_image_url, requested_by, notes)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.Title, item.Author, item.ISBN, item.Reason, item.Priority,
		item.AmazonURL, item.ThriftbooksURL, item.OtherURLs, item.CoverImageURL,
		item.RequestedBy, item.Notes)
	if err != nil {
		return 0, fmt.Errorf("create wishlist item: %w", err)
	}
	id, _ := result.LastInsertId()
	return id, nil
}

// GetByID returns one wishlist item (sql.ErrNoRows when absent).
func (r *sqliteWishlistRepository) GetByID(ctx context.Context, id int64) (*models.WishlistItem, error) {
	item, err := db.ScanWishlistItem(r.db.QueryRowContext(ctx,
		"SELECT "+WishlistColumns+" FROM wishlist WHERE id = ?", id))
	if err != nil {
		return nil, fmt.Errorf("get wishlist item %d: %w", id, err)
	}
	return item, nil
}

// UpdatePartial applies the non-empty editable fields of the item.
func (r *sqliteWishlistRepository) UpdatePartial(ctx context.Context, id int64, item *models.WishlistItem) error {
	result, err := r.db.ExecContext(ctx,
		`UPDATE wishlist SET
			title = ?, author = ?, isbn = ?, reason = ?, priority = ?,
			amazon_url = ?, thriftbooks_url = ?, cover_image_url = ?, notes = ?
		 WHERE id = ?`,
		item.Title, item.Author, item.ISBN, item.Reason, item.Priority,
		item.AmazonURL, item.ThriftbooksURL, item.CoverImageURL, item.Notes, id)
	if err != nil {
		return fmt.Errorf("update wishlist item: %w", err)
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// Delete removes a wishlist item by ID.
func (r *sqliteWishlistRepository) Delete(ctx context.Context, id int64) error {
	result, err := r.db.ExecContext(ctx, "DELETE FROM wishlist WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete wishlist item: %w", err)
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// Fulfill marks a wishlist item as fulfilled with the current timestamp.
func (r *sqliteWishlistRepository) Fulfill(ctx context.Context, id int64) error {
	result, err := r.db.ExecContext(ctx,
		"UPDATE wishlist SET fulfilled = 1, fulfilled_at = CURRENT_TIMESTAMP WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("fulfill wishlist item: %w", err)
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return sql.ErrNoRows
	}
	return nil
}
