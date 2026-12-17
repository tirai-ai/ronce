package service

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"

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

// CreateResourceKind registers a custom resource kind (editor+).
// osiLayer selects the stratified-view band; empty means infra.
func (s *Service) CreateResourceKind(ctx context.Context, actor domain.Actor, name, description, osiLayer, requestID string) (*domain.Kind, error) {
	if !actor.CanMutate() {
		return nil, domain.NewErr(403, "forbidden", "write scope or editor role required")
	}
	if !domain.ValidKindName(name) {
		return nil, domain.NewErr(422, "validation",
			"kind name must match ^[a-z][a-z0-9_]{0,63}$")
	}
	if !domain.ValidOSILayer(osiLayer) {
		return nil, domain.NewErr(422, "validation",
			"osi_layer must be one of infra, L3, L4, L7")
	}
	if osiLayer == "" {
		osiLayer = domain.LayerInfra
	}
	k := &domain.Kind{ID: uuid.NewString(), Name: name, Description: description,
		OSILayer: osiLayer, CreatedAt: time.Now().UTC()}
	if err := s.db.CreateResourceKind(ctx, k); err != nil {
		return nil, err
	}
	_ = s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		return audit(ctx, tx, actor, requestID, "create", "resource_kind", k.ID, nil, k)
	})
	return k, nil
}

// CreateRelationshipKind registers a custom relationship kind.
func (s *Service) CreateRelationshipKind(ctx context.Context, actor domain.Actor, name, description, requestID string) (*domain.Kind, error) {
	if !actor.CanMutate() {
		return nil, domain.NewErr(403, "forbidden", "write scope or editor role required")
	}
	if !domain.ValidKindName(name) {
		return nil, domain.NewErr(422, "validation",
			"kind name must match ^[a-z][a-z0-9_]{0,63}$")
	}
	k := &domain.Kind{ID: uuid.NewString(), Name: name, Description: description, CreatedAt: time.Now().UTC()}
	if err := s.db.CreateRelationshipKind(ctx, k); err != nil {
		return nil, err
	}
	_ = s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		return audit(ctx, tx, actor, requestID, "create", "relationship_kind", k.ID, nil, k)
	})
	return k, nil
}

// ListAuditEvents returns the audit log (admin session or audit scope).
func (s *Service) ListAuditEvents(ctx context.Context, actor domain.Actor, f sqlite.AuditFilter) (*sqlite.Page[domain.AuditEvent], error) {
	if !actor.CanAudit() {
		return nil, domain.NewErr(403, "forbidden", "audit scope or admin role required")
	}
	return s.db.ListAuditEvents(ctx, f)
}
