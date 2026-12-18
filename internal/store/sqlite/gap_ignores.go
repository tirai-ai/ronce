package sqlite

import (
	"context"
	"database/sql"
	"time"
)

// GapIgnore identifies an exception to a documentation check.
type GapIgnore struct {
	ResourceID  string     `json:"resource_id"`
	Issue       string     `json:"issue"`
	Reason      string     `json:"reason"`
	ExpiresAt   *time.Time `json:"expires_at"`
	ActorID     string     `json:"actor_id"`
	ActorType   string     `json:"actor_type"`
	ActorName   string     `json:"actor_name"`
	CreatedAt   time.Time  `json:"created_at"`
	CheckPassed bool       `json:"check_passed,omitempty"`
}

const gapIgnoreColumns = "resource_id, issue, reason, expires_at, actor_id, actor_type, actor_name, created_at"

func scanGapIgnore(row interface{ Scan(...any) error }) (*GapIgnore, error) {
	var g GapIgnore
	var expires sql.NullString
	var created string
	if err := row.Scan(&g.ResourceID, &g.Issue, &g.Reason, &expires, &g.ActorID, &g.ActorType, &g.ActorName, &created); err != nil {
		return nil, err
	}
	var err error
	g.ExpiresAt, err = parseTimePtr(expires)
	if err != nil {
		return nil, err
	}
	g.CreatedAt, err = parseTime(created)
	return &g, err
}

func (db *DB) ActiveGapIgnores(ctx context.Context, at time.Time) ([]GapIgnore, error) {
	rows, err := db.Read.QueryContext(ctx, "SELECT "+gapIgnoreColumns+" FROM gap_ignores WHERE expires_at IS NULL OR expires_at > ?", formatTime(at))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GapIgnore
	for rows.Next() {
		g, err := scanGapIgnore(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *g)
	}
	return out, rows.Err()
}

func GetGapIgnoreInTx(ctx context.Context, tx *sql.Tx, id, issue string) (*GapIgnore, error) {
	g, err := scanGapIgnore(tx.QueryRowContext(ctx, "SELECT "+gapIgnoreColumns+" FROM gap_ignores WHERE resource_id = ? AND issue = ?", id, issue))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return g, err
}

func SetGapIgnoreInTx(ctx context.Context, tx *sql.Tx, g *GapIgnore) error {
	var expires any
	if g.ExpiresAt != nil {
		expires = formatTime(*g.ExpiresAt)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO gap_ignores (`+gapIgnoreColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (resource_id, issue) DO UPDATE SET reason=excluded.reason, expires_at=excluded.expires_at,
		actor_id=excluded.actor_id, actor_type=excluded.actor_type, actor_name=excluded.actor_name, created_at=excluded.created_at`,
		g.ResourceID, g.Issue, g.Reason, expires, g.ActorID, g.ActorType, g.ActorName, formatTime(g.CreatedAt))
	return err
}

func DeleteGapIgnoreInTx(ctx context.Context, tx *sql.Tx, id, issue string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM gap_ignores WHERE resource_id = ? AND issue = ?", id, issue)
	return err
}
