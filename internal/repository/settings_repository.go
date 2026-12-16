package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Toph4er/family-library/internal/models"
	"github.com/Toph4er/family-library/internal/webtpl"
)

// sqliteSettingsRepository is the SettingsRepository implementation over the
// settings key-value table. The SQL is the same inline SQL the handlers used
// before the repository migration — moved, not reinvented.
type sqliteSettingsRepository struct {
	db *sql.DB
}

// NewSettingsRepository returns a SettingsRepository backed by the given DB.
func NewSettingsRepository(db *sql.DB) SettingsRepository {
	return &sqliteSettingsRepository{db: db}
}

// GetByKey returns the setting row for key. Returns sql.ErrNoRows when absent.
func (r *sqliteSettingsRepository) GetByKey(ctx context.Context, key string) (*models.Setting, error) {
	var s models.Setting
	err := r.db.QueryRowContext(ctx, "SELECT key, value FROM settings WHERE key = ?", key).
		Scan(&s.Key, &s.Value)
	if err != nil {
		return nil, fmt.Errorf("get setting %q: %w", key, err)
	}
	return &s, nil
}

// Set upserts a setting value (INSERT ... ON CONFLICT keeps updated_at
// fresh). It also drops the key from the webtpl settings micro-cache (E3)
// so the write is visible to render paths immediately.
func (r *sqliteSettingsRepository) Set(ctx context.Context, key, value string) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`,
		key, value)
	if err != nil {
		return fmt.Errorf("set setting %q: %w", key, err)
	}
	webtpl.InvalidateSetting(key)
	return nil
}

// List returns all settings ordered by key (the settings page listing).
func (r *sqliteSettingsRepository) List(ctx context.Context) ([]*models.Setting, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT key, value FROM settings ORDER BY key ASC")
	if err != nil {
		return nil, fmt.Errorf("list settings: %w", err)
	}
	defer rows.Close()

	var settings []*models.Setting
	for rows.Next() {
		var s models.Setting
		if err := rows.Scan(&s.Key, &s.Value); err != nil {
			return nil, fmt.Errorf("scan setting: %w", err)
		}
		settings = append(settings, &s)
	}
	return settings, rows.Err()
}

// GetValueOrDefault returns the setting's value or the fallback when the key
// is missing, empty, or the query fails. The single scalar settings accessor
// (replaces the inline SELECT ... FROM settings queries scattered across the
// pages and reading-log handlers).
// GetValueOrDefault reads a settings value, returning fallback when the key
// is missing or empty. This is the single settings accessor for read paths.
func (r *sqliteSettingsRepository) GetValueOrDefault(ctx context.Context, key, fallback string) string {
	var val string
	if err := r.db.QueryRowContext(ctx,
		"SELECT value FROM settings WHERE key = ?", key).Scan(&val); err != nil || val == "" {
		return fallback
	}
	return val
}

// GuestVisibility reads the default_guest_visibility setting and decodes it
// into a field -> visible map. Returns (nil, nil) when the setting is absent,
// empty, or malformed — the show-all convention the rest of the app uses.
func (r *sqliteSettingsRepository) GuestVisibility(ctx context.Context) (map[string]bool, error) {
	s, err := r.GetByKey(ctx, "default_guest_visibility")
	if err != nil {
		// GetByKey wraps its errors ("get setting ..."), so the absent-key
		// case must be compared with errors.Is, not ==.
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if s == nil {
		return nil, nil
	}
	if s.Value == "" {
		return nil, nil
	}
	var vis map[string]bool
	if err := json.Unmarshal([]byte(s.Value), &vis); err != nil {
		return nil, nil // malformed = show-all, matching the historical convention
	}
	return vis, nil
}

// UpdateGuestVisibility merges one field's visibility into the
// default_guest_visibility blob and writes it back (the settings-page
// checkbox handler). Missing/malformed current blob starts from empty.
func (r *sqliteSettingsRepository) UpdateGuestVisibility(ctx context.Context, field string, visible bool) error {
	current, err := r.GuestVisibility(ctx)
	if err != nil {
		return fmt.Errorf("read guest visibility: %w", err)
	}
	if current == nil {
		current = map[string]bool{}
	}
	current[field] = visible
	blob, err := json.Marshal(current)
	if err != nil {
		return fmt.Errorf("encode guest visibility: %w", err)
	}
	return r.Set(ctx, "default_guest_visibility", string(blob))
}
