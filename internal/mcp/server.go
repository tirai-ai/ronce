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
	Topology(ctx context.Context, actor domain.Actor, root string, kinds []string, depth, limit int) (*service.TopologyResult, error)
	Dependencies(ctx context.Context, actor domain.Actor, id string, kinds []string, depth, limit int) (*service.AnalysisResult, error)
	Dependents(ctx context.Context, actor domain.Actor, id string, kinds []string, depth, limit int) (*service.AnalysisResult, error)
	BlastRadius(ctx context.Context, actor domain.Actor, id string, includeContains bool, depth, limit int) (*service.AnalysisResult, error)
	CreateResource(ctx context.Context, actor domain.Actor, requestID string, in service.ResourceInput, idemKey string) (int, []byte, error)
	UpdateResource(ctx context.Context, actor domain.Actor, requestID, id string, in service.ResourceInput, expectedVersion int) (*domain.Resource, error)
	CreateRelationship(ctx context.Context, actor domain.Actor, requestID string, in service.RelationshipInput) (*domain.Relationship, error)
	UpdateRelationship(ctx context.Context, actor domain.Actor, requestID, id string, in service.RelationshipInput, expectedVersion int) (*domain.Relationship, error)
	DeleteRelationship(ctx context.Context, actor domain.Actor, requestID, id string, expectedVersion int) error
	RetireResource(ctx context.Context, actor domain.Actor, requestID, id string, expectedVersion int) error
	ListAuditEvents(ctx context.Context, actor domain.Actor, f sqlite.AuditFilter) (*sqlite.Page[domain.AuditEvent], error)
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
	Kind        string         `json:"kind" jsonschema:"registered resource kind"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Environment string         `json:"environment,omitempty"`
	Status      string         `json:"status,omitempty" jsonschema:"planned|active|retired|unknown"`
	Owner       string         `json:"owner,omitempty"`
	Criticality string         `json:"criticality,omitempty"`
	Tags        []string       `json:"tags,omitempty"`
	Properties  map[string]any `json:"properties,omitempty" jsonschema:"kind-specific attributes; no secrets"`
}

type updateResourceIn struct {
	ID              string         `json:"id"`
	ExpectedVersion int            `json:"expected_version" jsonschema:"current resource version (optimistic concurrency)"`
	Name            *string        `json:"name,omitempty"`
	Description     *string        `json:"description,omitempty"`
	Environment     *string        `json:"environment,omitempty"`
	Status          *string        `json:"status,omitempty"`
	Owner           *string        `json:"owner,omitempty"`
	Criticality     *string        `json:"criticality,omitempty"`
	Tags            *[]string      `json:"tags,omitempty"`
	Properties      map[string]any `json:"properties,omitempty"`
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

// boolp returns a *bool for annotation fields.
func boolp(b bool) *bool { return &b }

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
		status, body, err := svc.CreateResource(ctx, actor, requestID(req), service.ResourceInput{
			Kind: &in.Kind, Name: &in.Name, Description: optStr(in.Description),
			Environment: optStr(in.Environment), Status: optStr(in.Status),
			Owner: optStr(in.Owner), Criticality: optStr(in.Criticality),
			Tags: optSlice(in.Tags), Properties: optJSON(props),
		}, "")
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
		res, err := svc.UpdateResource(ctx, actor, requestID(req), in.ID, service.ResourceInput{
			Name: in.Name, Description: in.Description, Environment: in.Environment,
			Status: in.Status, Owner: in.Owner, Criticality: in.Criticality,
			Tags: in.Tags, Properties: props,
		}, in.ExpectedVersion)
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
