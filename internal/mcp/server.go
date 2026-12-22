// Package mcp exposes Ronce domain services over the Model Context
// Protocol Streamable HTTP transport. It is a thin transport adapter:
// every tool delegates to internal/service so authorization, validation
// and audit behave identically to REST.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
)

// Backend is what MCP tools call. *service.Service satisfies it for the
// in-process server; the CLI's REST client satisfies it for `ronce mcp`
// stdio, so tool behavior and authorization are identical either way.
type Backend interface {
	ListResources(ctx context.Context, actor domain.Actor, f sqlite.ResourceFilter) (*sqlite.Page[domain.Resource], error)
	GetResource(ctx context.Context, actor domain.Actor, id string) (*domain.Resource, error)
	ListRelationships(ctx context.Context, actor domain.Actor, f sqlite.RelationshipFilter) (*sqlite.Page[domain.Relationship], error)
	GetRelationship(ctx context.Context, actor domain.Actor, id string) (*domain.Relationship, error)
	Topology(ctx context.Context, actor domain.Actor, root string, kinds []string, depth, limit int) (*service.TopologyResult, error)
	Neighbors(ctx context.Context, actor domain.Actor, id string, limit int) (*service.NeighborResult, error)
	Dependencies(ctx context.Context, actor domain.Actor, id string, kinds []string, depth, limit int) (*service.AnalysisResult, error)
	Dependents(ctx context.Context, actor domain.Actor, id string, kinds []string, depth, limit int) (*service.AnalysisResult, error)
	BlastRadius(ctx context.Context, actor domain.Actor, id string, includeContains bool, depth, limit int) (*service.AnalysisResult, error)
	ListDocumentationGaps(ctx context.Context, actor domain.Actor, staleDays, limit int, includeIgnored bool) ([]service.DocumentationGap, error)
	IgnoreGap(ctx context.Context, actor domain.Actor, requestID, id, issue string, in service.GapIgnoreInput) (*sqlite.GapIgnore, error)
	RestoreGap(ctx context.Context, actor domain.Actor, requestID, id, issue string) error
	Dashboard(ctx context.Context, actor domain.Actor) (*service.Dashboard, error)
	ListResourceKinds(ctx context.Context, actor domain.Actor) ([]domain.Kind, error)
	ListRelationshipKinds(ctx context.Context, actor domain.Actor) ([]domain.Kind, error)
	EdgeRules(ctx context.Context, actor domain.Actor) (map[string]map[string][]string, error)
	CreateResource(ctx context.Context, actor domain.Actor, requestID string, in service.ResourceInput, idemKey string) (int, []byte, error)
	UpdateResource(ctx context.Context, actor domain.Actor, requestID, id string, in service.ResourceInput, expectedVersion int) (*domain.Resource, error)
	CreateRelationship(ctx context.Context, actor domain.Actor, requestID string, in service.RelationshipInput) (*domain.Relationship, error)
	UpdateRelationship(ctx context.Context, actor domain.Actor, requestID, id string, in service.RelationshipInput, expectedVersion int) (*domain.Relationship, error)
	DeleteRelationship(ctx context.Context, actor domain.Actor, requestID, id string, expectedVersion int) error
	RetireResource(ctx context.Context, actor domain.Actor, requestID, id string, expectedVersion int) error
	ExportGraph(ctx context.Context, actor domain.Actor) (*service.GraphDocument, error)
	ValidateImport(ctx context.Context, actor domain.Actor, doc *service.GraphDocument) (*service.ImportReport, error)
	ImportGraph(ctx context.Context, actor domain.Actor, requestID string, doc *service.GraphDocument, skipConflicts bool, idemKey string) (*service.ImportReport, error)
	ListAuditEvents(ctx context.Context, actor domain.Actor, f sqlite.AuditFilter) (*sqlite.Page[domain.AuditEvent], error)
	ListScratchpads(ctx context.Context, actor domain.Actor, f sqlite.ScratchpadFilter) (*sqlite.Page[domain.ScratchpadSummary], error)
	GetScratchpad(ctx context.Context, actor domain.Actor, id string) (*domain.Scratchpad, error)
	ValidateScratchpad(ctx context.Context, actor domain.Actor, raw json.RawMessage) (*service.ScratchpadValidationReport, error)
	CreateScratchpad(ctx context.Context, actor domain.Actor, requestID string, raw json.RawMessage, idemKey string) (int, []byte, error)
	UpdateScratchpadDocument(ctx context.Context, actor domain.Actor, requestID, id string, raw json.RawMessage, expectedVersion int) (*domain.Scratchpad, error)
	ArchiveScratchpad(ctx context.Context, actor domain.Actor, requestID, id string, expectedVersion int) (*domain.Scratchpad, error)
	UnarchiveScratchpad(ctx context.Context, actor domain.Actor, requestID, id string, expectedVersion int) (*domain.Scratchpad, error)
}

// NewServer builds the MCP server over any backend (used by both the
// HTTP transport and the CLI stdio adapter).
func NewServer(backend Backend) *sdkmcp.Server {
	srv := sdkmcp.NewServer(&sdkmcp.Implementation{
		Name: "ronce", Version: "0.1.0",
	}, nil)
	registerTools(srv, backend)
	return srv
}

// New returns an authenticated Streamable HTTP handler for /mcp.
func New(svc *service.Service) (http.Handler, error) {
	srv := NewServer(svc)

	handler := sdkmcp.NewStreamableHTTPHandler(func(r *http.Request) *sdkmcp.Server {
		return srv
	}, &sdkmcp.StreamableHTTPOptions{Stateless: false})

	verifier := func(ctx context.Context, token string, req *http.Request) (*sdkauth.TokenInfo, error) {
		actor, err := svc.ResolveAPIToken(ctx, token)
		if err != nil {
			return nil, fmt.Errorf("%w: token rejected", sdkauth.ErrInvalidToken)
		}
		return &sdkauth.TokenInfo{
			UserID: actor.ID,
			Scopes: actor.Scopes,
			Extra:  map[string]any{"name": actor.Name},
		}, nil
	}
	return sdkauth.RequireBearerToken(verifier,
		&sdkauth.RequireBearerTokenOptions{AllowMissingExpiration: true})(handler), nil
}

// actorFrom builds the domain actor for a tool call from the verified
// token. The middleware re-verifies on every HTTP request, so revoked or
// expired tokens fail before reaching a tool. Over stdio (CLI bridge)
// there is no TokenInfo — the client backend authenticates via the
// configured bearer token instead.
func actorFrom(req *sdkmcp.CallToolRequest) (domain.Actor, error) {
	ti := req.Extra.TokenInfo
	if ti == nil {
		return domain.Actor{Type: "token"}, nil
	}
	name, _ := ti.Extra["name"].(string)
	return domain.Actor{Type: "token", ID: ti.UserID, Name: name, Scopes: ti.Scopes}, nil
}

func toolErr[Out any](err error) (*sdkmcp.CallToolResult, Out, error) {
	var zero Out
	de := domain.AsErr(err)
	res := &sdkmcp.CallToolResult{}
	res.SetError(fmt.Errorf("%s: %s", de.Code, de.Message))
	return res, zero, nil // IsError result, not a protocol error
}

func requestID(req *sdkmcp.CallToolRequest) string {
	return fmt.Sprintf("mcp-%v", req.ID)
}

// ---- input/output types ----

type searchIn struct {
	Query       string `json:"query,omitempty" jsonschema:"FTS search query"`
	Kind        string `json:"kind,omitempty" jsonschema:"resource kind filter"`
	Environment string `json:"environment,omitempty"`
	Status      string `json:"status,omitempty"`
	Owner       string `json:"owner,omitempty"`
	Tag         string `json:"tag,omitempty"`
	Cursor      string `json:"cursor,omitempty" jsonschema:"pagination cursor from a previous result"`
	Limit       int    `json:"limit,omitempty" jsonschema:"max results (default 50)"`
}

type idIn struct {
	ID string `json:"id" jsonschema:"resource or entity ID"`
}

type listRelIn struct {
	ResourceID string `json:"resource_id,omitempty" jsonschema:"either endpoint"`
	SourceID   string `json:"source_id,omitempty"`
	TargetID   string `json:"target_id,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Cursor     string `json:"cursor,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}

type topologyIn struct {
	Root  string   `json:"root,omitempty" jsonschema:"focus resource ID; empty returns bounded full graph"`
	Kinds []string `json:"kinds,omitempty" jsonschema:"edge kinds to include"`
	Depth int      `json:"depth,omitempty" jsonschema:"BFS depth (default 2, max 10)"`
	Limit int      `json:"limit,omitempty" jsonschema:"max nodes (default 500)"`
}

type traverseIn struct {
	ID    string   `json:"id" jsonschema:"root resource ID"`
	Kinds []string `json:"kinds,omitempty" jsonschema:"edge kinds; default depends_on"`
	Depth int      `json:"depth,omitempty"`
	Limit int      `json:"limit,omitempty"`
}

type blastIn struct {
	ID              string `json:"id" jsonschema:"resource whose failure is analyzed"`
	IncludeContains bool   `json:"include_contains,omitempty" jsonschema:"include forward contains edges for site/provider outage"`
	Depth           int    `json:"depth,omitempty" jsonschema:"maximum displayed impact depth; simulation evaluates all reachable effects"`
	Limit           int    `json:"limit,omitempty" jsonschema:"maximum displayed impacted resources"`
}

type createResourceIn struct {
	Kind           string         `json:"kind" jsonschema:"registered resource kind"`
	Name           string         `json:"name"`
	Description    string         `json:"description,omitempty"`
	Environment    string         `json:"environment,omitempty"`
	Status         string         `json:"status,omitempty" jsonschema:"planned|active|retired|unknown"`
	Owner          string         `json:"owner,omitempty"`
	Criticality    string         `json:"criticality,omitempty"`
	Tags           []string       `json:"tags,omitempty"`
	Properties     map[string]any `json:"properties,omitempty" jsonschema:"kind-specific attributes; no secrets"`
	VerifiedAt     string         `json:"verified_at,omitempty" jsonschema:"RFC3339 timestamp or the literal \"now\""`
	IdempotencyKey string         `json:"idempotency_key,omitempty" jsonschema:"dedupe key for safe retries"`
}

type updateResourceIn struct {
	ID              string         `json:"id"`
	ExpectedVersion int            `json:"expected_version" jsonschema:"current resource version (optimistic concurrency)"`
	Kind            *string        `json:"kind,omitempty" jsonschema:"re-type the resource; incident edges must still satisfy edge rules"`
	Name            *string        `json:"name,omitempty"`
	Description     *string        `json:"description,omitempty"`
	Environment     *string        `json:"environment,omitempty"`
	Status          *string        `json:"status,omitempty"`
	Owner           *string        `json:"owner,omitempty"`
	Criticality     *string        `json:"criticality,omitempty"`
	Tags            *[]string      `json:"tags,omitempty"`
	Properties      map[string]any `json:"properties,omitempty"`
	VerifiedAt      *string        `json:"verified_at,omitempty" jsonschema:"RFC3339 timestamp or the literal \"now\""`
}

type linkIn struct {
	SourceID   string         `json:"source_id"`
	TargetID   string         `json:"target_id"`
	Kind       string         `json:"kind" jsonschema:"registered relationship kind"`
	Properties map[string]any `json:"properties,omitempty" jsonschema:"optional availability object with group, min_available and primary/standby role; use the same group and minimum on alternative edges of the same consumer and kind"`
}

type updateRelIn struct {
	ID              string         `json:"id"`
	ExpectedVersion int            `json:"expected_version"`
	Properties      map[string]any `json:"properties,omitempty" jsonschema:"optional availability object with group, min_available and primary/standby role; use the same group and minimum on alternative edges of the same consumer and kind"`
}

type unlinkIn struct {
	ID              string `json:"id" jsonschema:"relationship ID"`
	ExpectedVersion int    `json:"expected_version"`
}

type auditIn struct {
	EntityType string `json:"entity_type,omitempty"`
	EntityID   string `json:"entity_id,omitempty"`
	ActorID    string `json:"actor_id,omitempty"`
	Action     string `json:"action,omitempty"`
	Cursor     string `json:"cursor,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}

type neighborsIn struct {
	ID    string `json:"id" jsonschema:"resource ID"`
	Limit int    `json:"limit,omitempty" jsonschema:"max incident edges (default 500)"`
}

type gapsIn struct {
	IncludeIgnored bool `json:"include_ignored,omitempty" jsonschema:"include ignored gaps and their exception metadata"`
	StaleDays      int  `json:"stale_days,omitempty" jsonschema:"verification staleness threshold in days (default 90)"`
	Limit          int  `json:"limit,omitempty" jsonschema:"max resources scanned (default 5000)"`
}

type gapIgnoreIn struct {
	ID        string `json:"id" jsonschema:"resource ID"`
	Issue     string `json:"issue" jsonschema:"missing_owner, unknown_status, missing_backup_documentation or stale_verification"`
	Reason    string `json:"reason,omitempty" jsonschema:"optional explanation"`
	ExpiresAt string `json:"expires_at,omitempty" jsonschema:"future RFC3339 timestamp; omit for permanent ignore"`
}

type gapRestoreIn struct {
	ID    string `json:"id" jsonschema:"resource ID"`
	Issue string `json:"issue" jsonschema:"documentation gap issue to restore"`
}

type scratchpadListIn struct {
	Query           string `json:"query,omitempty" jsonschema:"title search"`
	IncludeArchived bool   `json:"include_archived,omitempty" jsonschema:"include archived scratchpads"`
	Cursor          string `json:"cursor,omitempty"`
	Limit           int    `json:"limit,omitempty" jsonschema:"max results (default 50)"`
}

type scratchpadDocumentIn struct {
	Document any `json:"document" jsonschema:"strict scratchpad schema v1 object: schema_version, meta, zones, nodes, edges, annotations, panels, optional legend/layout. layout.pins is read-only."`
}

type scratchpadCreateIn struct {
	Document       any    `json:"document" jsonschema:"strict scratchpad schema v1 object; validate_scratchpad first"`
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"dedupe key for safe retries"`
}

type scratchpadUpdateIn struct {
	ID              string `json:"id"`
	ExpectedVersion int    `json:"expected_version" jsonschema:"current scratchpad version; re-read and retry on 412"`
	Document        any    `json:"document" jsonschema:"complete replacement scratchpad schema v1 object; existing pins for surviving node IDs are preserved"`
}

type scratchpadArchiveIn struct {
	ID              string `json:"id"`
	ExpectedVersion int    `json:"expected_version"`
}

func rawScratchpadDocument(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, domain.NewErr(422, "invalid_document", "document is required")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, domain.NewErr(422, "invalid_document", "document must be a JSON object")
	}
	return json.RawMessage(b), nil
}

// importIn takes the document as `any`: its schema lives in
// service.GraphDocument (json.RawMessage fields would otherwise render
// as arrays) and extra fields are ignored so export_graph output
// round-trips unchanged.
type importIn struct {
	Document       any    `json:"document" jsonschema:"versioned graph document as returned by export_graph: {version:1, resources:[{id,kind,name,description,environment,status,owner,criticality,tags,properties,verified_at}], relationships:[{id,source_id,target_id,kind,properties}]}"`
	SkipConflicts  bool   `json:"skip_conflicts,omitempty" jsonschema:"skip resources/edges whose IDs already exist instead of failing"`
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"dedupe key for safe retries"`
}

// graphDoc remarshal in.Document into the typed document; malformed
// input becomes a validation error rather than a panic.
func (in *importIn) graphDoc() (*service.GraphDocument, error) {
	b, err := json.Marshal(in.Document)
	if err != nil {
		return nil, domain.NewErr(422, "invalid_document", "document must be a JSON object")
	}
	var doc service.GraphDocument
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, domain.Errf(422, "invalid_document", "malformed document: %s", err)
	}
	return &doc, nil
}

// boolp returns a *bool for annotation fields.
func boolp(b bool) *bool { return &b }

// parseVerifiedAt accepts an RFC3339 timestamp or the literal "now".
func parseVerifiedAt(s string) (*time.Time, error) {
	if s == "now" {
		t := time.Now().UTC()
		return &t, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, domain.NewErr(422, "validation",
			`verified_at must be an RFC3339 timestamp or the literal "now"`)
	}
	return &t, nil
}

func registerTools(srv *sdkmcp.Server, svc Backend) {
	readOnly := &sdkmcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolp(false)}
	destructive := &sdkmcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolp(true), OpenWorldHint: boolp(false)}
	writing := &sdkmcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolp(false), OpenWorldHint: boolp(false)}

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "search_resources", Annotations: readOnly,
		Description: "Search and filter resources by text, kind, environment, status, owner, tag. Always search before creating to avoid duplicates.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in searchIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}
		page, err := svc.ListResources(ctx, actor, sqlite.ResourceFilter{
			Query: in.Query, Kind: in.Kind, Environment: in.Environment,
			Status: in.Status, Owner: in.Owner, Tag: in.Tag,
			Cursor: in.Cursor, Limit: limit,
		})
		if err != nil {
			return toolErr[any](err)
		}
		return nil, map[string]any{
			"resources": page.Data, "next_cursor": page.NextCursor, "has_more": page.HasMore,
		}, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "get_resource", Annotations: readOnly,
		Description: "Get one resource by ID including its optimistic-concurrency version.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in idIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		r, err := svc.GetResource(ctx, actor, in.ID)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, r, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "list_relationships", Annotations: readOnly,
		Description: "List edges filtered by endpoint resource, source, target or kind.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in listRelIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}
		page, err := svc.ListRelationships(ctx, actor, sqlite.RelationshipFilter{
			ResourceID: in.ResourceID, SourceID: in.SourceID,
			TargetID: in.TargetID, Kind: in.Kind,
			Cursor: in.Cursor, Limit: limit,
		})
		if err != nil {
			return toolErr[any](err)
		}
		return nil, map[string]any{
			"relationships": page.Data, "next_cursor": page.NextCursor, "has_more": page.HasMore,
		}, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "get_relationship", Annotations: readOnly,
		Description: "Get one edge by ID including its optimistic-concurrency version. Read it immediately before update_relationship or unlink_resources.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in idIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		r, err := svc.GetRelationship(ctx, actor, in.ID)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, r, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "get_topology", Annotations: readOnly,
		Description: "Bounded subgraph around a root resource (or the whole graph bounded by limit). Reports truncation.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in topologyIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		res, err := svc.Topology(ctx, actor, in.Root, in.Kinds, in.Depth, in.Limit)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, res, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "get_dependencies", Annotations: readOnly,
		Description: "Upstream traversal: what the resource requires, transitively (default: depends_on).",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in traverseIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		res, err := svc.Dependencies(ctx, actor, in.ID, in.Kinds, in.Depth, in.Limit)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, res, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "get_dependents", Annotations: readOnly,
		Description: "Downstream traversal: what relies on the resource, transitively (default: depends_on).",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in traverseIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		res, err := svc.Dependents(ctx, actor, in.ID, in.Kinds, in.Depth, in.Limit)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, res, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "get_blast_radius", Annotations: readOnly,
		Description: "Simulate resource failure with availability groups, quorum and conditional failover. Returns unavailable, degraded, failover_required or unknown impact with reasons and assumptions.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in blastIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		res, err := svc.BlastRadius(ctx, actor, in.ID, in.IncludeContains, in.Depth, in.Limit)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, res, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "get_neighbors", Annotations: readOnly,
		Description: "Direct neighborhood: the resource, its incident edges and adjacent resources.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in neighborsIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		res, err := svc.Neighbors(ctx, actor, in.ID, in.Limit)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, res, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "get_documentation_gaps", Annotations: readOnly,
		Description: "Active documentation gaps. Set include_ignored to include ignored gaps with reason, expiry and actor.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in gapsIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		res, err := svc.ListDocumentationGaps(ctx, actor, in.StaleDays, in.Limit, in.IncludeIgnored)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, map[string]any{"gaps": res}, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "ignore_documentation_gap", Annotations: writing,
		Description: "Ignore one documentation check on a resource permanently or until expires_at. Reason is optional. Requires write scope.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in gapIgnoreIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		input := service.GapIgnoreInput{Reason: in.Reason}
		if in.ExpiresAt != "" {
			expiry, err := time.Parse(time.RFC3339, in.ExpiresAt)
			if err != nil {
				return toolErr[any](domain.NewErr(422, "validation", "expires_at must be an RFC3339 timestamp"))
			}
			input.ExpiresAt = &expiry
		}
		res, err := svc.IgnoreGap(ctx, actor, requestID(req), in.ID, in.Issue, input)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, res, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "restore_documentation_gap", Annotations: writing,
		Description: "Remove a documentation gap exception so the check is evaluated normally. Requires write scope.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in gapRestoreIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		if err := svc.RestoreGap(ctx, actor, requestID(req), in.ID, in.Issue); err != nil {
			return toolErr[any](err)
		}
		return nil, map[string]any{"id": in.ID, "issue": in.Issue, "restored": true}, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "get_dashboard", Annotations: readOnly,
		Description: "Aggregate inventory overview: counts by kind, total resources and edges, recently changed resources, documentation gap count.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in struct{}) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		res, err := svc.Dashboard(ctx, actor)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, res, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "list_resource_kinds", Annotations: readOnly,
		Description: "Registered resource kinds. Consult before create_resource — unknown kinds are rejected.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in struct{}) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		kinds, err := svc.ListResourceKinds(ctx, actor)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, map[string]any{"resource_kinds": kinds}, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "list_relationship_kinds", Annotations: readOnly,
		Description: "Registered relationship kinds. Consult before link_resources — unknown kinds are rejected.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in struct{}) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		kinds, err := svc.ListRelationshipKinds(ctx, actor)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, map[string]any{"relationship_kinds": kinds}, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "list_edge_rules", Annotations: readOnly,
		Description: "Edge-constraint matrix: for each relationship kind, which source kinds may point at which target kinds. Absent kinds are unconstrained.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in struct{}) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		rules, err := svc.EdgeRules(ctx, actor)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, map[string]any{"edge_rules": rules}, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "create_resource", Annotations: writing,
		Description: "Create a resource. Search first; use returned IDs for linking. Requires the write scope.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in createResourceIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		var props json.RawMessage
		if in.Properties != nil {
			props, _ = json.Marshal(in.Properties)
		}
		var verifiedAt *time.Time
		if in.VerifiedAt != "" {
			var err error
			verifiedAt, err = parseVerifiedAt(in.VerifiedAt)
			if err != nil {
				return toolErr[any](err)
			}
		}
		status, body, err := svc.CreateResource(ctx, actor, requestID(req), service.ResourceInput{
			Kind: &in.Kind, Name: &in.Name, Description: optStr(in.Description),
			Environment: optStr(in.Environment), Status: optStr(in.Status),
			Owner: optStr(in.Owner), Criticality: optStr(in.Criticality),
			Tags: optSlice(in.Tags), Properties: optJSON(props),
			VerifiedAt: verifiedAt,
		}, in.IdempotencyKey)
		if err != nil {
			return toolErr[any](err)
		}
		var out any
		_ = json.Unmarshal(body, &out)
		_ = status
		return nil, out, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "update_resource", Annotations: &sdkmcp.ToolAnnotations{ReadOnlyHint: false, IdempotentHint: true, DestructiveHint: boolp(false), OpenWorldHint: boolp(false)},
		Description: "Patch a resource. Requires expected_version from get_resource; a 412 conflict means re-read and retry.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in updateResourceIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		var props *json.RawMessage
		if in.Properties != nil {
			b, _ := json.Marshal(in.Properties)
			raw := json.RawMessage(b)
			props = &raw
		}
		var verifiedAt *time.Time
		if in.VerifiedAt != nil {
			var err error
			verifiedAt, err = parseVerifiedAt(*in.VerifiedAt)
			if err != nil {
				return toolErr[any](err)
			}
		}
		res, err := svc.UpdateResource(ctx, actor, requestID(req), in.ID, service.ResourceInput{
			Kind: in.Kind, Name: in.Name, Description: in.Description, Environment: in.Environment,
			Status: in.Status, Owner: in.Owner, Criticality: in.Criticality,
			Tags: in.Tags, Properties: props, VerifiedAt: verifiedAt,
		}, in.ExpectedVersion)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, res, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "verify_resource", Annotations: writing,
		Description: "Mark a resource verified: set verified_at to now, clearing stale_verification. Single call — the current version is fetched internally; on version_conflict retry.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in idIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		cur, err := svc.GetResource(ctx, actor, in.ID)
		if err != nil {
			return toolErr[any](err)
		}
		now := time.Now().UTC()
		res, err := svc.UpdateResource(ctx, actor, requestID(req), in.ID,
			service.ResourceInput{VerifiedAt: &now}, cur.Version)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, res, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "link_resources", Annotations: writing,
		Description: "Create a typed edge between resources. Configure redundancy on depends_on, hosts or routes_to using properties.availability with group and min_available. For failover add role primary or standby with min_available=1.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in linkIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		var props *json.RawMessage
		if in.Properties != nil {
			b, _ := json.Marshal(in.Properties)
			raw := json.RawMessage(b)
			props = &raw
		}
		rel, err := svc.CreateRelationship(ctx, actor, requestID(req), service.RelationshipInput{
			SourceID: &in.SourceID, TargetID: &in.TargetID, Kind: &in.Kind, Properties: props,
		})
		if err != nil {
			return toolErr[any](err)
		}
		return nil, rel, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "update_relationship", Annotations: &sdkmcp.ToolAnnotations{ReadOnlyHint: false, IdempotentHint: true, DestructiveHint: boolp(false), OpenWorldHint: boolp(false)},
		Description: "Replace edge properties with expected_version. Preserve unrelated properties when configuring properties.availability; use group, min_available and optional primary/standby role.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in updateRelIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		var props *json.RawMessage
		if in.Properties != nil {
			b, _ := json.Marshal(in.Properties)
			raw := json.RawMessage(b)
			props = &raw
		}
		rel, err := svc.UpdateRelationship(ctx, actor, requestID(req), in.ID,
			service.RelationshipInput{Properties: props}, in.ExpectedVersion)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, rel, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "unlink_resources", Annotations: destructive,
		Description: "Remove an edge. Privileged: requires the retire scope.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in unlinkIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		if err := svc.DeleteRelationship(ctx, actor, requestID(req), in.ID, in.ExpectedVersion); err != nil {
			return toolErr[any](err)
		}
		return nil, map[string]string{"status": "deleted"}, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "retire_resource", Annotations: destructive,
		Description: "Mark a resource retired (soft delete; incident edges are retired too). Privileged: requires the retire scope. There is no hard delete.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in unlinkIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		if err := svc.RetireResource(ctx, actor, requestID(req), in.ID, in.ExpectedVersion); err != nil {
			return toolErr[any](err)
		}
		return nil, map[string]string{"status": "retired"}, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "export_graph", Annotations: readOnly,
		Description: "Export the full active graph (kinds, resources, relationships) as a versioned JSON document.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in struct{}) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		doc, err := svc.ExportGraph(ctx, actor)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, doc, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "validate_import", Annotations: readOnly,
		Description: "Validate a graph document without writing anything. Requires the write scope; returns a report with conflicts and errors.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in importIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		doc, err := in.graphDoc()
		if err != nil {
			return toolErr[any](err)
		}
		rep, err := svc.ValidateImport(ctx, actor, doc)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, rep, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "import_graph", Annotations: writing,
		Description: "Apply a validated graph document atomically. Validates first; use skip_conflicts for idempotent re-import and idempotency_key for safe retries. Requires the write scope.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in importIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		doc, err := in.graphDoc()
		if err != nil {
			return toolErr[any](err)
		}
		rep, err := svc.ImportGraph(ctx, actor, requestID(req), doc, in.SkipConflicts, in.IdempotencyKey)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, rep, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "get_audit_log", Annotations: readOnly,
		Description: "Query the audit log. Requires the audit scope.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in auditIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}
		page, err := svc.ListAuditEvents(ctx, actor, sqlite.AuditFilter{
			EntityType: in.EntityType, EntityID: in.EntityID,
			ActorID: in.ActorID, Action: in.Action,
			Cursor: in.Cursor, Limit: limit,
		})
		if err != nil {
			return toolErr[any](err)
		}
		return nil, map[string]any{
			"events": page.Data, "next_cursor": page.NextCursor, "has_more": page.HasMore,
		}, nil
	})

	registerScratchpadTools(srv, svc, readOnly, writing)
}

func registerScratchpadTools(srv *sdkmcp.Server, svc Backend, readOnly, writing *sdkmcp.ToolAnnotations) {
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "list_scratchpads", Annotations: readOnly,
		Description: "List agent-authored visual architecture scratchpads. Returns title, version, timestamps and archive state; use get_scratchpad for the full document.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in scratchpadListIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}
		page, err := svc.ListScratchpads(ctx, actor, sqlite.ScratchpadFilter{
			Query: in.Query, IncludeArchived: in.IncludeArchived,
			Cursor: in.Cursor, Limit: limit,
		})
		if err != nil {
			return toolErr[any](err)
		}
		return nil, map[string]any{
			"scratchpads": page.Data, "next_cursor": page.NextCursor, "has_more": page.HasMore,
		}, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "get_scratchpad", Annotations: readOnly,
		Description: "Get one scratchpad including its canonical schema v1 document and server-owned layout pins.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in idIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		sp, err := svc.GetScratchpad(ctx, actor, in.ID)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, sp, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "validate_scratchpad", Annotations: readOnly,
		Description: "Strictly validate a scratchpad schema v1 document without writing. Always use this before create_scratchpad or update_scratchpad. Node types: actor, process, service, database, state, artifact, external, note. Edge types: request, dependency, data, filesystem, control, reference.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in scratchpadDocumentIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		raw, err := rawScratchpadDocument(in.Document)
		if err != nil {
			return toolErr[any](err)
		}
		report, err := svc.ValidateScratchpad(ctx, actor, raw)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, report, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "create_scratchpad", Annotations: writing,
		Description: "Create an agent-authored visual architecture scratchpad. This never creates inventory resources. Validate first; use idempotency_key for safe retries. Requires scratchpad_write scope or editor role.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in scratchpadCreateIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		raw, err := rawScratchpadDocument(in.Document)
		if err != nil {
			return toolErr[any](err)
		}
		_, body, err := svc.CreateScratchpad(ctx, actor, requestID(req), raw, in.IdempotencyKey)
		if err != nil {
			return toolErr[any](err)
		}
		var out any
		_ = json.Unmarshal(body, &out)
		return nil, out, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "update_scratchpad", Annotations: &sdkmcp.ToolAnnotations{ReadOnlyHint: false, IdempotentHint: true, DestructiveHint: boolp(false), OpenWorldHint: boolp(false)},
		Description: "Replace a scratchpad's complete semantic document. Requires expected_version from get_scratchpad. Human pins are server-owned and survive for node IDs that still exist; layout.pins in the input is rejected.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in scratchpadUpdateIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		raw, err := rawScratchpadDocument(in.Document)
		if err != nil {
			return toolErr[any](err)
		}
		sp, err := svc.UpdateScratchpadDocument(ctx, actor, requestID(req), in.ID, raw, in.ExpectedVersion)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, sp, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "archive_scratchpad", Annotations: writing,
		Description: "Archive a scratchpad. Archived scratchpads remain readable by ID but hidden from default lists and are read-only until unarchived.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in scratchpadArchiveIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		sp, err := svc.ArchiveScratchpad(ctx, actor, requestID(req), in.ID, in.ExpectedVersion)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, sp, nil
	})

	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name: "unarchive_scratchpad", Annotations: writing,
		Description: "Unarchive a scratchpad so it returns to default lists and becomes writable again.",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in scratchpadArchiveIn) (*sdkmcp.CallToolResult, any, error) {
		actor, err := actorFrom(req)
		if err != nil {
			return toolErr[any](err)
		}
		sp, err := svc.UnarchiveScratchpad(ctx, actor, requestID(req), in.ID, in.ExpectedVersion)
		if err != nil {
			return toolErr[any](err)
		}
		return nil, sp, nil
	})
}

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func optSlice(s []string) *[]string {
	if s == nil {
		return nil
	}
	return &s
}

func optJSON(raw json.RawMessage) *json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	return &raw
}
