package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tirai/ronce/internal/domain"
)

// ScratchpadFilter carries list criteria.
type ScratchpadFilter struct {
	Query           string
	IncludeArchived bool
	Cursor          string
	Limit           int
}

const scratchpadCols = `id, title, document, source, created_by_actor_id,
	created_by_actor_type, created_by_actor_name, version, created_at,
	updated_at, archived_at`

func scanScratchpadSummary(row interface{ Scan(...any) error }) (*domain.ScratchpadSummary, error) {
	var sp domain.ScratchpadSummary
	var createdAt, updatedAt string
	var archivedAt sql.NullString
	err := row.Scan(&sp.ID, &sp.Title, &sp.Source,
		&sp.CreatedByActorID, &sp.CreatedByActorType, &sp.CreatedByActorName,
		&sp.Version, &createdAt, &updatedAt, &archivedAt)
	if err != nil {
		return nil, err
	}
	sp.CreatedAt, _ = parseTime(createdAt)
	sp.UpdatedAt, _ = parseTime(updatedAt)
	if archivedAt.Valid && archivedAt.String != "" {
		if t, err := parseTime(archivedAt.String); err == nil {
			sp.ArchivedAt = &t
		}
	}
	return &sp, nil
}

func scanScratchpad(row interface{ Scan(...any) error }) (*domain.Scratchpad, error) {
	var sp domain.Scratchpad
	var doc, createdAt, updatedAt string
	var archivedAt sql.NullString
	err := row.Scan(&sp.ID, &sp.Title, &doc, &sp.Source,
		&sp.CreatedByActorID, &sp.CreatedByActorType, &sp.CreatedByActorName,
		&sp.Version, &createdAt, &updatedAt, &archivedAt)
	if err != nil {
		return nil, err
	}
	sp.Document = json.RawMessage(doc)
	sp.CreatedAt, _ = parseTime(createdAt)
	sp.UpdatedAt, _ = parseTime(updatedAt)
	if archivedAt.Valid && archivedAt.String != "" {
		if t, err := parseTime(archivedAt.String); err == nil {
			sp.ArchivedAt = &t
		}
	}
	return &sp, nil
}

// ListScratchpads returns scratchpad summaries matching the filter. The
// canonical document can be large and is deliberately not selected here.
// Archived rows are hidden unless IncludeArchived is set.
func (db *DB) ListScratchpads(ctx context.Context, f ScratchpadFilter) (*Page[domain.ScratchpadSummary], error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	where := []string{"1 = 1"}
	var args []any
	if !f.IncludeArchived {
		where = append(where, "archived_at IS NULL")
	}
	if f.Query != "" {
		where = append(where, "instr(lower(title), lower(?)) > 0")
		args = append(args, f.Query)
	}
	if f.Cursor != "" {
		ua, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, domain.NewErr(400, "invalid_cursor", "invalid pagination cursor")
		}
		where = append(where, "(updated_at < ? OR (updated_at = ? AND id < ?))")
		args = append(args, ua, ua, id)
	}
	summaryCols := `id, title, source, created_by_actor_id,
		created_by_actor_type, created_by_actor_name, version, created_at,
		updated_at, archived_at`
	q := fmt.Sprintf(`SELECT %s FROM scratchpads WHERE %s
		ORDER BY updated_at DESC, id DESC LIMIT ?`, summaryCols, strings.Join(where, " AND "))
	args = append(args, limit+1)

	rows, err := db.Read.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := &Page[domain.ScratchpadSummary]{Data: []domain.ScratchpadSummary{}}
	var lastUpdated, lastID string
	for rows.Next() {
		sp, err := scanScratchpadSummary(rows)
		if err != nil {
			return nil, err
		}
		updated := formatTime(sp.UpdatedAt)
		if len(out.Data) == limit {
			out.HasMore = true
			out.NextCursor = encodeCursor(lastUpdated, lastID)
			return out, nil
		}
		out.Data = append(out.Data, *sp)
		lastUpdated, lastID = updated, sp.ID
	}
	return out, rows.Err()
}

// GetScratchpad returns one scratchpad by ID, including archived rows.
func (db *DB) GetScratchpad(ctx context.Context, id string) (*domain.Scratchpad, error) {
	row := db.Read.QueryRowContext(ctx,
		`SELECT `+scratchpadCols+` FROM scratchpads WHERE id = ?`, id)
	sp, err := scanScratchpad(row)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	return sp, err
}

// GetScratchpadInTx returns one scratchpad inside a write transaction.
func GetScratchpadInTx(ctx context.Context, tx *sql.Tx, id string) (*domain.Scratchpad, error) {
	row := tx.QueryRowContext(ctx,
		`SELECT `+scratchpadCols+` FROM scratchpads WHERE id = ?`, id)
	sp, err := scanScratchpad(row)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	return sp, err
}

// CreateScratchpad inserts a scratchpad inside tx.
func CreateScratchpad(ctx context.Context, tx *sql.Tx, sp *domain.Scratchpad) (*domain.Scratchpad, error) {
	ts := now()
	_, err := tx.ExecContext(ctx, `INSERT INTO scratchpads
		(id, title, document, source, created_by_actor_id, created_by_actor_type,
		 created_by_actor_name, version, created_at, updated_at, archived_at)
		VALUES (?,?,?,?,?,?,?,1,?,?,NULL)`,
		sp.ID, sp.Title, string(sp.Document), sp.Source,
		sp.CreatedByActorID, sp.CreatedByActorType, sp.CreatedByActorName, ts, ts)
	if err != nil {
		return nil, err
	}
	sp.Version = 1
	sp.CreatedAt, _ = parseTime(ts)
	sp.UpdatedAt, _ = parseTime(ts)
	return sp, nil
}

// UpdateScratchpadInTx writes title/document/archive state with optimistic
// concurrency. sp.Version must be the version read before mutation.
func UpdateScratchpadInTx(ctx context.Context, tx *sql.Tx, sp *domain.Scratchpad) error {
	ts := now()
	var archivedAt sql.NullString
	if sp.ArchivedAt != nil {
		archivedAt = sql.NullString{String: formatTime(*sp.ArchivedAt), Valid: true}
	}
	res, err := tx.ExecContext(ctx, `UPDATE scratchpads SET
		title=?, document=?, version=version+1, updated_at=?, archived_at=?
		WHERE id=? AND version=?`,
		sp.Title, string(sp.Document), ts, archivedAt, sp.ID, sp.Version)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrVersionConflict
	}
	sp.Version++
	sp.UpdatedAt, _ = parseTime(ts)
	return nil
}
