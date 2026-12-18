package service

import (
	"context"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/store/sqlite"
)

func (s *Service) ListResourceKinds(ctx context.Context, actor domain.Actor) ([]domain.Kind, error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	return s.db.ListResourceKinds(ctx)
}

func (s *Service) ListRelationshipKinds(ctx context.Context, actor domain.Actor) ([]domain.Kind, error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	return s.db.ListRelationshipKinds(ctx)
}

// EdgeRules returns the static edge-constraint matrix. Like the REST
// endpoint it needs no scope — the matrix is public config, not data.
func (s *Service) EdgeRules(_ context.Context, _ domain.Actor) (map[string]map[string][]string, error) {
	return domain.EdgeRules, nil
}

// ListAuditEvents returns the audit log (admin session or audit scope).
func (s *Service) ListAuditEvents(ctx context.Context, actor domain.Actor, f sqlite.AuditFilter) (*sqlite.Page[domain.AuditEvent], error) {
	if !actor.Can(domain.PermAuditRead) {
		return nil, domain.NewErr(403, "forbidden", "audit scope or admin role required")
	}
	return s.db.ListAuditEvents(ctx, f)
}
