package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/graph"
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

// ExportGraph serializes the full active graph. Nodes and edges are
// read inside one read transaction so the document is a consistent
// snapshot — a concurrent retire can't leave an exported edge pointing
// at a resource that isn't in the document.
func (s *Service) ExportGraph(ctx context.Context, actor domain.Actor) (*GraphDocument, error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	doc := &GraphDocument{Version: 1, ExportedAt: time.Now().UTC()}
	err := s.db.InReadTx(ctx, func(tx *sql.Tx) error {
		var err error
		if doc.ResourceKinds, err = listKindsTx(ctx, tx, "resource_kinds"); err != nil {
			return err
		}
		if doc.RelationshipKinds, err = listKindsTx(ctx, tx, "relationship_kinds"); err != nil {
			return err
		}
		if doc.Resources, err = sqlite.AllResourcesTx(ctx, tx); err != nil {
			return err
		}
		doc.Relationships, err = sqlite.AllRelationshipsTx(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return doc, nil
}

func listKindsTx(ctx context.Context, tx *sql.Tx, table string) ([]domain.Kind, error) {
	q := `SELECT id, name, description, built_in, created_at FROM ` + table
	if table == "resource_kinds" {
		q = `SELECT id, name, description, built_in, osi_layer, created_at FROM ` + table
	}
	rows, err := tx.QueryContext(ctx, q+` ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Kind{}
	for rows.Next() {
		var k domain.Kind
		var bi int
		var createdAt string
		if table == "resource_kinds" {
			err = rows.Scan(&k.ID, &k.Name, &k.Description, &bi, &k.OSILayer, &createdAt)
		} else {
			err = rows.Scan(&k.ID, &k.Name, &k.Description, &bi, &createdAt)
		}
		if err != nil {
			return nil, err
		}
		k.BuiltIn = bi == 1
		k.CreatedAt = mustParseTime(createdAt)
		out = append(out, k)
	}
	return out, rows.Err()
}

// mustParseTime mirrors the store's timestamp format for kind rows read
// inside the export transaction.
func mustParseTime(s string) time.Time {
	if t, err := time.Parse("2006-01-02T15:04:05.000Z", s); err == nil {
		return t
	}
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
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
	if !actor.Can(domain.PermGraphWrite) {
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
	// Kinds are frozen: only kinds already registered in the DB are valid;
	// kind lists in the document are informational and cannot create kinds.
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
	idKinds := map[string]string{}
	for _, r := range doc.Resources {
		idKinds[r.ID] = r.Kind
	}
	for i, e := range doc.Relationships {
		label := fmt.Sprintf("relationships[%d]", i)
		if len(e.Properties) > 0 {
			if err := validRelationshipProperties(e.Properties); err != nil {
				rep.Errors = append(rep.Errors, label+": "+err.Error())
			}
		}
		if !ids[e.SourceID] {
			rep.Errors = append(rep.Errors, label+": source_id not in document")
		}
		if !ids[e.TargetID] {
			rep.Errors = append(rep.Errors, label+": target_id not in document")
		}
		if !relKindNames[e.Kind] {
			rep.Errors = append(rep.Errors, label+fmt.Sprintf(": unknown kind %q", e.Kind))
			continue
		}
		if sk, ok1 := idKinds[e.SourceID]; ok1 {
			if tk, ok2 := idKinds[e.TargetID]; ok2 &&
				!domain.EdgeAllowed(e.Kind, sk, tk) {
				rep.Errors = append(rep.Errors,
					label+fmt.Sprintf(": %q cannot %s %q", sk, e.Kind, tk))
			}
		}
	}
	rep.Valid = len(rep.Errors) == 0
	return rep
}

// ImportGraph applies a validated document atomically. conflict policy:
// skipConflicts=false → fail the whole import on any existing ID;
// skipConflicts=true → skip existing IDs (idempotent re-import).
// The import path enforces the same graph invariants as POST
// /relationships: real endpoint kinds must satisfy the edge matrix
// (a skipped resource's stored kind may differ from the document's
// claim), contains must stay acyclic, and built-in kinds never
// self-loop.
func (s *Service) ImportGraph(ctx context.Context, actor domain.Actor, requestID string, doc *GraphDocument, skipConflicts bool, idemKey string) (*ImportReport, error) {
	if !actor.Can(domain.PermGraphWrite) {
		return nil, domain.NewErr(403, "forbidden", "write scope or editor role required")
	}
	rep := s.validateImport(ctx, doc)
	if !rep.Valid {
		return rep, domain.NewErr(422, "invalid_document", "import document failed validation")
	}

	reqHash := ""
	if idemKey != "" {
		sum := sha256.Sum256(mustJSON(map[string]any{"doc": doc, "skip_conflicts": skipConflicts}))
		reqHash = hex.EncodeToString(sum[:])
	}

	var replay *sqlite.IdemRecord
	err := s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		if idemKey != "" {
			rec, err := sqlite.GetIdempotencyKeyTx(ctx, tx, idemKey, actor.ID, "import")
			if err != nil {
				return err
			}
			if rec != nil {
				if rec.RequestHash != reqHash {
					return domain.NewErr(409, "idempotency_conflict",
						"idempotency key was used with a different request")
				}
				replay = rec
				return nil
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
		// Existing contains edges seed the cycle check; each inserted
		// contains edge is added before the next is tested.
		contains, err := sqlite.EdgesForKindsInTx(ctx, tx, domain.RelContains)
		if err != nil {
			return err
		}
		containsGraph := make([]graph.Edge, 0, len(contains))
		for _, e := range contains {
			containsGraph = append(containsGraph,
				graph.Edge{Source: e.SourceID, Target: e.TargetID, Kind: e.Kind})
		}
		kindCache := map[string]string{}
		kindOf := func(id string) (string, error) {
			if k, ok := kindCache[id]; ok {
				return k, nil
			}
			var k string
			if err := tx.QueryRowContext(ctx,
				`SELECT kind FROM resources WHERE id=? AND deleted_at IS NULL`, id).Scan(&k); err != nil {
				return "", err
			}
			kindCache[id] = k
			return k, nil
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
			if e.SourceID == e.TargetID && isBuiltinRelKind(e.Kind) {
				return domain.Errf(422, "self_edge",
					"relationship %s is a self-edge on built-in kind %q", e.ID, e.Kind)
			}
			// Check the edge matrix against the endpoints' real kinds,
			// which may differ from the document's claims when a
			// resource was skipped as already-present.
			srcKind, err := kindOf(e.SourceID)
			if err != nil {
				return err
			}
			tgtKind, err := kindOf(e.TargetID)
			if err != nil {
				return err
			}
			if !domain.EdgeAllowed(e.Kind, srcKind, tgtKind) {
				return domain.Errf(422, "invalid_edge",
					"relationship %s: %q cannot %s %q", e.ID, srcKind, e.Kind, tgtKind)
			}
			if e.Kind == domain.RelContains &&
				graph.WouldCreateCycle(containsGraph, e.Kind, e.SourceID, e.TargetID) {
				return domain.Errf(422, "cycle",
					"relationship %s would create a containment cycle", e.ID)
			}
			rel := &domain.Relationship{
				ID: e.ID, SourceID: e.SourceID, TargetID: e.TargetID,
				Kind: e.Kind, Properties: e.Properties, Source: domain.SourceImport,
			}
			if err := sqlite.CreateRelationship(ctx, tx, rel); err != nil {
				if sqlite.IsUniqueViolation(err) {
					if skipConflicts {
						rep.Skipped++
						continue
					}
					return domain.Errf(409, "conflict",
						"relationship %s already exists between its endpoints", e.ID)
				}
				return err
			}
			if e.Kind == domain.RelContains {
				containsGraph = append(containsGraph,
					graph.Edge{Source: e.SourceID, Target: e.TargetID, Kind: e.Kind})
			}
			rep.EdgesCreated++
		}
		if err := audit(ctx, tx, actor, requestID, "import", "graph", "-", nil,
			map[string]any{
				"resources_created": rep.ResourcesCreated,
				"edges_created":     rep.EdgesCreated,
				"skipped":           rep.Skipped,
			}); err != nil {
			return err
		}
		if idemKey != "" {
			return sqlite.PutIdempotencyKey(ctx, tx, idemKey, actor.ID,
				"import", reqHash, 200, mustJSON(rep))
		}
		return nil
	})
	if err != nil {
		return rep, err
	}
	if replay != nil {
		var stored ImportReport
		if err := json.Unmarshal(replay.Response, &stored); err == nil {
			stored.Valid = true
			return &stored, nil
		}
	}
	rep.Valid = true
	return rep, nil
}
