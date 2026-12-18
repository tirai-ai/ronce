package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/tirai/ronce/internal/domain"
)

// ResourceFilter carries list/search criteria.
type ResourceFilter struct {
	Kind        string
	Environment string
	Status      string
	Owner       string
	Tag         string
	Layer       string   // OSI layer of the resource's kind
	Query       string   // FTS query
	IDs         []string // non-nil restricts results to this ID set (empty = no rows)
	Cursor      string
	Limit       int
}

// Page is a cursor-paginated result.
type Page[T any] struct {
	Data       []T
	NextCursor string
	HasMore    bool
}

const resourceCols = `id, kind, name, description, environment, status,
	owner, criticality, tags, properties, source, verified_at, version,
	created_at, updated_at`

func scanResource(row interface{ Scan(...any) error }) (*domain.Resource, error) {
	var r domain.Resource
	var tags, createdAt, updatedAt string
	var props string
	var vAt sql.NullString
	err := row.Scan(&r.ID, &r.Kind, &r.Name, &r.Description, &r.Environment,
		&r.Status, &r.Owner, &r.Criticality, &tags, &props, &r.Source,
		&vAt, &r.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(tags), &r.Tags); err != nil {
		r.Tags = []string{}
	}
	r.Properties = json.RawMessage(props)
	if vAt.Valid && vAt.String != "" {
		if t, err := parseTime(vAt.String); err == nil {
			r.VerifiedAt = &t
		}
	}
	r.CreatedAt, _ = parseTime(createdAt)
	r.UpdatedAt, _ = parseTime(updatedAt)
	return &r, nil
}

// ftsQuery converts a free-text query into a safe FTS5 expression. Each
// whitespace-separated term becomes a double-quoted phrase with a trailing
// prefix wildcard ("web"* "02"*), AND-combined. Quoting keeps user input out
// of FTS syntax: hyphens, colons, parens and operators stay literal, and
// embedded quotes are stripped rather than risk unbalanced quoting.
func ftsQuery(s string) string {
	var terms []string
	for _, t := range strings.Fields(s) {
		if t = strings.ReplaceAll(t, `"`, ""); t != "" {
			terms = append(terms, `"`+t+`"*`)
		}
	}
	return strings.Join(terms, " ")
}

// ListResources returns active resources matching the filter.
func (db *DB) ListResources(ctx context.Context, f ResourceFilter) (*Page[domain.Resource], error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var where []string
	var args []any
	where = append(where, "deleted_at IS NULL")

	if f.Kind != "" {
		where = append(where, "kind = ?")
		args = append(args, f.Kind)
	}
	if f.Environment != "" {
		where = append(where, "environment = ?")
		args = append(args, f.Environment)
	}
	if f.Status != "" {
		where = append(where, "status = ?")
		args = append(args, f.Status)
	}
	if f.Owner != "" {
		where = append(where, "owner = ?")
		args = append(args, f.Owner)
	}
	if f.Tag != "" {
		where = append(where, "EXISTS (SELECT 1 FROM json_each(resources.tags) je WHERE je.value = ?)")
		args = append(args, f.Tag)
	}
	if f.Layer != "" {
		where = append(where,
			"kind IN (SELECT name FROM resource_kinds WHERE osi_layer = ?)")
		args = append(args, f.Layer)
	}
	if f.IDs != nil {
		if len(f.IDs) == 0 {
			where = append(where, "1 = 0")
		} else {
			ph := strings.TrimSuffix(strings.Repeat("?,", len(f.IDs)), ",")
			where = append(where, "id IN ("+ph+")")
			for _, id := range f.IDs {
				args = append(args, id)
			}
		}
	}
	if q := ftsQuery(f.Query); q != "" {
		// FTS5 match on the external-content table joined by rowid.
		where = append(where,
			"rowid IN (SELECT rowid FROM resources_fts WHERE resources_fts MATCH ?)")
		args = append(args, q)
	}
	if f.Cursor != "" {
		ca, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, domain.NewErr(400, "invalid_cursor", "invalid pagination cursor")
		}
		where = append(where, "(created_at > ? OR (created_at = ? AND id > ?))")
		args = append(args, ca, ca, id)
	}

	q := fmt.Sprintf(`SELECT %s FROM resources WHERE %s
		ORDER BY created_at, id LIMIT ?`, resourceCols, strings.Join(where, " AND "))
	args = append(args, limit+1)

	rows, err := db.Read.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := &Page[domain.Resource]{Data: []domain.Resource{}}
	var lastCreated, lastID string
	for rows.Next() {
		var r *domain.Resource
		var createdAt string
		// scan manually to also grab created_at string for the cursor
		var tags, props, createdAtS, updatedAtS string
		var vAt sql.NullString
		r = &domain.Resource{}
		err := rows.Scan(&r.ID, &r.Kind, &r.Name, &r.Description, &r.Environment,
			&r.Status, &r.Owner, &r.Criticality, &tags, &props, &r.Source,
			&vAt, &r.Version, &createdAtS, &updatedAtS)
		if err != nil {
			return nil, err
		}
		createdAt = createdAtS
		_ = json.Unmarshal([]byte(tags), &r.Tags)
		r.Properties = json.RawMessage(props)
		if vAt.Valid && vAt.String != "" {
			if t, err := parseTime(vAt.String); err == nil {
				r.VerifiedAt = &t
			}
		}
		r.CreatedAt, _ = parseTime(createdAtS)
		r.UpdatedAt, _ = parseTime(updatedAtS)

		if len(out.Data) == limit {
			out.HasMore = true
			out.NextCursor = encodeCursor(lastCreated, lastID)
			return out, nil
		}
		out.Data = append(out.Data, *r)
		lastCreated, lastID = createdAt, r.ID
	}
	return out, rows.Err()
}

// GetResource returns one active resource by ID.
func (db *DB) GetResource(ctx context.Context, id string) (*domain.Resource, error) {
	row := db.Read.QueryRowContext(ctx,
		`SELECT `+resourceCols+` FROM resources WHERE id = ? AND deleted_at IS NULL`, id)
	r, err := scanResource(row)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	return r, err
}

// GetResourcesAny returns resources by ID including soft-deleted (for export/audit).
func (db *DB) GetResourceAny(ctx context.Context, id string) (*domain.Resource, *time.Time, error) {
	row := db.Read.QueryRowContext(ctx,
		`SELECT `+resourceCols+`, deleted_at FROM resources WHERE id = ?`, id)
	var r *domain.Resource
	var deletedAt sql.NullString
	err := func() error {
		var tags, props, createdAtS, updatedAtS string
		var vAt sql.NullString
		r = &domain.Resource{}
		err := row.Scan(&r.ID, &r.Kind, &r.Name, &r.Description, &r.Environment,
			&r.Status, &r.Owner, &r.Criticality, &tags, &props, &r.Source,
			&vAt, &r.Version, &createdAtS, &updatedAtS, &deletedAt)
		if err != nil {
			return err
		}
		_ = json.Unmarshal([]byte(tags), &r.Tags)
		r.Properties = json.RawMessage(props)
		if vAt.Valid && vAt.String != "" {
			if t, err := parseTime(vAt.String); err == nil {
				r.VerifiedAt = &t
			}
		}
		r.CreatedAt, _ = parseTime(createdAtS)
		r.UpdatedAt, _ = parseTime(updatedAtS)
		return nil
	}()
	if err == sql.ErrNoRows {
		return nil, nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	var del *time.Time
	if deletedAt.Valid && deletedAt.String != "" {
		if t, err := parseTime(deletedAt.String); err == nil {
			del = &t
		}
	}
	return r, del, nil
}

// CreateResourceParams is the write shape for a new resource.
type CreateResourceParams struct {
	ID          string
	Kind        string
	Name        string
	Description string
	Environment string
	Status      string
	Owner       string
	Criticality string
	Tags        []string
	Properties  json.RawMessage
	Source      string
	VerifiedAt  *time.Time
}

// CreateResource inserts a resource inside tx.
func CreateResource(ctx context.Context, tx *sql.Tx, p CreateResourceParams) (*domain.Resource, error) {
	tags := "[]"
	if p.Tags != nil {
		b, _ := json.Marshal(p.Tags)
		tags = string(b)
	}
	props := "{}"
	if len(p.Properties) > 0 {
		props = string(p.Properties)
	}
	if p.Status == "" {
		p.Status = domain.StatusUnknown
	}
	var verifiedAt sql.NullString
	if p.VerifiedAt != nil {
		verifiedAt = sql.NullString{String: formatTime(*p.VerifiedAt), Valid: true}
	}
	now := now()
	_, err := tx.ExecContext(ctx, `INSERT INTO resources
		(id, kind, name, description, environment, status, owner, criticality,
		 tags, properties, source, verified_at, version, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,1,?,?)`,
		p.ID, p.Kind, p.Name, p.Description, p.Environment, p.Status,
		p.Owner, p.Criticality, tags, props, p.Source, verifiedAt, now, now)
	if err != nil {
		return nil, err
	}
	return &domain.Resource{
		ID: p.ID, Kind: p.Kind, Name: p.Name, Description: p.Description,
		Environment: p.Environment, Status: p.Status, Owner: p.Owner,
		Criticality: p.Criticality, Tags: p.Tags, Properties: p.Properties,
		Source: p.Source, VerifiedAt: p.VerifiedAt, Version: 1,
		CreatedAt: mustParse(now), UpdatedAt: mustParse(now),
	}, nil
}

// GetResourceInTx returns the current row (or soft-deleted) inside tx for
// version checks and audit before-images.
func GetResourceInTx(ctx context.Context, tx *sql.Tx, id string) (*domain.Resource, bool, error) {
	row := tx.QueryRowContext(ctx,
		`SELECT `+resourceCols+`, deleted_at FROM resources WHERE id = ?`, id)
	var r domain.Resource
	var tags, props, createdAtS, updatedAtS string
	var vAt, deletedAt sql.NullString
	err := row.Scan(&r.ID, &r.Kind, &r.Name, &r.Description, &r.Environment,
		&r.Status, &r.Owner, &r.Criticality, &tags, &props, &r.Source,
		&vAt, &r.Version, &createdAtS, &updatedAtS, &deletedAt)
	if err == sql.ErrNoRows {
		return nil, false, domain.ErrNotFound
	}
	if err != nil {
		return nil, false, err
	}
	_ = json.Unmarshal([]byte(tags), &r.Tags)
	r.Properties = json.RawMessage(props)
	if vAt.Valid && vAt.String != "" {
		if t, err := parseTime(vAt.String); err == nil {
			r.VerifiedAt = &t
		}
	}
	r.CreatedAt, _ = parseTime(createdAtS)
	r.UpdatedAt, _ = parseTime(updatedAtS)
	return &r, deletedAt.Valid, nil
}

// UpdateResourceInTx applies a patch. Fields are pre-merged by the caller.
func UpdateResourceInTx(ctx context.Context, tx *sql.Tx, r *domain.Resource) error {
	tags, _ := json.Marshal(r.Tags)
	ts := now()
	res, err := tx.ExecContext(ctx, `UPDATE resources SET
		kind=?, name=?, description=?, environment=?, status=?, owner=?,
		criticality=?, tags=?, properties=?, verified_at=?, source=?,
		version=version+1, updated_at=?
		WHERE id=? AND version=? AND deleted_at IS NULL`,
		r.Kind, r.Name, r.Description, r.Environment, r.Status, r.Owner,
		r.Criticality, string(tags), string(r.Properties),
		timePtrToNull(r.VerifiedAt), r.Source, ts, r.ID, r.Version)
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

// SoftDeleteResourceInTx marks a resource deleted and soft-deletes all
// incident edges in the same transaction.
func SoftDeleteResourceInTx(ctx context.Context, tx *sql.Tx, id string) (edgeIDs []string, err error) {
	ts := now()
	res, err := tx.ExecContext(ctx,
		`UPDATE resources SET deleted_at=?, updated_at=? WHERE id=? AND deleted_at IS NULL`,
		ts, ts, id)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, domain.ErrNotFound
	}
	rows, err := tx.QueryContext(ctx,
		`UPDATE relationships SET deleted_at=?, updated_at=?
		 WHERE deleted_at IS NULL AND (source_id=? OR target_id=?)
		 RETURNING id`, ts, ts, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var eid string
		if err := rows.Scan(&eid); err != nil {
			return nil, err
		}
		edgeIDs = append(edgeIDs, eid)
	}
	return edgeIDs, rows.Err()
}

// KindExists checks resource_kinds.
func (db *DB) KindExists(ctx context.Context, name string) (bool, error) {
	var n int
	err := db.Read.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM resource_kinds WHERE name = ?", name).Scan(&n)
	return n > 0, err
}

// RelKindExists checks relationship_kinds.
func (db *DB) RelKindExists(ctx context.Context, name string) (bool, error) {
	var n int
	err := db.Read.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM relationship_kinds WHERE name = ?", name).Scan(&n)
	return n > 0, err
}

// ResourcesExist returns the subset of ids that exist and are active.
func (db *DB) ResourcesExist(ctx context.Context, ids ...string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := db.Read.QueryContext(ctx,
		`SELECT id FROM resources WHERE deleted_at IS NULL AND id IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// ResourcesExistTx is the in-transaction variant.
func (db *DB) ResourcesExistTx(ctx context.Context, tx *sql.Tx, ids ...string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id FROM resources WHERE deleted_at IS NULL AND id IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// AllResourcesTx returns every active resource inside tx — used with
// InReadTx to export a consistent snapshot alongside the edge scan.
func AllResourcesTx(ctx context.Context, tx *sql.Tx) ([]domain.Resource, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT `+resourceCols+` FROM resources WHERE deleted_at IS NULL
		 ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Resource{}
	for rows.Next() {
		r, err := scanResource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// RecentResources returns the most recently updated active resources.
func (db *DB) RecentResources(ctx context.Context, limit int) ([]*domain.Resource, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := db.Read.QueryContext(ctx,
		`SELECT `+resourceCols+` FROM resources WHERE deleted_at IS NULL
		 ORDER BY updated_at DESC, id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*domain.Resource{}
	for rows.Next() {
		r, err := scanResource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountResources returns dashboard counts.
func (db *DB) CountResources(ctx context.Context) (map[string]int, error) {
	out := map[string]int{}
	rows, err := db.Read.QueryContext(ctx,
		`SELECT kind, COUNT(*) FROM resources WHERE deleted_at IS NULL GROUP BY kind`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

func mustParse(s string) time.Time {
	t, _ := parseTime(s)
	return t
}

func timePtrToNull(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: formatTime(*t), Valid: true}
}
