package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tirai/ronce/internal/domain"
)

// ---- Kinds ----

func (db *DB) ListResourceKinds(ctx context.Context) ([]domain.Kind, error) {
	rows, err := db.Read.QueryContext(ctx,
		`SELECT id, name, description, built_in, osi_layer, created_at
		 FROM resource_kinds ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Kind{}
	for rows.Next() {
		var k domain.Kind
		var bi int
		var createdAt string
		if err := rows.Scan(&k.ID, &k.Name, &k.Description, &bi, &k.OSILayer, &createdAt); err != nil {
			return nil, err
		}
		k.BuiltIn = bi == 1
		k.CreatedAt, _ = parseTime(createdAt)
		out = append(out, k)
	}
	return out, rows.Err()
}

func (db *DB) ListRelationshipKinds(ctx context.Context) ([]domain.Kind, error) {
	return db.listKinds(ctx, "relationship_kinds")
}

func (db *DB) listKinds(ctx context.Context, table string) ([]domain.Kind, error) {
	rows, err := db.Read.QueryContext(ctx,
		`SELECT id, name, description, built_in, created_at FROM `+table+` ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Kind{}
	for rows.Next() {
		var k domain.Kind
		var bi int
		var createdAt string
		if err := rows.Scan(&k.ID, &k.Name, &k.Description, &bi, &createdAt); err != nil {
			return nil, err
		}
		k.BuiltIn = bi == 1
		k.CreatedAt, _ = parseTime(createdAt)
		out = append(out, k)
	}
	return out, rows.Err()
}

func (db *DB) CreateResourceKind(ctx context.Context, k *domain.Kind) error {
	return db.inWriteTx(ctx, func(tx *sql.Tx) error {
		layer := k.OSILayer
		if layer == "" {
			layer = domain.LayerInfra
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO resource_kinds (id, name, description, built_in, osi_layer, created_at)
			 VALUES (?,?,?,0,?,?)`,
			k.ID, k.Name, k.Description, layer, now())
		if isUniqueViolation(err) {
			return domain.NewErr(409, "conflict", "kind already exists")
		}
		return err
	})
}

func (db *DB) CreateRelationshipKind(ctx context.Context, k *domain.Kind) error {
	return db.createKind(ctx, "relationship_kinds", k)
}

func (db *DB) createKind(ctx context.Context, table string, k *domain.Kind) error {
	return db.inWriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO `+table+` (id, name, description, built_in, created_at) VALUES (?,?,?,0,?)`,
			k.ID, k.Name, k.Description, now())
		if isUniqueViolation(err) {
			return domain.NewErr(409, "conflict", "kind already exists")
		}
		return err
	})
}

// ---- Audit ----

func InsertAudit(ctx context.Context, tx *sql.Tx, e *domain.AuditEvent) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_events
		(id, actor_id, actor_type, actor_name, action, entity_type, entity_id,
		 request_id, before, after, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		e.ID, e.ActorID, e.ActorType, e.ActorName, e.Action, e.EntityType,
		e.EntityID, e.RequestID, nullStr(e.Before), nullStr(e.After), now())
	return err
}

func nullStr(raw json.RawMessage) sql.NullString {
	if len(raw) == 0 {
		return sql.NullString{}
	}
	return sql.NullString{String: string(raw), Valid: true}
}

// AuditFilter filters the audit log.
type AuditFilter struct {
	EntityType string
	EntityID   string
	ActorID    string
	Action     string
	Since      string
	Until      string
	Cursor     string
	Limit      int
}

func (db *DB) ListAuditEvents(ctx context.Context, f AuditFilter) (*Page[domain.AuditEvent], error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var where []string
	var args []any
	if f.EntityType != "" {
		where = append(where, "entity_type = ?")
		args = append(args, f.EntityType)
	}
	if f.EntityID != "" {
		where = append(where, "entity_id = ?")
		args = append(args, f.EntityID)
	}
	if f.ActorID != "" {
		where = append(where, "actor_id = ?")
		args = append(args, f.ActorID)
	}
	if f.Action != "" {
		where = append(where, "action = ?")
		args = append(args, f.Action)
	}
	if f.Since != "" {
		where = append(where, "created_at >= ?")
		args = append(args, f.Since)
	}
	if f.Until != "" {
		where = append(where, "created_at <= ?")
		args = append(args, f.Until)
	}
	// newest first; cursor walks backwards
	if f.Cursor != "" {
		ca, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, domain.NewErr(400, "invalid_cursor", "invalid pagination cursor")
		}
		where = append(where, "(created_at < ? OR (created_at = ? AND id < ?))")
		args = append(args, ca, ca, id)
	}
	w := "1=1"
	if len(where) > 0 {
		w = strings.Join(where, " AND ")
	}
	q := fmt.Sprintf(`SELECT id, actor_id, actor_type, actor_name, action, entity_type,
		entity_id, request_id, before, after, created_at
		FROM audit_events WHERE %s ORDER BY created_at DESC, id DESC LIMIT ?`, w)
	args = append(args, limit+1)

	rows, err := db.Read.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := &Page[domain.AuditEvent]{Data: []domain.AuditEvent{}}
	var lastCreated, lastID string
	for rows.Next() {
		var e domain.AuditEvent
		var before, after sql.NullString
		var createdAt string
		err := rows.Scan(&e.ID, &e.ActorID, &e.ActorType, &e.ActorName,
			&e.Action, &e.EntityType, &e.EntityID, &e.RequestID,
			&before, &after, &createdAt)
		if err != nil {
			return nil, err
		}
		if before.Valid {
			e.Before = json.RawMessage(before.String)
		}
		if after.Valid {
			e.After = json.RawMessage(after.String)
		}
		e.CreatedAt, _ = parseTime(createdAt)
		if len(out.Data) == limit {
			out.HasMore = true
			out.NextCursor = encodeCursor(lastCreated, lastID)
			return out, nil
		}
		out.Data = append(out.Data, e)
		lastCreated, lastID = createdAt, e.ID
	}
	return out, rows.Err()
}

// ---- Idempotency ----

// IdemRecord is a stored idempotent response.
type IdemRecord struct {
	RequestHash string
	StatusCode  int
	Response    []byte
}

// GetIdempotencyKey fetches a stored response for (key, actor, endpoint).
func (db *DB) GetIdempotencyKey(ctx context.Context, key, actorID, endpoint string) (*IdemRecord, error) {
	return scanIdem(db.Read.QueryRowContext(ctx,
		`SELECT request_hash, status_code, response FROM idempotency_keys
		 WHERE key=? AND actor_id=? AND endpoint=?`, key, actorID, endpoint))
}

// GetIdempotencyKeyTx is the in-transaction variant. Callers performing
// check-then-act on the write pool MUST use this: the write pool is a
// single connection, so a lookup inside the mutation's transaction sees
// the latest committed state and cannot race another writer.
func GetIdempotencyKeyTx(ctx context.Context, tx *sql.Tx, key, actorID, endpoint string) (*IdemRecord, error) {
	return scanIdem(tx.QueryRowContext(ctx,
		`SELECT request_hash, status_code, response FROM idempotency_keys
		 WHERE key=? AND actor_id=? AND endpoint=?`, key, actorID, endpoint))
}

func scanIdem(row *sql.Row) (*IdemRecord, error) {
	var rec IdemRecord
	var resp string
	err := row.Scan(&rec.RequestHash, &rec.StatusCode, &resp)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.Response = []byte(resp)
	return &rec, nil
}

// PutIdempotencyKey stores the response inside tx. A conflicting insert
// means the caller skipped GetIdempotencyKeyTx — a bug, not a race — so
// it is reported rather than ignored.
func PutIdempotencyKey(ctx context.Context, tx *sql.Tx, key, actorID, endpoint, reqHash string, status int, resp []byte) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO idempotency_keys
			(key, actor_id, endpoint, request_hash, status_code, response, created_at)
			VALUES (?,?,?,?,?,?,?)`,
		key, actorID, endpoint, reqHash, status, string(resp), now())
	if isUniqueViolation(err) {
		return domain.NewErr(409, "idempotency_conflict",
			"idempotency key was already used")
	}
	return err
}
