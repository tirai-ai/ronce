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

func TestMCPScratchpadLifecycle(t *testing.T) {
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
	token, err := svc.CreateAPIToken(ctx, admin, "scratchpad-test",
		[]string{domain.ScopeScratchpadRead, domain.ScopeScratchpadWrite}, nil, "token")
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
				t.Fatalf("%s output decode: %v (%s)", name, err, raw)
			}
		}
	}

	document := func(title string) map[string]any {
		return map[string]any{
			"schema_version": 1,
			"meta":           map[string]any{"title": title},
			"zones":          []map[string]any{{"id": "host", "type": "host", "label": "Host"}},
			"nodes": []map[string]any{
				{"id": "nginx", "type": "process", "title": "nginx", "zone": "host"},
				{"id": "php-fpm", "type": "process", "title": "PHP-FPM", "zone": "host"},
			},
			"edges":  []map[string]any{{"id": "fastcgi", "source": "nginx", "target": "php-fpm", "type": "request", "label": "FastCGI"}},
			"layout": map[string]any{"mode": "auto"},
		}
	}

	var report service.ScratchpadValidationReport
	call("validate_scratchpad", map[string]any{"document": document("MCP architecture")}, &report)
	if !report.Valid || report.Counts.Nodes != 2 {
		t.Fatalf("validate report: %+v", report)
	}

	var created struct {
		Data domain.Scratchpad `json:"data"`
	}
	call("create_scratchpad", map[string]any{
		"document": document("MCP architecture"), "idempotency_key": "mcp-scratchpad",
	}, &created)
	if created.Data.ID == "" || created.Data.Version != 1 || created.Data.Source != "agent" {
		t.Fatalf("created scratchpad: %+v", created.Data)
	}

	var fetched domain.Scratchpad
	call("get_scratchpad", map[string]any{"id": created.Data.ID}, &fetched)
	if fetched.ID != created.Data.ID || fetched.Title != "MCP architecture" {
		t.Fatalf("fetched scratchpad: %+v", fetched)
	}

	var updated domain.Scratchpad
	call("update_scratchpad", map[string]any{
		"id": created.Data.ID, "expected_version": created.Data.Version,
		"document": document("MCP architecture v2"),
	}, &updated)
	if updated.Version != 2 || updated.Title != "MCP architecture v2" {
		t.Fatalf("updated scratchpad: %+v", updated)
	}

	var archived domain.Scratchpad
	call("archive_scratchpad", map[string]any{"id": created.Data.ID, "expected_version": updated.Version}, &archived)
	if archived.ArchivedAt == nil {
		t.Fatalf("archive output: %+v", archived)
	}

	var list struct {
		Scratchpads []domain.ScratchpadSummary `json:"scratchpads"`
	}
	call("list_scratchpads", map[string]any{}, &list)
	if len(list.Scratchpads) != 0 {
		t.Fatalf("archived scratchpad visible in default list: %+v", list.Scratchpads)
	}
	call("list_scratchpads", map[string]any{"include_archived": true}, &list)
	if len(list.Scratchpads) != 1 {
		t.Fatalf("include_archived list: %+v", list.Scratchpads)
	}
}
