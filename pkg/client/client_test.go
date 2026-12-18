package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/httpapi"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/migrations"
	"github.com/tirai/ronce/pkg/client"
)

func newTestClient(t *testing.T) (*client.Client, *service.Service) {
	t.Helper()
	sqlite.SetMigrations(migrations.FS)
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	svc := service.New(db, service.Config{BootstrapSecret: "test-secret", SecureCookies: false})
	pair, err := svc.Setup(ctx, "test-secret", "admin", "long-password-123", nil, "setup")
	if err != nil {
		t.Fatal(err)
	}
	admin := domain.Actor{Type: "user", ID: pair.User.ID, Name: pair.User.Username, Role: domain.RoleAdmin}
	tok, err := svc.CreateAPIToken(ctx, admin, "cli",
		[]string{domain.ScopeRead, domain.ScopeWrite, domain.ScopeRetire, domain.ScopeAudit}, nil, "r")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpapi.New(svc, "test-1.0").Handler())
	t.Cleanup(srv.Close)
	c, err := client.New(srv.URL, tok.Secret)
	if err != nil {
		t.Fatal(err)
	}
	return c, svc
}

func TestNewRequiresConfig(t *testing.T) {
	if _, err := client.New("", "tok"); err == nil {
		t.Fatal("empty URL accepted")
	}
	if _, err := client.New("http://x", ""); err == nil {
		t.Fatal("empty token accepted")
	}
}

func strp(s string) *string { return &s }

func TestResourceRoundTrip(t *testing.T) {
	c, _ := newTestClient(t)
	ctx := context.Background()

	_, body, err := c.CreateResource(ctx, domain.Actor{}, "req", service.ResourceInput{
		Kind: strp("server"), Name: strp("web-01"), Status: strp("active"),
	}, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var env struct {
		Data domain.Resource `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatal(err)
	}
	id := env.Data.ID

	got, err := c.GetResource(ctx, domain.Actor{}, id)
	if err != nil || got.Name != "web-01" || got.Status != "active" {
		t.Fatalf("get: %v %v", got, err)
	}

	updated, err := c.UpdateResource(ctx, domain.Actor{}, "", id,
		service.ResourceInput{Owner: strp("platform")}, 1)
	if err != nil || updated.Version != 2 || updated.Owner != "platform" {
		t.Fatalf("update: %v %v", updated, err)
	}

	// Stale version → 412 surfaced as *APIError.
	_, err = c.UpdateResource(ctx, domain.Actor{}, "", id,
		service.ResourceInput{Owner: strp("x")}, 1)
	var ae *client.APIError
	if !errors.As(err, &ae) || ae.StatusCode != 412 || ae.Code != "version_conflict" {
		t.Fatalf("want 412 version_conflict APIError, got %v", err)
	}

	if err := c.RetireResource(ctx, domain.Actor{}, "", id, 2); err != nil {
		t.Fatalf("retire: %v", err)
	}
	_, err = c.GetResource(ctx, domain.Actor{}, id)
	if !errors.As(err, &ae) || ae.StatusCode != 404 {
		t.Fatalf("retired resource: want 404, got %v", err)
	}
}

func TestListFiltersReachServer(t *testing.T) {
	c, _ := newTestClient(t)
	ctx := context.Background()
	mk := func(kind, name string) {
		if _, _, err := c.CreateResource(ctx, domain.Actor{}, "", service.ResourceInput{
			Kind: strp(kind), Name: strp(name)}, ""); err != nil {
			t.Fatal(err)
		}
	}
	mk("server", "web-01")
	mk("application", "api-svc")

	page, err := c.ListResources(ctx, domain.Actor{}, sqlite.ResourceFilter{Kind: "server"})
	if err != nil || len(page.Data) != 1 || page.Data[0].Name != "web-01" {
		t.Fatalf("kind filter: %v %v", page.Data, err)
	}
	page, err = c.ListResources(ctx, domain.Actor{}, sqlite.ResourceFilter{Query: "api"})
	if err != nil || len(page.Data) != 1 {
		t.Fatalf("fts filter: %v %v", page.Data, err)
	}
}

func TestRelationshipAndAuditFlow(t *testing.T) {
	c, _ := newTestClient(t)
	ctx := context.Background()
	mk := func(kind, name string) string {
		_, body, err := c.CreateResource(ctx, domain.Actor{}, "", service.ResourceInput{
			Kind: strp(kind), Name: strp(name)}, "")
		if err != nil {
			t.Fatal(err)
		}
		var env struct {
			Data domain.Resource `json:"data"`
		}
		_ = json.Unmarshal(body, &env)
		return env.Data.ID
	}
	h := mk("server", "host")
	app := mk("application", "app")

	rel, err := c.CreateRelationship(ctx, domain.Actor{}, "", service.RelationshipInput{
		SourceID: strp(h), TargetID: strp(app), Kind: strp(domain.RelHosts)})
	if err != nil {
		t.Fatalf("link: %v", err)
	}
	rels, err := c.ListRelationships(ctx, domain.Actor{}, sqlite.RelationshipFilter{ResourceID: h})
	if err != nil || len(rels.Data) != 1 {
		t.Fatalf("list rels: %v %v", rels.Data, err)
	}
	if err := c.DeleteRelationship(ctx, domain.Actor{}, "", rel.ID, rel.Version); err != nil {
		t.Fatalf("delete rel: %v", err)
	}

	// Audit scope included in test token.
	events, err := c.ListAuditEvents(ctx, domain.Actor{}, sqlite.AuditFilter{Action: "create"})
	if err != nil || len(events.Data) < 3 {
		t.Fatalf("audit log missing create events: %v %v", events.Data, err)
	}
}

func TestAPIErrorMapping(t *testing.T) {
	c, _ := newTestClient(t)
	ctx := context.Background()

	// Server-side validation errors carry the envelope through.
	_, _, err := c.CreateResource(ctx, domain.Actor{}, "", service.ResourceInput{
		Kind: strp("server"), Name: strp("x"), Status: strp("bogus")}, "")
	var ae *client.APIError
	if !errors.As(err, &ae) {
		t.Fatalf("want *APIError, got %T", err)
	}
	if ae.StatusCode != 422 || ae.Code != "validation" || ae.Details == nil {
		t.Fatalf("envelope not preserved: %+v", ae)
	}

	for status, want := range map[int]int{400: 2, 401: 3, 403: 4, 404: 5, 409: 6, 412: 6, 500: 1} {
		ae := &client.APIError{StatusCode: status}
		if ae.ExitCode() != want {
			t.Errorf("ExitCode(%d) = %d, want %d", status, ae.ExitCode(), want)
		}
	}
}

func TestVersion(t *testing.T) {
	c, _ := newTestClient(t)
	v, err := c.Version(context.Background())
	if err != nil || v != "test-1.0" {
		t.Fatalf("version = %q err %v", v, err)
	}
}

func TestGapIgnoreRoundTrip(t *testing.T) {
	c, _ := newTestClient(t)
	ctx := context.Background()
	actor := domain.Actor{}
	_, body, err := c.CreateResource(ctx, actor, "", service.ResourceInput{
		Kind: strp("server"), Name: strp("stateless"), Status: strp("active"),
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Data domain.Resource `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatal(err)
	}
	id := env.Data.ID
	const issue = "missing_backup_documentation"
	ignore, err := c.IgnoreGap(ctx, actor, "", id, issue, service.GapIgnoreInput{})
	if err != nil || ignore.ResourceID != id || ignore.ActorName != "cli" {
		t.Fatalf("ignore via REST client: %+v %v", ignore, err)
	}
	gaps, err := c.ListDocumentationGaps(ctx, actor, 90, 5000, true)
	if err != nil || len(gaps) != 1 || len(gaps[0].Ignored) != 1 || gaps[0].Ignored[0].Issue != issue {
		t.Fatalf("read ignored gap via REST client: %+v %v", gaps, err)
	}
	if err := c.RestoreGap(ctx, actor, "", id, issue); err != nil {
		t.Fatal(err)
	}
	gaps, err = c.ListDocumentationGaps(ctx, actor, 90, 5000, true)
	if err != nil || len(gaps) != 1 || len(gaps[0].Ignored) != 0 {
		t.Fatalf("restore via REST client: %+v %v", gaps, err)
	}
}
