package mcp

import (
	"context"
	"encoding/json"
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
