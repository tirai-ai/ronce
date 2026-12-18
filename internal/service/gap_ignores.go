package service

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/store/sqlite"
)

type GapIgnoreInput struct {
	Reason    string     `json:"reason,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

func validGapIssue(issue string) bool {
	switch issue {
	case "missing_owner", "unknown_status", "missing_backup_documentation", "stale_verification":
		return true
	}
	return false
}

func backupCheckApplies(kind string) bool {
	return kind == "server" || kind == "vm" || kind == "database" || kind == "service"
}

func (s *Service) IgnoreGap(ctx context.Context, actor domain.Actor, requestID, id, issue string, in GapIgnoreInput) (*sqlite.GapIgnore, error) {
	if !actor.Can(domain.PermGraphWrite) {
		return nil, domain.NewErr(403, "forbidden", "write scope or editor role required")
	}
	if !validGapIssue(issue) {
		return nil, domain.NewErr(422, "invalid_issue", "unknown documentation gap issue")
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.Reason) > 2000 {
		return nil, domain.NewErr(422, "validation", "reason must be at most 2000 bytes")
	}
	if in.ExpiresAt != nil {
		expires := in.ExpiresAt.UTC().Truncate(time.Millisecond)
		if !expires.After(now) {
			return nil, domain.NewErr(422, "validation", "expires_at must be in the future")
		}
		in.ExpiresAt = &expires
	}
	g := &sqlite.GapIgnore{ResourceID: id, Issue: issue, Reason: in.Reason, ExpiresAt: in.ExpiresAt,
		ActorID: actor.ID, ActorType: actor.Type, ActorName: actor.Name, CreatedAt: now}
	err := s.inWriteTx(ctx, func(tx *sql.Tx) error {
		r, deleted, err := sqlite.GetResourceInTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if deleted {
			return domain.ErrNotFound
		}
		if issue == "missing_backup_documentation" && !backupCheckApplies(r.Kind) {
			return domain.NewErr(422, "invalid_issue", "backup documentation check does not apply to this resource kind")
		}
		before, err := sqlite.GetGapIgnoreInTx(ctx, tx, id, issue)
		if err != nil {
			return err
		}
		if before != nil && before.Reason == g.Reason && sameExpiry(before.ExpiresAt, g.ExpiresAt) {
			g = before
			return nil
		}
		if err := sqlite.SetGapIgnoreInTx(ctx, tx, g); err != nil {
			return err
		}
		return audit(ctx, tx, actor, requestID, "ignore_gap", "resource", id, before, g)
	})
	if err != nil {
		return nil, err
	}
	return g, nil
}

func sameExpiry(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func (s *Service) RestoreGap(ctx context.Context, actor domain.Actor, requestID, id, issue string) error {
	if !actor.Can(domain.PermGraphWrite) {
		return domain.NewErr(403, "forbidden", "write scope or editor role required")
	}
	if !validGapIssue(issue) {
		return domain.NewErr(422, "invalid_issue", "unknown documentation gap issue")
	}
	return s.inWriteTx(ctx, func(tx *sql.Tx) error {
		_, deleted, err := sqlite.GetResourceInTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if deleted {
			return domain.ErrNotFound
		}
		before, err := sqlite.GetGapIgnoreInTx(ctx, tx, id, issue)
		if err != nil || before == nil {
			return err
		}
		if err := sqlite.DeleteGapIgnoreInTx(ctx, tx, id, issue); err != nil {
			return err
		}
		return audit(ctx, tx, actor, requestID, "restore_gap", "resource", id, before, nil)
	})
}
