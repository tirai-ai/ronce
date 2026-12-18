package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/migrations"
)

// errText extracts the message from a failed CallToolResult.
func errText(res *sdkmcp.CallToolResult) string {
	for _, c := range res.Content {
		if tc, ok := c.(*sdkmcp.TextContent); ok {
			return tc.Text
		}
	}
	return fmt.Sprintf("%v", res.Content)
}

type bearerTransport struct {
	token string
}

func (b bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(req)
}

func TestMCPAvailability(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sqlite.SetMigrations(migrations.FS)
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := service.New(db, service.Config{BootstrapSecret: "test-secret"})
	setup, err := svc.Setup(ctx, "test-secret", "admin", "test-password-123", nil, "setup")
	if err != nil {
		t.Fatal(err)
	}
	admin := domain.Actor{Type: "user", ID: setup.User.ID, Name: setup.User.Username, Role: domain.RoleAdmin}
	token, err := svc.CreateAPIToken(ctx, admin, "test", []string{domain.ScopeRead, domain.ScopeWrite}, nil, "token")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := New(svc)
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "ronce-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.StreamableClientTransport{
		Endpoint:             httpServer.URL,
		HTTPClient:           &http.Client{Transport: bearerTransport{token.Secret}},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	call := func(name string, args map[string]any, out any) {
		t.Helper()
		res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("%s failed: %v", name, res.Content)
		}
		if out != nil {
			raw, err := json.Marshal(res.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, out); err != nil {
				t.Fatal(err)
			}
		}
	}
	create := func(kind, name string) string {
		var response struct {
			Data domain.Resource `json:"data"`
		}
		call("create_resource", map[string]any{"kind": kind, "name": name}, &response)
		if response.Data.ID == "" {
			t.Fatal("missing resource ID")
		}
		return response.Data.ID
	}
	a := create("server", "a")
	b := create("server", "b")
	lb := create("load_balancer", "lb")
	var relationships []domain.Relationship
	for _, backend := range []string{a, b} {
		var relationship domain.Relationship
		call("link_resources", map[string]any{
			"source_id": lb, "target_id": backend, "kind": "routes_to",
			"properties": map[string]any{"availability": map[string]any{"group": "backends", "min_available": 1}},
		}, &relationship)
		relationships = append(relationships, relationship)
	}
	var result service.AnalysisResult
	call("get_blast_radius", map[string]any{"id": a, "depth": 5}, &result)
	if len(result.Nodes) != 1 || result.Nodes[0].Resource.ID != lb || result.Nodes[0].Impact != "degraded" || result.Nodes[0].Reason == "" {
		t.Fatalf("unexpected simulated result: %+v", result.Nodes)
	}
	for i, relationship := range relationships {
		role := "primary"
		if i == 1 {
			role = "standby"
		}
		call("update_relationship", map[string]any{
			"id": relationship.ID, "expected_version": relationship.Version,
			"properties": map[string]any{"availability": map[string]any{"group": "backends", "min_available": 1, "role": role}},
		}, nil)
	}
	call("get_blast_radius", map[string]any{"id": a, "depth": 5}, &result)
	if len(result.Nodes) != 1 || result.Nodes[0].Impact != "failover_required" {
		t.Fatalf("expected conditional failover, got %+v", result.Nodes)
	}

}

func TestMCPResourceEditing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sqlite.SetMigrations(migrations.FS)
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := service.New(db, service.Config{BootstrapSecret: "test-secret"})
	setup, err := svc.Setup(ctx, "test-secret", "admin", "test-password-123", nil, "setup")
	if err != nil {
		t.Fatal(err)
	}
	admin := domain.Actor{Type: "user", ID: setup.User.ID, Name: setup.User.Username, Role: domain.RoleAdmin}
	token, err := svc.CreateAPIToken(ctx, admin, "test", []string{domain.ScopeRead, domain.ScopeWrite}, nil, "token")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := New(svc)
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "ronce-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.StreamableClientTransport{
		Endpoint:             httpServer.URL,
		HTTPClient:           &http.Client{Transport: bearerTransport{token.Secret}},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	call := func(name string, args map[string]any, out any) {
		t.Helper()
		res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("%s failed: %s", name, errText(res))
		}
		if out != nil {
			raw, err := json.Marshal(res.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, out); err != nil {
				t.Fatal(err)
			}
		}
	}
	callErr := func(name string, args map[string]any) string {
		t.Helper()
		res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Fatalf("%s should have failed", name)
		}
		return errText(res)
	}

	// Create with full fields: owner, tags, verified_at.
	var created struct {
		Data domain.Resource `json:"data"`
	}
	call("create_resource", map[string]any{
		"kind": "application", "name": "app", "owner": "team-a",
		"status": "active", "tags": []string{"web"},
		"verified_at": "2026-01-01T00:00:00Z", "idempotency_key": "k-1",
	}, &created)
	if created.Data.ID == "" || created.Data.Owner != "team-a" || created.Data.VerifiedAt == nil {
		t.Fatalf("unexpected created resource: %+v", created.Data)
	}
	// Idempotent replay: same key + same payload returns the same resource.
	var replayed struct {
		Data domain.Resource `json:"data"`
	}
	call("create_resource", map[string]any{
		"kind": "application", "name": "app", "owner": "team-a",
		"status": "active", "tags": []string{"web"},
		"verified_at": "2026-01-01T00:00:00Z", "idempotency_key": "k-1",
	}, &replayed)
	if replayed.Data.ID != created.Data.ID {
		t.Fatalf("idempotent replay returned %q, want %q", replayed.Data.ID, created.Data.ID)
	}

	// verified_at from January is stale against the default 90d window.
	var gaps struct {
		Gaps []service.DocumentationGap `json:"gaps"`
	}
	call("get_documentation_gaps", map[string]any{}, &gaps)
	found := false
	for _, g := range gaps.Gaps {
		if g.Resource.ID == created.Data.ID {
			found = true
			for _, issue := range g.Issues {
				if issue == "stale_verification" {
					goto stale
				}
			}
			t.Fatalf("expected stale_verification, got %v", g.Issues)
		}
	}
stale:
	if !found {
		t.Fatal("created resource missing from gaps")
	}

	var ignore sqlite.GapIgnore
	call("ignore_documentation_gap", map[string]any{"id": created.Data.ID, "issue": "stale_verification"}, &ignore)
	if ignore.ExpiresAt != nil || ignore.ActorType != "token" || ignore.Reason != "" {
		t.Fatalf("unexpected gap exception: %+v", ignore)
	}
	call("get_documentation_gaps", map[string]any{"include_ignored": true}, &gaps)
	if len(gaps.Gaps) != 1 || len(gaps.Gaps[0].Ignored) != 1 || gaps.Gaps[0].Ignored[0].Issue != "stale_verification" || len(gaps.Gaps[0].Issues) != 0 {
		t.Fatalf("MCP did not return ignored gap: %+v", gaps)
	}
	call("restore_documentation_gap", map[string]any{"id": created.Data.ID, "issue": "stale_verification"}, nil)
	call("get_documentation_gaps", map[string]any{}, &gaps)
	if len(gaps.Gaps) != 1 || len(gaps.Gaps[0].Issues) != 1 || gaps.Gaps[0].Issues[0] != "stale_verification" {
		t.Fatalf("MCP did not restore gap: %+v", gaps)
	}

	// verify_resource marks it fresh without needing a version.
	var verified domain.Resource
	call("verify_resource", map[string]any{"id": created.Data.ID}, &verified)
	if verified.VerifiedAt == nil || time.Since(*verified.VerifiedAt) > time.Hour {
		t.Fatalf("verified_at not set to now: %+v", verified.VerifiedAt)
	}
	call("get_documentation_gaps", map[string]any{}, &gaps)
	for _, g := range gaps.Gaps {
		if g.Resource.ID == created.Data.ID {
			for _, issue := range g.Issues {
				if issue == "stale_verification" {
					t.Fatal("still flagged stale_verification after verify")
				}
			}
		}
	}

	// update_resource edits every mutable field, incl. kind re-type.
	var updated domain.Resource
	call("update_resource", map[string]any{
		"id": created.Data.ID, "expected_version": verified.Version,
		"kind": "service", "owner": "team-b", "tags": []string{"api", "web"},
		"description": "desc", "environment": "prod",
		"verified_at": "now",
	}, &updated)
	if updated.Kind != "service" || updated.Owner != "team-b" || len(updated.Tags) != 2 ||
		updated.Description != "desc" || updated.Environment != "prod" {
		t.Fatalf("update did not apply all fields: %+v", updated)
	}
	callErr("update_resource", map[string]any{
		"id": created.Data.ID, "expected_version": updated.Version,
		"verified_at": "not-a-date",
	})

	// Relationship read path for version before update/unlink.
	var rel domain.Relationship
	host := func(name string) string {
		var r struct {
			Data domain.Resource `json:"data"`
		}
		call("create_resource", map[string]any{"kind": "cluster", "name": name}, &r)
		return r.Data.ID
	}
	c := host("c")
	call("link_resources", map[string]any{"source_id": c, "target_id": created.Data.ID, "kind": "hosts"}, &rel)
	var fetched domain.Relationship
	call("get_relationship", map[string]any{"id": rel.ID}, &fetched)
	if fetched.ID != rel.ID || fetched.Version != rel.Version {
		t.Fatalf("get_relationship mismatch: %+v", fetched)
	}

	// Discovery tools.
	var rk struct {
		ResourceKinds []domain.Kind `json:"resource_kinds"`
	}
	call("list_resource_kinds", map[string]any{}, &rk)
	if len(rk.ResourceKinds) == 0 {
		t.Fatal("no resource kinds")
	}
	var lk struct {
		RelationshipKinds []domain.Kind `json:"relationship_kinds"`
	}
	call("list_relationship_kinds", map[string]any{}, &lk)
	if len(lk.RelationshipKinds) == 0 {
		t.Fatal("no relationship kinds")
	}
	var er struct {
		EdgeRules map[string]map[string][]string `json:"edge_rules"`
	}
	call("list_edge_rules", map[string]any{}, &er)
	if targets := er.EdgeRules["hosts"]["cluster"]; len(targets) == 0 {
		t.Fatalf("edge rules missing hosts/cluster: %v", er.EdgeRules["hosts"])
	}
	var nb service.NeighborResult
	call("get_neighbors", map[string]any{"id": created.Data.ID}, &nb)
	if nb.Resource == nil || len(nb.Edges) == 0 {
		t.Fatalf("unexpected neighbors: %+v", nb)
	}
	var dash service.Dashboard
	call("get_dashboard", map[string]any{}, &dash)
	if dash.Total == 0 {
		t.Fatal("empty dashboard")
	}

	// Export → validate → import round-trip (skip_conflicts makes it idempotent).
	var doc service.GraphDocument
	call("export_graph", map[string]any{}, &doc)
	if len(doc.Resources) == 0 {
		t.Fatal("empty export")
	}
	var rep service.ImportReport
	call("validate_import", map[string]any{"document": doc}, &rep)
	if !rep.Valid {
		t.Fatalf("export failed validation: %+v", rep)
	}
	call("import_graph", map[string]any{"document": doc, "skip_conflicts": true, "idempotency_key": "imp-1"}, &rep)
	if !rep.Valid || rep.Skipped == 0 {
		t.Fatalf("unexpected import report: %+v", rep)
	}
}
