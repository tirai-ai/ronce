package service

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/store/sqlite"
)

// GraphDocument is the versioned import/export format.
type GraphDocument struct {
	Version           int                   `json:"version"`
	ExportedAt        time.Time             `json:"exported_at"`
	ResourceKinds     []domain.Kind         `json:"resource_kinds,omitempty"`
	RelationshipKinds []domain.Kind         `json:"relationship_kinds,omitempty"`
	Resources         []domain.Resource     `json:"resources"`
	Relationships     []domain.Relationship `json:"relationships"`
}

// ExportGraph serializes the full active graph.
func (s *Service) ExportGraph(ctx context.Context, actor domain.Actor) (*GraphDocument, error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	doc := &GraphDocument{Version: 1, ExportedAt: time.Now().UTC()}
	kinds, err := s.db.ListResourceKinds(ctx)
	if err != nil {
		return nil, err
	}
	doc.ResourceKinds = kinds
	lk, err := s.db.ListRelationshipKinds(ctx)
	if err != nil {
		return nil, err
	}
	doc.RelationshipKinds = lk

	cursor := ""
	for {
		page, err := s.db.ListResources(ctx, sqlite.ResourceFilter{Limit: 500, Cursor: cursor})
		if err != nil {
			return nil, err
		}
		doc.Resources = append(doc.Resources, page.Data...)
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
	}
	cursor = ""
	for {
		page, err := s.db.ListRelationships(ctx, sqlite.RelationshipFilter{Limit: 500, Cursor: cursor})
		if err != nil {
			return nil, err
		}
		doc.Relationships = append(doc.Relationships, page.Data...)
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
	}
	return doc, nil
}

// ImportReport summarizes a validation or import run.
type ImportReport struct {
	Valid            bool     `json:"valid"`
	ResourcesTotal   int      `json:"resources_total"`
	EdgesTotal       int      `json:"edges_total"`
	ResourcesCreated int      `json:"resources_created"`
	EdgesCreated     int      `json:"edges_created"`
	Skipped          int      `json:"skipped"`
	Conflicts        []string `json:"conflicts"`
	Errors           []string `json:"errors"`
}

// ValidateImport checks a document without writing anything.
func (s *Service) ValidateImport(ctx context.Context, actor domain.Actor, doc *GraphDocument) (*ImportReport, error) {
	if !actor.CanMutate() {
		return nil, domain.NewErr(403, "forbidden", "write scope or editor role required")
	}
	return s.validateImport(ctx, doc), nil
}

func (s *Service) validateImport(ctx context.Context, doc *GraphDocument) *ImportReport {
	rep := &ImportReport{ResourcesTotal: len(doc.Resources), EdgesTotal: len(doc.Relationships)}
	if doc.Version != 1 {
		rep.Errors = append(rep.Errors, fmt.Sprintf("unsupported document version %d", doc.Version))
	}
	ids := map[string]bool{}
	kindNames := map[string]bool{}
	relKindNames := map[string]bool{}
	for _, k := range doc.ResourceKinds {
		kindNames[k.Name] = true
	}
	for _, k := range doc.RelationshipKinds {
		relKindNames[k.Name] = true
	}
	if rk, err := s.db.ListResourceKinds(ctx); err == nil {
		for _, k := range rk {
			kindNames[k.Name] = true
		}
	}
	if lk, err := s.db.ListRelationshipKinds(ctx); err == nil {
		for _, k := range lk {
			relKindNames[k.Name] = true
		}
	}

	for i, r := range doc.Resources {
		label := fmt.Sprintf("resources[%d] (%s)", i, r.Name)
		if r.ID == "" {
			rep.Errors = append(rep.Errors, label+": missing id")
		}
		if ids[r.ID] {
			rep.Errors = append(rep.Errors, label+": duplicate id in document")
		}
		ids[r.ID] = true
		if r.Name == "" {
			rep.Errors = append(rep.Errors, label+": missing name")
		}
		if !kindNames[r.Kind] {
			rep.Errors = append(rep.Errors, label+fmt.Sprintf(": unknown kind %q", r.Kind))
		}
		if r.Status != "" && !domain.ValidStatus(r.Status) {
			rep.Errors = append(rep.Errors, label+fmt.Sprintf(": invalid status %q", r.Status))
		}
		if len(r.Properties) > 0 {
			if err := validProperties(r.Properties); err != nil {
				rep.Errors = append(rep.Errors, label+": "+err.Error())
			}
		}
	}
	for i, e := range doc.Relationships {
		label := fmt.Sprintf("relationships[%d]", i)
		if !ids[e.SourceID] {
			rep.Errors = append(rep.Errors, label+": source_id not in document")
		}
		if !ids[e.TargetID] {
			rep.Errors = append(rep.Errors, label+": target_id not in document")
		}
		if !relKindNames[e.Kind] {
			rep.Errors = append(rep.Errors, label+fmt.Sprintf(": unknown kind %q", e.Kind))
		}
	}
	rep.Valid = len(rep.Errors) == 0
	return rep
}

// ImportGraph applies a validated document atomically. conflict policy:
// skipConflicts=false → fail the whole import on any existing ID;
// skipConflicts=true → skip existing IDs (idempotent re-import).
func (s *Service) ImportGraph(ctx context.Context, actor domain.Actor, requestID string, doc *GraphDocument, skipConflicts bool, idemKey string) (*ImportReport, error) {
	if !actor.CanMutate() {
		return nil, domain.NewErr(403, "forbidden", "write scope or editor role required")
	}
	rep := s.validateImport(ctx, doc)
	if !rep.Valid {
		return rep, domain.NewErr(422, "invalid_document", "import document failed validation")
	}

	err := s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		// Create missing custom kinds first.
		for _, k := range doc.ResourceKinds {
			if k.BuiltIn {
				continue
			}
			var n int
			if err := tx.QueryRowContext(ctx,
				"SELECT COUNT(*) FROM resource_kinds WHERE name=?", k.Name).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				layer := k.OSILayer
				if !domain.ValidOSILayer(layer) || layer == "" {
					layer = domain.LayerInfra
				}
				if _, err := tx.ExecContext(ctx,
					`INSERT INTO resource_kinds (id, name, description, built_in, osi_layer, created_at)
					 VALUES (?,?,?,0,?,?)`, k.ID, k.Name, k.Description, layer, sqlite.Now()); err != nil {
					return err
				}
			}
		}
		for _, k := range doc.RelationshipKinds {
			if k.BuiltIn {
				continue
			}
			var n int
			if err := tx.QueryRowContext(ctx,
				"SELECT COUNT(*) FROM relationship_kinds WHERE name=?", k.Name).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				if _, err := tx.ExecContext(ctx,
					`INSERT INTO relationship_kinds (id, name, description, built_in, created_at)
					 VALUES (?,?,?,0,?)`, k.ID, k.Name, k.Description, sqlite.Now()); err != nil {
					return err
				}
			}
		}
		for _, r := range doc.Resources {
			var n int
			if err := tx.QueryRowContext(ctx,
				"SELECT COUNT(*) FROM resources WHERE id=?", r.ID).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				if !skipConflicts {
					return domain.Errf(409, "conflict",
						"resource %s (%s) already exists; aborting import", r.ID, r.Name)
				}
				rep.Skipped++
				continue
			}
			if _, err := sqlite.CreateResource(ctx, tx, sqlite.CreateResourceParams{
				ID: r.ID, Kind: r.Kind, Name: r.Name, Description: r.Description,
				Environment: r.Environment, Status: r.Status, Owner: r.Owner,
				Criticality: r.Criticality, Tags: r.Tags, Properties: r.Properties,
				Source: domain.SourceImport, VerifiedAt: r.VerifiedAt,
			}); err != nil {
				return err
			}
			rep.ResourcesCreated++
		}
		for _, e := range doc.Relationships {
			var n int
			if err := tx.QueryRowContext(ctx,
				"SELECT COUNT(*) FROM relationships WHERE id=?", e.ID).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				if !skipConflicts {
					return domain.Errf(409, "conflict",
						"relationship %s already exists; aborting import", e.ID)
				}
				rep.Skipped++
				continue
			}
			// Endpoint may have been skipped (already present) — check existence.
			exists, err := s.db.ResourcesExistTx(ctx, tx, e.SourceID, e.TargetID)
			if err != nil {
				return err
			}
			if !exists[e.SourceID] || !exists[e.TargetID] {
				if !skipConflicts {
					return domain.Errf(422, "invalid_endpoint",
						"relationship %s references a missing resource", e.ID)
				}
				rep.Skipped++
				continue
			}
			rel := &domain.Relationship{
				ID: e.ID, SourceID: e.SourceID, TargetID: e.TargetID,
				Kind: e.Kind, Properties: e.Properties, Source: domain.SourceImport,
			}
			if err := sqlite.CreateRelationship(ctx, tx, rel); err != nil {
				if sqlite.IsUniqueViolation(err) && skipConflicts {
					rep.Skipped++
					continue
				}
				return err
			}
			rep.EdgesCreated++
		}
		return audit(ctx, tx, actor, requestID, "import", "graph", "-", nil,
			map[string]any{
				"resources_created": rep.ResourcesCreated,
				"edges_created":     rep.EdgesCreated,
				"skipped":           rep.Skipped,
			})
	})
	if err != nil {
		return rep, err
	}
	rep.Valid = true
	return rep, nil
}
