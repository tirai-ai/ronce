// Package service implements Ronce's domain services. Every transport
// (REST, MCP, CLI via REST) calls into these methods; validation,
// authorization rules, transactions and audit all live here.
package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/graph"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/internal/validate"
)

// Service wires the store and configuration.
type Service struct {
	db              *sqlite.DB
	bootstrapSecret string
	secureCookies   bool
	seedDemo        bool
	idleTTL         time.Duration
	absoluteTTL     time.Duration
	oauthProviders  map[string]OAuthProvider
}

// Config for the service.
type Config struct {
	BootstrapSecret string
	SecureCookies   bool
	// SeedDemo offers the bundled demo topology during first-run setup;
	// the setup request may still opt out. false removes the option.
	SeedDemo    bool
	IdleTTL     time.Duration
	AbsoluteTTL time.Duration
	// OAuthProviders lists configured OAuth login providers keyed by
	// provider ID ("google"). Empty disables OAuth login entirely.
	OAuthProviders map[string]OAuthProvider
}

func New(db *sqlite.DB, cfg Config) *Service {
	if cfg.IdleTTL <= 0 {
		cfg.IdleTTL = 24 * time.Hour
	}
	if cfg.AbsoluteTTL <= 0 {
		cfg.AbsoluteTTL = 7 * 24 * time.Hour
	}
	if cfg.OAuthProviders == nil {
		cfg.OAuthProviders = map[string]OAuthProvider{}
	}
	return &Service{
		db:              db,
		bootstrapSecret: cfg.BootstrapSecret,
		secureCookies:   cfg.SecureCookies,
		seedDemo:        cfg.SeedDemo,
		idleTTL:         cfg.IdleTTL,
		absoluteTTL:     cfg.AbsoluteTTL,
		oauthProviders:  cfg.OAuthProviders,
	}
}

func (s *Service) DB() *sqlite.DB        { return s.db }
func (s *Service) SecureCookies() bool   { return s.secureCookies }
func (s *Service) SeedDemoEnabled() bool { return s.seedDemo }

// ---- Request/response types ----

// ResourceInput is a PATCH-style payload: nil fields are ignored on
// update; on create, required fields are validated.
type ResourceInput struct {
	Kind        *string          `json:"kind"`
	Name        *string          `json:"name"        validate:"omitempty,min=1,max=255"`
	Description *string          `json:"description"`
	Environment *string          `json:"environment"`
	Status      *string          `json:"status"      validate:"omitempty,oneof=planned active retired unknown"`
	Owner       *string          `json:"owner"`
	Criticality *string          `json:"criticality"`
	Tags        *[]string        `json:"tags"        validate:"omitempty,dive,min=1,max=128"`
	Properties  *json.RawMessage `json:"properties"`
	VerifiedAt  *time.Time       `json:"verified_at"`
}

type RelationshipInput struct {
	SourceID   *string          `json:"source_id"`
	TargetID   *string          `json:"target_id"`
	Kind       *string          `json:"kind"`
	Properties *json.RawMessage `json:"properties"`
}

// secretKeyDenylist rejects properties that would store credentials.
var secretKeyDenylist = map[string]bool{
	"password": true, "passwd": true, "secret": true, "token": true,
	"api_key": true, "apikey": true, "private_key": true, "ssh_key": true,
	"credentials": true, "client_secret": true, "access_key": true,
	"secret_key": true,
}

// checkNoSecrets walks decoded JSON and rejects denylisted keys. Keys
// are matched by substring: "db_password" or "client_secret" are just
// as forbidden as bare "password".
func checkNoSecrets(v any) error {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	for k, val := range m {
		lk := strings.ToLower(k)
		if secretKey(lk) {
			return domain.Errf(422, "secret_field",
				"property key %q looks like a credential field and is not allowed", k)
		}
		if nested, ok := val.(map[string]any); ok {
			if err := checkNoSecrets(nested); err != nil {
				return err
			}
		}
		if arr, ok := val.([]any); ok {
			for _, item := range arr {
				if err := checkNoSecrets(item); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// secretKey reports whether a lowercased property key looks like a
// credential field.
func secretKey(lk string) bool {
	for w := range secretKeyDenylist {
		if lk == w || strings.Contains(lk, w) {
			return true
		}
	}
	return false
}

func validProperties(raw json.RawMessage) error {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return domain.NewErr(422, "invalid_properties", "properties must be a JSON object")
	}
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return domain.NewErr(422, "invalid_properties", "properties must be a JSON object")
	}
	return checkNoSecrets(m)
}

// mustJSON marshals v for hashing; inputs that reach this point have
// already been decoded/validated so marshal failure is a bug.
func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("mustJSON: %v", err))
	}
	return b
}

func sourceFor(actor domain.Actor) string {
	switch actor.Type {
	case "token":
		return domain.SourceAgent
	default:
		return domain.SourceManual
	}
}

// audit writes an audit event inside the caller's transaction.
func audit(ctx context.Context, tx *sql.Tx, actor domain.Actor, requestID, action, entityType, entityID string, before, after any) error {
	var bj, aj json.RawMessage
	if before != nil {
		bj, _ = json.Marshal(before)
	}
	if after != nil {
		aj, _ = json.Marshal(after)
	}
	return sqlite.InsertAudit(ctx, tx, &domain.AuditEvent{
		ID: uuid.NewString(), ActorID: actor.ID, ActorType: actor.Type,
		ActorName: actor.Name, Action: action, EntityType: entityType,
		EntityID: entityID, RequestID: requestID, Before: bj, After: aj,
	})
}

// ---- Resources ----

// CreateResource validates and inserts a resource; honors idempotency keys.
func (s *Service) CreateResource(ctx context.Context, actor domain.Actor, requestID string, in ResourceInput, idemKey string) (int, []byte, error) {
	if !actor.Can(domain.PermGraphWrite) {
		return 0, nil, domain.NewErr(403, "forbidden", "write scope or editor role required")
	}
	if in.Kind == nil || in.Name == nil {
		return 0, nil, domain.NewErr(422, "validation", "kind and name are required")
	}
	if err := validate.Struct(in); err != nil {
		return 0, nil, err
	}
	if ok, err := s.db.KindExists(ctx, *in.Kind); err != nil {
		return 0, nil, err
	} else if !ok {
		return 0, nil, domain.Errf(422, "unknown_kind",
			"resource kind %q is not registered; create it first", *in.Kind)
	}
	if in.Properties != nil {
		if err := validProperties(*in.Properties); err != nil {
			return 0, nil, err
		}
	}

	reqHash := ""
	if idemKey != "" {
		// Canonical request fingerprint. json.Marshal is deterministic
		// for a given payload; %v on pointer fields would print memory
		// addresses, making replays of identical bodies look different.
		sum := sha256.Sum256(mustJSON(in))
		reqHash = hex.EncodeToString(sum[:])
	}

	r := sqlite.CreateResourceParams{
		ID: uuid.NewString(), Kind: *in.Kind, Name: *in.Name,
		Source: sourceFor(actor), Tags: []string{},
		Properties: json.RawMessage("{}"),
	}
	if in.Description != nil {
		r.Description = *in.Description
	}
	if in.Environment != nil {
		r.Environment = *in.Environment
	}
	if in.Status != nil {
		r.Status = *in.Status
	}
	if in.Owner != nil {
		r.Owner = *in.Owner
	}
	if in.Criticality != nil {
		r.Criticality = *in.Criticality
	}
	if in.Tags != nil {
		r.Tags = *in.Tags
	}
	if in.Properties != nil {
		r.Properties = *in.Properties
	}
	if in.VerifiedAt != nil {
		r.VerifiedAt = in.VerifiedAt
	}

	var created *domain.Resource
	var replay *sqlite.IdemRecord
	err := s.inWriteTx(ctx, func(tx *sql.Tx) error {
		// The idempotency check lives inside the write transaction: the
		// write pool is one connection, so check-then-act cannot race.
		if idemKey != "" {
			rec, err := sqlite.GetIdempotencyKeyTx(ctx, tx, idemKey, actor.ID, "create_resource")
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
		var err error
		created, err = sqlite.CreateResource(ctx, tx, r)
		if err != nil {
			if sqlite.IsUniqueViolation(err) {
				return domain.NewErr(409, "conflict", "resource already exists")
			}
			return err
		}
		if err := audit(ctx, tx, actor, requestID, "create", "resource", created.ID, nil, created); err != nil {
			return err
		}
		if idemKey != "" {
			body, _ := json.Marshal(map[string]any{"data": created})
			return sqlite.PutIdempotencyKey(ctx, tx, idemKey, actor.ID,
				"create_resource", reqHash, http.StatusCreated, body)
		}
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	if replay != nil {
		return replay.StatusCode, replay.Response, nil
	}
	body, _ := json.Marshal(map[string]any{"data": created})
	return http.StatusCreated, body, nil
}

// UpdateResource applies a patch guarded by If-Match version.
func (s *Service) UpdateResource(ctx context.Context, actor domain.Actor, requestID, id string, in ResourceInput, expectedVersion int) (*domain.Resource, error) {
	if !actor.Can(domain.PermGraphWrite) {
		return nil, domain.NewErr(403, "forbidden", "write scope or editor role required")
	}
	if expectedVersion <= 0 {
		return nil, domain.NewErr(400, "if_match_required", "If-Match version is required")
	}
	if err := validate.Struct(in); err != nil {
		return nil, err
	}
	if in.Properties != nil {
		if err := validProperties(*in.Properties); err != nil {
			return nil, err
		}
	}

	var updated *domain.Resource
	err := s.inWriteTx(ctx, func(tx *sql.Tx) error {
		cur, deleted, err := sqlite.GetResourceInTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if deleted {
			return domain.ErrNotFound
		}
		if cur.Version != expectedVersion {
			return domain.ErrVersionConflict
		}
		before := *cur
		if in.Kind != nil {
			ok, err := s.kindExistsTx(ctx, tx, *in.Kind)
			if err != nil {
				return err
			}
			if !ok {
				return domain.Errf(422, "unknown_kind", "resource kind %q is not registered", *in.Kind)
			}
			// Re-typing a resource must not strand incident edges: every
			// active edge still has to satisfy the edge-rule matrix
			// against the new kind.
			if *in.Kind != cur.Kind {
				if err := checkIncidentEdgesTx(ctx, tx, id, *in.Kind); err != nil {
					return err
				}
			}
			cur.Kind = *in.Kind
		}
		if in.Name != nil {
			cur.Name = *in.Name
		}
		if in.Description != nil {
			cur.Description = *in.Description
		}
		if in.Environment != nil {
			cur.Environment = *in.Environment
		}
		if in.Status != nil {
			cur.Status = *in.Status
		}
		if in.Owner != nil {
			cur.Owner = *in.Owner
		}
		if in.Criticality != nil {
			cur.Criticality = *in.Criticality
		}
		if in.Tags != nil {
			cur.Tags = *in.Tags
		}
		if in.Properties != nil {
			cur.Properties = *in.Properties
		}
		if in.VerifiedAt != nil {
			cur.VerifiedAt = in.VerifiedAt
		}
		if err := sqlite.UpdateResourceInTx(ctx, tx, cur); err != nil {
			return err
		}
		if err := audit(ctx, tx, actor, requestID, "update", "resource", id, before, cur); err != nil {
			return err
		}
		updated = cur
		return nil
	})
	return updated, err
}

// RetireResource soft-deletes a resource and incident edges atomically.
func (s *Service) RetireResource(ctx context.Context, actor domain.Actor, requestID, id string, expectedVersion int) error {
	if !actor.Can(domain.PermGraphRetire) {
		return domain.NewErr(403, "forbidden", "retire scope or editor role required")
	}
	if expectedVersion <= 0 {
		return domain.NewErr(400, "if_match_required", "If-Match version is required")
	}
	return s.inWriteTx(ctx, func(tx *sql.Tx) error {
		cur, deleted, err := sqlite.GetResourceInTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if deleted {
			return domain.ErrNotFound
		}
		if cur.Version != expectedVersion {
			return domain.ErrVersionConflict
		}
		edgeIDs, err := sqlite.SoftDeleteResourceInTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, actor, requestID, "retire", "resource", id, cur, nil); err != nil {
			return err
		}
		for _, eid := range edgeIDs {
			if err := audit(ctx, tx, actor, requestID, "retire", "relationship", eid,
				map[string]string{"cascaded_from": id}, nil); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) GetResource(ctx context.Context, actor domain.Actor, id string) (*domain.Resource, error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	return s.db.GetResource(ctx, id)
}

func (s *Service) ListResources(ctx context.Context, actor domain.Actor, f sqlite.ResourceFilter) (*sqlite.Page[domain.Resource], error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	return s.db.ListResources(ctx, f)
}

func (s *Service) requireRead(actor domain.Actor) error {
	if !actor.Can(domain.PermGraphRead) {
		return domain.NewErr(403, "forbidden", "graph read permission required")
	}
	return nil
}

// ---- Relationships ----

func validRelationshipProperties(raw json.RawMessage) error {
	if err := validProperties(raw); err != nil {
		return err
	}
	if _, err := graph.ParseAvailability(raw); err != nil {
		return domain.Errf(422, "invalid_availability", "%s", err)
	}
	return nil
}

func (s *Service) CreateRelationship(ctx context.Context, actor domain.Actor, requestID string, in RelationshipInput) (*domain.Relationship, error) {
	if !actor.Can(domain.PermGraphWrite) {
		return nil, domain.NewErr(403, "forbidden", "write scope or editor role required")
	}
	if in.SourceID == nil || in.TargetID == nil || in.Kind == nil {
		return nil, domain.NewErr(422, "validation", "source_id, target_id and kind are required")
	}
	if ok, err := s.db.RelKindExists(ctx, *in.Kind); err != nil {
		return nil, err
	} else if !ok {
		return nil, domain.Errf(422, "unknown_kind",
			"relationship kind %q is not registered", *in.Kind)
	}
	if in.Properties != nil {
		if err := validRelationshipProperties(*in.Properties); err != nil {
			return nil, err
		}
	}

	rel := &domain.Relationship{
		ID: uuid.NewString(), SourceID: *in.SourceID, TargetID: *in.TargetID,
		Kind: *in.Kind, Source: sourceFor(actor),
	}
	if in.Properties != nil {
		rel.Properties = *in.Properties
	}

	err := s.inWriteTx(ctx, func(tx *sql.Tx) error {
		exists, err := s.resourcesExistTx(ctx, tx, rel.SourceID, rel.TargetID)
		if err != nil {
			return err
		}
		for _, id := range []string{rel.SourceID, rel.TargetID} {
			if !exists[id] {
				return domain.Errf(422, "invalid_endpoint", "resource %s does not exist", id)
			}
		}
		if rel.SourceID == rel.TargetID && isBuiltinRelKind(rel.Kind) {
			return domain.NewErr(422, "self_edge", "self-edges are not allowed for built-in types")
		}
		var srcKind, tgtKind string
		if err := tx.QueryRowContext(ctx,
			"SELECT kind FROM resources WHERE id=?", rel.SourceID).Scan(&srcKind); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx,
			"SELECT kind FROM resources WHERE id=?", rel.TargetID).Scan(&tgtKind); err != nil {
			return err
		}
		if !domain.EdgeAllowed(rel.Kind, srcKind, tgtKind) {
			return domain.Errf(422, "invalid_edge",
				"%q cannot %s %q", srcKind, rel.Kind, tgtKind)
		}
		// contains must stay acyclic.
		if rel.Kind == domain.RelContains {
			edges, err := sqlite.EdgesForKindsInTx(ctx, tx, domain.RelContains)
			if err != nil {
				return err
			}
			gs := make([]graph.Edge, 0, len(edges))
			for _, e := range edges {
				gs = append(gs, graph.Edge{Source: e.SourceID, Target: e.TargetID, Kind: e.Kind})
			}
			if graph.WouldCreateCycle(gs, rel.Kind, rel.SourceID, rel.TargetID) {
				return domain.NewErr(422, "cycle",
					"this edge would create a containment cycle")
			}
		}
		if err := sqlite.CreateRelationship(ctx, tx, rel); err != nil {
			if sqlite.IsUniqueViolation(err) {
				return domain.NewErr(409, "conflict",
					"an active relationship of this kind already exists between these resources")
			}
			return err
		}
		return audit(ctx, tx, actor, requestID, "create", "relationship", rel.ID, nil, rel)
	})
	if err != nil {
		return nil, err
	}
	return rel, nil
}

func (s *Service) UpdateRelationship(ctx context.Context, actor domain.Actor, requestID, id string, in RelationshipInput, expectedVersion int) (*domain.Relationship, error) {
	if !actor.Can(domain.PermGraphWrite) {
		return nil, domain.NewErr(403, "forbidden", "write scope or editor role required")
	}
	if expectedVersion <= 0 {
		return nil, domain.NewErr(400, "if_match_required", "If-Match version is required")
	}
	if in.Properties != nil {
		if err := validRelationshipProperties(*in.Properties); err != nil {
			return nil, err
		}
	}
	var updated *domain.Relationship
	err := s.inWriteTx(ctx, func(tx *sql.Tx) error {
		cur, deleted, err := sqlite.GetRelationshipInTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if deleted {
			return domain.ErrNotFound
		}
		if cur.Version != expectedVersion {
			return domain.ErrVersionConflict
		}
		before := *cur
		if in.Properties != nil {
			cur.Properties = *in.Properties
		}
		// Endpoints and kind are immutable for MVP; recreate instead.
		if err := sqlite.UpdateRelationshipInTx(ctx, tx, cur); err != nil {
			return err
		}
		if err := audit(ctx, tx, actor, requestID, "update", "relationship", id, before, cur); err != nil {
			return err
		}
		updated = cur
		return nil
	})
	return updated, err
}

func (s *Service) DeleteRelationship(ctx context.Context, actor domain.Actor, requestID, id string, expectedVersion int) error {
	if !actor.Can(domain.PermGraphRetire) {
		return domain.NewErr(403, "forbidden", "retire scope or editor role required")
	}
	if expectedVersion <= 0 {
		return domain.NewErr(400, "if_match_required", "If-Match version is required")
	}
	return s.inWriteTx(ctx, func(tx *sql.Tx) error {
		cur, deleted, err := sqlite.GetRelationshipInTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if deleted {
			return domain.ErrNotFound
		}
		if cur.Version != expectedVersion {
			return domain.ErrVersionConflict
		}
		if err := sqlite.SoftDeleteRelationshipInTx(ctx, tx, id); err != nil {
			return err
		}
		return audit(ctx, tx, actor, requestID, "delete", "relationship", id, cur, nil)
	})
}

func (s *Service) GetRelationship(ctx context.Context, actor domain.Actor, id string) (*domain.Relationship, error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	return s.db.GetRelationship(ctx, id)
}

func (s *Service) ListRelationships(ctx context.Context, actor domain.Actor, f sqlite.RelationshipFilter) (*sqlite.Page[domain.Relationship], error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	return s.db.ListRelationships(ctx, f)
}

// ---- internal helpers ----

func (s *Service) inWriteTx(ctx context.Context, fn func(*sql.Tx) error) error {
	return s.db.InWriteTx(ctx, fn)
}

func (s *Service) resourcesExistTx(ctx context.Context, tx *sql.Tx, ids ...string) (map[string]bool, error) {
	return s.db.ResourcesExistTx(ctx, tx, ids...)
}

func (s *Service) kindExistsTx(ctx context.Context, tx *sql.Tx, name string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM resource_kinds WHERE name=?", name).Scan(&n)
	return n > 0, err
}

// checkIncidentEdgesTx verifies that re-typing resource id to newKind
// leaves every active incident edge inside the edge-rule matrix.
func checkIncidentEdgesTx(ctx context.Context, tx *sql.Tx, id, newKind string) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT source_id, target_id, kind FROM relationships
		 WHERE deleted_at IS NULL AND (source_id=? OR target_id=?)`, id, id)
	if err != nil {
		return err
	}
	type edge struct{ src, tgt, kind string }
	var edges []edge
	for rows.Next() {
		var e edge
		if err := rows.Scan(&e.src, &e.tgt, &e.kind); err != nil {
			rows.Close()
			return err
		}
		edges = append(edges, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	kindOf := func(endpoint string) (string, error) {
		// The retyped resource's own endpoints see the NEW kind,
		// including both sides of a self-edge.
		if endpoint == id {
			return newKind, nil
		}
		var k string
		err := tx.QueryRowContext(ctx,
			`SELECT kind FROM resources WHERE id=?`, endpoint).Scan(&k)
		return k, err
	}
	for _, e := range edges {
		srcKind, err := kindOf(e.src)
		if err != nil {
			return err
		}
		tgtKind, err := kindOf(e.tgt)
		if err != nil {
			return err
		}
		if !domain.EdgeAllowed(e.kind, srcKind, tgtKind) {
			return domain.Errf(422, "kind_change_breaks_edge",
				"changing kind to %q would violate %s edge %q→%q", newKind, e.kind, srcKind, tgtKind)
		}
	}
	return nil
}

func isBuiltinRelKind(k string) bool {
	switch k {
	case domain.RelContains, domain.RelHosts, domain.RelDependsOn,
		domain.RelConnectsTo, domain.RelBacksUpTo, domain.RelReplicatesTo,
		domain.RelRoutesTo:
		return true
	}
	return false
}
