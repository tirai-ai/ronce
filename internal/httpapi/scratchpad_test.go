package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/tirai/ronce/internal/domain"
)

func scratchpadHTTPDocument(title, nodeID, subtitle, extra string) string {
	return fmt.Sprintf(`{
		"schema_version": 1,
		"meta": {"title": %q, "subtitle": %q, "footer": "test footer"},
		"zones": [{"id":"host","type":"host","label":"Host"}],
		"nodes": [
			{"id":%q,"type":"process","title":"alpha","zone":"host"},
			{"id":"beta","type":"database","title":"beta"}
		],
		"edges": [{"id":"alpha-beta","source":%q,"target":"beta","type":"request","label":"tcp"}],
		"annotations": [{"id":"note","type":"note","body":"hello","zone":"host"}],
		"panels": [{"id":"panel","title":"panel","bullets":["one"]}]
		%s
	}`, title, subtitle, nodeID, nodeID, extra)
}

func TestScratchpadRESTLifecycle(t *testing.T) {
	srv, svc := newTestServer(t)
	ctx := context.Background()
	pair, err := svc.Setup(ctx, "test-secret", "admin", "long-password-123", nil, "setup")
	if err != nil {
		t.Fatal(err)
	}
	admin := domain.Actor{Type: "user", ID: pair.User.ID, Name: pair.User.Username, Role: domain.RoleAdmin}
	tok, err := svc.CreateAPIToken(ctx, admin, "scratchpad-agent",
		[]string{domain.ScopeScratchpadRead, domain.ScopeScratchpadWrite}, nil, "r")
	if err != nil {
		t.Fatal(err)
	}
	graphTok, err := svc.CreateAPIToken(ctx, admin, "graph-agent",
		[]string{domain.ScopeRead, domain.ScopeWrite}, nil, "r")
	if err != nil {
		t.Fatal(err)
	}
	bearer := map[string]string{"Authorization": "Bearer " + tok.Secret}
	c := srv.Client()

	invalidDoc := scratchpadHTTPDocument("HTTP scratchpad", "alpha", "before",
		`,"layout":{"mode":"auto","pins":{"alpha":{"x":1,"y":2}}}`)
	status, body, _ := do(t, c, "POST", srv.URL+"/api/v1/scratchpads/validate",
		`{"document":`+invalidDoc+`}`, bearer)
	if status != 200 {
		t.Fatalf("validate: %d %v", status, body)
	}
	report := dataOf(t, body)
	if report["valid"] != false {
		t.Fatalf("pins in full document should be invalid: %v", report)
	}

	validDoc := scratchpadHTTPDocument("HTTP scratchpad", "alpha", "before", "")
	status, body, _ = do(t, c, "POST", srv.URL+"/api/v1/scratchpads",
		`{"document":`+validDoc+`}`, bearer)
	if status != 201 {
		t.Fatalf("create: %d %v", status, body)
	}
	created := dataOf(t, body)
	id, _ := created["id"].(string)
	if id == "" || created["version"].(float64) != 1 {
		t.Fatalf("created scratchpad: %v", created)
	}

	// Inventory graph scopes deliberately do not imply scratchpad access.
	status, body, _ = do(t, c, "POST", srv.URL+"/api/v1/scratchpads",
		`{"document":`+validDoc+`}`, map[string]string{"Authorization": "Bearer " + graphTok.Secret})
	if status != 403 {
		t.Fatalf("graph-scoped create: want 403, got %d %v", status, body)
	}

	status, body, _ = do(t, c, "GET", srv.URL+"/api/v1/scratchpads/"+id, "", bearer)
	if status != 200 || dataOf(t, body)["title"] != "HTTP scratchpad" {
		t.Fatalf("get: %d %v", status, body)
	}

	updatedDoc := scratchpadHTTPDocument("HTTP scratchpad", "alpha", "after", "")
	status, body, _ = do(t, c, "PUT", srv.URL+"/api/v1/scratchpads/"+id+"/document",
		`{"document":`+updatedDoc+`}`, bearer)
	if status != 400 || body["code"] != "if_match_required" {
		t.Fatalf("document update without If-Match: %d %v", status, body)
	}
	status, body, _ = do(t, c, "PUT", srv.URL+"/api/v1/scratchpads/"+id+"/document",
		`{"document":`+updatedDoc+`}`, withIfMatch(bearer, "1"))
	if status != 200 || dataOf(t, body)["version"].(float64) != 2 {
		t.Fatalf("document update: %d %v", status, body)
	}

	// Layout uses body base_version as a diagnostic rather than requiring
	// If-Match. A stale base still merges because pins are an overlay.
	layoutBody := `{"base_version":1,"pins":{"alpha":{"x":11,"y":22}},"replace":false}`
	status, body, _ = do(t, c, "PATCH", srv.URL+"/api/v1/scratchpads/"+id+"/layout", layoutBody, bearer)
	if status != 200 {
		t.Fatalf("layout update: %d %v", status, body)
	}
	layout := dataOf(t, body)
	if layout["stale_base_version"] != true {
		t.Fatalf("stale base diagnostic missing: %v", layout)
	}
	sp := layout["scratchpad"].(map[string]any)
	if sp["version"].(float64) != 3 {
		t.Fatalf("layout version = %v, want 3", sp["version"])
	}
	pins := sp["document"].(map[string]any)["layout"].(map[string]any)["pins"].(map[string]any)
	alpha := pins["alpha"].(map[string]any)
	if alpha["x"].(float64) != 11 || alpha["y"].(float64) != 22 {
		t.Fatalf("pins = %v", alpha)
	}

	// Repeating the same layout write is a no-op and must not increment the
	// document version.
	status, body, _ = do(t, c, "PATCH", srv.URL+"/api/v1/scratchpads/"+id+"/layout",
		`{"base_version":3,"pins":{"alpha":{"x":11,"y":22}},"replace":false}`, bearer)
	if status != 200 || dataOf(t, body)["scratchpad"].(map[string]any)["version"].(float64) != 3 {
		t.Fatalf("layout no-op changed version: %d %v", status, body)
	}

	status, body, _ = do(t, c, "POST", srv.URL+"/api/v1/scratchpads/"+id+"/archive", "", bearer)
	if status != 400 || body["code"] != "if_match_required" {
		t.Fatalf("archive without If-Match: %d %v", status, body)
	}
	status, body, _ = do(t, c, "POST", srv.URL+"/api/v1/scratchpads/"+id+"/archive", "", withIfMatch(bearer, "3"))
	if status != 200 {
		t.Fatalf("archive: %d %v", status, body)
	}
	archived := dataOf(t, body)
	if archived["archived_at"] == nil || archived["version"].(float64) != 4 {
		t.Fatalf("archived scratchpad: %v", archived)
	}
	status, body, _ = do(t, c, "PATCH", srv.URL+"/api/v1/scratchpads/"+id+"/layout", layoutBody, bearer)
	if status != 409 {
		t.Fatalf("archived layout write: want 409, got %d %v", status, body)
	}
	status, body, _ = do(t, c, "POST", srv.URL+"/api/v1/scratchpads/"+id+"/unarchive", "", withIfMatch(bearer, "4"))
	if status != 200 || dataOf(t, body)["archived_at"] != nil {
		t.Fatalf("unarchive: %d %v", status, body)
	}

	status, body, _ = do(t, c, "GET", srv.URL+"/api/v1/scratchpads?q=http", "", bearer)
	if status != 200 {
		t.Fatalf("list: %d %v", status, body)
	}
	items, ok := body["data"].([]any)
	if !ok || len(items) != 1 || !strings.Contains(items[0].(map[string]any)["title"].(string), "HTTP") {
		t.Fatalf("list data: %v", body["data"])
	}
}
