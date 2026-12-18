package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tirai/ronce/internal/domain"
)

const relCols = `id, source_id, target_id, kind, properties, source,
	version, created_at, updated_at`

// RelationshipFilter carries list criteria.
type RelationshipFilter struct {
	ResourceID string // either endpoint
	SourceID   string
	TargetID   string
	Kind       string
	Cursor     string
	Limit      int
}

func scanRel(row interface{ Scan(...any) error }) (*domain.Relationship, error) {
	var r domain.Relationship
	var props, createdAt, updatedAt string
	err := row.Scan(&r.ID, &r.SourceID, &r.TargetID, &r.Kind, &props,
		&r.Source, &r.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	r.Properties = json.RawMessage(props)
	r.CreatedAt, _ = parseTime(createdAt)
	r.UpdatedAt, _ = parseTime(updatedAt)
	return &r, nil
}

func (db *DB) ListRelationships(ctx context.Context, f RelationshipFilter) (*Page[domain.Relationship], error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var where []string
	var args []any
	where = append(where, "deleted_at IS NULL")
	if f.ResourceID != "" {
		where = append(where, "(source_id = ? OR target_id = ?)")
		args = append(args, f.ResourceID, f.ResourceID)
	}
	if f.SourceID != "" {
		where = append(where, "source_id = ?")
		args = append(args, f.SourceID)
	}
	if f.TargetID != "" {
		where = append(where, "target_id = ?")
		args = append(args, f.TargetID)
	}
	if f.Kind != "" {
		where = append(where, "kind = ?")
		args = append(args, f.Kind)
	}
	if f.Cursor != "" {
		ca, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, domain.NewErr(400, "invalid_cursor", "invalid pagination cursor")
		}
		where = append(where, "(created_at > ? OR (created_at = ? AND id > ?))")
		args = append(args, ca, ca, id)
	}
	q := fmt.Sprintf(`SELECT %s FROM relationships WHERE %s
		ORDER BY created_at, id LIMIT ?`, relCols, strings.Join(where, " AND "))
	args = append(args, limit+1)

	rows, err := db.Read.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := &Page[domain.Relationship]{Data: []domain.Relationship{}}
	var lastCreated, lastID string
	for rows.Next() {
		var r domain.Relationship
		var props, createdAtS, updatedAtS string
		err := rows.Scan(&r.ID, &r.SourceID, &r.TargetID, &r.Kind, &props,
			&r.Source, &r.Version, &createdAtS, &updatedAtS)
		if err != nil {
			return nil, err
		}
		r.Properties = json.RawMessage(props)
		r.CreatedAt, _ = parseTime(createdAtS)
		r.UpdatedAt, _ = parseTime(updatedAtS)
		if len(out.Data) == limit {
			out.HasMore = true
			out.NextCursor = encodeCursor(lastCreated, lastID)
			return out, nil
		}
		out.Data = append(out.Data, r)
		lastCreated, lastID = createdAtS, r.ID
	}
	return out, rows.Err()
}

// GetRelationship returns one active edge.
func (db *DB) GetRelationship(ctx context.Context, id string) (*domain.Relationship, error) {
	row := db.Read.QueryRowContext(ctx,
		`SELECT `+relCols+` FROM relationships WHERE id = ? AND deleted_at IS NULL`, id)
	r, err := scanRel(row)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	return r, err
}

// GetRelationshipInTx fetches inside tx including deleted flag.
func GetRelationshipInTx(ctx context.Context, tx *sql.Tx, id string) (*domain.Relationship, bool, error) {
	row := tx.QueryRowContext(ctx,
		`SELECT `+relCols+`, deleted_at FROM relationships WHERE id = ?`, id)
	var r domain.Relationship
	var props, createdAtS, updatedAtS string
	var deletedAt sql.NullString
	err := row.Scan(&r.ID, &r.SourceID, &r.TargetID, &r.Kind, &props,
		&r.Source, &r.Version, &createdAtS, &updatedAtS, &deletedAt)
	if err == sql.ErrNoRows {
		return nil, false, domain.ErrNotFound
	}
	if err != nil {
		return nil, false, err
	}
	r.Properties = json.RawMessage(props)
	r.CreatedAt, _ = parseTime(createdAtS)
	r.UpdatedAt, _ = parseTime(updatedAtS)
	return &r, deletedAt.Valid, nil
}

// CreateRelationship inserts an edge inside tx. The partial unique index
// on active (source,target,kind) is the backstop for duplicates.
func CreateRelationship(ctx context.Context, tx *sql.Tx, r *domain.Relationship) error {
	props := "{}"
	if len(r.Properties) > 0 {
		props = string(r.Properties)
	}
	ts := now()
	_, err := tx.ExecContext(ctx, `INSERT INTO relationships
		(id, source_id, target_id, kind, properties, source, version, created_at, updated_at)
		VALUES (?,?,?,?,?,?,1,?,?)`,
		r.ID, r.SourceID, r.TargetID, r.Kind, props, r.Source, ts, ts)
	if err == nil {
		r.Version = 1
		r.CreatedAt, r.UpdatedAt = mustParse(ts), mustParse(ts)
	}
	return err
}

// UpdateRelationshipInTx applies a merged patch with optimistic concurrency.
func UpdateRelationshipInTx(ctx context.Context, tx *sql.Tx, r *domain.Relationship) error {
	ts := now()
	res, err := tx.ExecContext(ctx, `UPDATE relationships SET
		properties=?, version=version+1, updated_at=?
		WHERE id=? AND version=? AND deleted_at IS NULL`,
		string(r.Properties), ts, r.ID, r.Version)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrVersionConflict
	}
	r.Version++
	r.UpdatedAt = mustParse(ts)
	return nil
}

// SoftDeleteRelationshipInTx marks an edge deleted.
func SoftDeleteRelationshipInTx(ctx context.Context, tx *sql.Tx, id string) error {
	ts := now()
	res, err := tx.ExecContext(ctx,
		`UPDATE relationships SET deleted_at=?, updated_at=? WHERE id=? AND deleted_at IS NULL`,
		ts, ts, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// AllRelationshipsTx returns every active relationship inside tx — used
// with InReadTx to export a consistent snapshot alongside the node scan.
func AllRelationshipsTx(ctx context.Context, tx *sql.Tx) ([]domain.Relationship, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT `+relCols+` FROM relationships WHERE deleted_at IS NULL
		 ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Relationship{}
	for rows.Next() {
		r, err := scanRel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// Edge is a minimal graph edge for traversal.
type Edge struct {
	SourceID   string
	TargetID   string
	Kind       string
	Properties json.RawMessage
}

// LoadEdges returns all active edges, optionally restricted to kinds.
// Ordered by (created_at, id) so graph traversals feeding on this —
// BFS visit order, truncation selection — are deterministic for a
// given database state.
func (db *DB) LoadEdges(ctx context.Context, kinds ...string) ([]Edge, error) {
	q := `SELECT source_id, target_id, kind, properties FROM relationships WHERE deleted_at IS NULL`
	var args []any
	if len(kinds) > 0 {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(kinds)), ",")
		q += " AND kind IN (" + ph + ")"
		for _, k := range kinds {
			args = append(args, k)
		}
	}
	q += " ORDER BY created_at, id"
	rows, err := db.Read.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var edges []Edge
	for rows.Next() {
		var e Edge
		var props string
		if err := rows.Scan(&e.SourceID, &e.TargetID, &e.Kind, &props); err != nil {
			return nil, err
		}
		e.Properties = json.RawMessage(props)
		edges = append(edges, e)
	}
	return edges, rows.Err()
}

// EdgesForKindsInTx loads edges inside a write tx (for cycle checks).
func EdgesForKindsInTx(ctx context.Context, tx *sql.Tx, kinds ...string) ([]Edge, error) {
	q := `SELECT source_id, target_id, kind FROM relationships WHERE deleted_at IS NULL`
	var args []any
	if len(kinds) > 0 {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(kinds)), ",")
		q += " AND kind IN (" + ph + ")"
		for _, k := range kinds {
			args = append(args, k)
		}
	}
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var edges []Edge
	for rows.Next() {
		var e Edge
		if err := rows.Scan(&e.SourceID, &e.TargetID, &e.Kind); err != nil {
			return nil, err
		}
		edges = append(edges, e)
	}
	return edges, rows.Err()
}

// Neighbors returns edges incident to id in both directions with
// the joined resources for context.
func (db *DB) Neighbors(ctx context.Context, id string) ([]domain.Relationship, error) {
	rows, err := db.Read.QueryContext(ctx,
		`SELECT `+relCols+` FROM relationships
		 WHERE deleted_at IS NULL AND (source_id = ? OR target_id = ?)
		 ORDER BY created_at, id`, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Relationship{}
	for rows.Next() {
		r, err := scanRel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}
