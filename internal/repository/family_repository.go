package repository

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Toph4er/family-library/internal/models"
)

// sqliteFamilyMemberRepository is the FamilyMemberRepository implementation
// over the family_members table. The SQL is the same inline SQL the handlers
// used before the repository migration — moved, not reinvented.
type sqliteFamilyMemberRepository struct {
	db *sql.DB
}

// NewFamilyMemberRepository returns a FamilyMemberRepository backed by the DB.
func NewFamilyMemberRepository(db *sql.DB) FamilyMemberRepository {
	return &sqliteFamilyMemberRepository{db: db}
}

const familyMemberColumns = "id, name, relation, created_at, updated_at"

// List returns all family members ordered by name (the dropdown/row listings).
func (r *sqliteFamilyMemberRepository) List(ctx context.Context) ([]*models.FamilyMember, error) {
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+familyMemberColumns+" FROM family_members ORDER BY name ASC")
	if err != nil {
		return nil, fmt.Errorf("list family members: %w", err)
	}
	defer rows.Close()

	var members []*models.FamilyMember
	for rows.Next() {
		m := &models.FamilyMember{}
		if err := rows.Scan(&m.ID, &m.Name, &m.Relation, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan family member: %w", err)
		}
		members = append(members, m)
	}
	return members, rows.Err()
}

// Create inserts a family member and returns the new ID.
func (r *sqliteFamilyMemberRepository) Create(ctx context.Context, name, relation string) (int64, error) {
	result, err := r.db.ExecContext(ctx,
		"INSERT INTO family_members (name, relation) VALUES (?, ?)", name, relation)
	if err != nil {
		return 0, fmt.Errorf("create family member: %w", err)
	}
	id, _ := result.LastInsertId()
	return id, nil
}

// GetByID returns one family member (sql.ErrNoRows when absent).
func (r *sqliteFamilyMemberRepository) GetByID(ctx context.Context, id int64) (*models.FamilyMember, error) {
	m := &models.FamilyMember{}
	err := r.db.QueryRowContext(ctx,
		"SELECT "+familyMemberColumns+" FROM family_members WHERE id = ?", id).
		Scan(&m.ID, &m.Name, &m.Relation, &m.CreatedAt, &m.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("get family member %d: %w", id, err)
	}
	return m, nil
}

// Update replaces the member's name and relation.
func (r *sqliteFamilyMemberRepository) Update(ctx context.Context, id int64, name, relation string) error {
	result, err := r.db.ExecContext(ctx,
		"UPDATE family_members SET name = ?, relation = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		name, relation, id)
	if err != nil {
		return fmt.Errorf("update family member: %w", err)
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// Delete removes a family member by ID.
func (r *sqliteFamilyMemberRepository) Delete(ctx context.Context, id int64) error {
	result, err := r.db.ExecContext(ctx, "DELETE FROM family_members WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete family member: %w", err)
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		return sql.ErrNoRows
	}
	return nil
}
