package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/httpapi"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/migrations"
)

func newTestServer(t *testing.T) (*httptest.Server, *service.Service) {
	t.Helper()
	sqlite.SetMigrations(migrations.FS)
	db, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	svc := service.New(db, service.Config{
		BootstrapSecret: "test-secret",
		SecureCookies:   false, // httptest is plain HTTP
	})
	srv := httptest.NewServer(httpapi.New(svc, "test-1.0").Handler())
	t.Cleanup(srv.Close)
	return srv, svc
}

// jarClient returns an http.Client that persists cookies (like a browser).
func jarClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar}
}

func do(t *testing.T, c *http.Client, method, url, body string, headers map[string]string) (int, map[string]any, *http.Response) {
	t.Helper()
	var rdr *strings.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	} else {
		rdr = strings.NewReader("")
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var parsed map[string]any
	var raw [1 << 20]byte
	n, _ := resp.Body.Read(raw[:])
	_ = json.Unmarshal(raw[:n], &parsed)
	return resp.StatusCode, parsed, resp
}

func dataOf(t *testing.T, env map[string]any) map[string]any {
	t.Helper()
	d, ok := env["data"].(map[string]any)
	if !ok {
		t.Fatalf("response has no data object: %v", env)
	}
	return d
}

func TestPublicEndpoints(t *testing.T) {
	srv, _ := newTestServer(t)
	c := srv.Client()

	status, body, _ := do(t, c, "GET", srv.URL+"/healthz", "", nil)
	if status != 200 || body["status"] != "ok" {
		t.Fatalf("healthz: %d %v", status, body)
	}
	status, body, _ = do(t, c, "GET", srv.URL+"/readyz", "", nil)
	if status != 200 || body["status"] != "ready" {
		t.Fatalf("readyz: %d %v", status, body)
	}
	status, body, _ = do(t, c, "GET", srv.URL+"/api/v1/version", "", nil)
	if status != 200 || body["version"] != "test-1.0" {
		t.Fatalf("version: %d %v", status, body)
	}
}

func TestAuthRequired(t *testing.T) {
	srv, _ := newTestServer(t)
	c := srv.Client()
	status, body, _ := do(t, c, "GET", srv.URL+"/api/v1/resources", "", nil)
	if status != 401 || body["code"] != "unauthorized" {
		t.Fatalf("want 401 unauthorized, got %d %v", status, body)
	}
}

// TestSessionFlow exercises the browser path end to end: setup → cookies
// → CSRF → CRUD with If-Match → logout revocation.
func TestSessionFlow(t *testing.T) {
	srv, _ := newTestServer(t)
	c := jarClient(t)

	// First-run setup mints session + CSRF cookies.
	status, body, _ := do(t, c, "POST", srv.URL+"/api/v1/auth/setup",
		`{"secret":"test-secret","username":"admin","password":"long-password-123"}`, nil)
	if status != 201 {
		t.Fatalf("setup: %d %v", status, body)
	}
	csrf := dataOf(t, body)["csrf_token"].(string)
	if csrf == "" {
		t.Fatal("no csrf token in setup response")
	}

	status, body, _ = do(t, c, "GET", srv.URL+"/api/v1/auth/me", "", nil)
	if status != 200 {
		t.Fatalf("me: %d %v", status, body)
	}

	// Cookie-authenticated mutation without CSRF is rejected.
	status, body, _ = do(t, c, "POST", srv.URL+"/api/v1/resources",
		`{"kind":"server","name":"web-01"}`, nil)
	if status != 403 || body["code"] != "csrf" {
		t.Fatalf("mutation without CSRF: want 403 csrf, got %d %v", status, body)
	}

	csrfH := map[string]string{"X-CSRF-Token": csrf}
	status, body, _ = do(t, c, "POST", srv.URL+"/api/v1/resources",
		`{"kind":"server","name":"web-01"}`, csrfH)
	if status != 201 {
		t.Fatalf("create with CSRF: %d %v", status, body)
	}
	res := dataOf(t, body)
	id := res["id"].(string)
	if res["version"].(float64) != 1 {
		t.Fatalf("new resource version = %v, want 1", res["version"])
	}

	// Optimistic concurrency over HTTP.
	status, body, _ = do(t, c, "PATCH", srv.URL+"/api/v1/resources/"+id,
		`{"owner":"platform"}`, csrfH)
	if status != 400 || body["code"] != "if_match_required" {
		t.Fatalf("PATCH without If-Match: want 400, got %d %v", status, body)
	}
	status, body, _ = do(t, c, "PATCH", srv.URL+"/api/v1/resources/"+id,
		`{"owner":"platform"}`, withIfMatch(csrfH, "1"))
	if status != 200 || dataOf(t, body)["version"].(float64) != 2 {
		t.Fatalf("PATCH v1: %d %v", status, body)
	}
	status, body, _ = do(t, c, "PATCH", srv.URL+"/api/v1/resources/"+id,
		`{"owner":"other"}`, withIfMatch(csrfH, "1"))
	if status != 412 || body["code"] != "version_conflict" {
		t.Fatalf("stale If-Match: want 412, got %d %v", status, body)
	}

	status, body, _ = do(t, c, "DELETE", srv.URL+"/api/v1/resources/"+id,
		"", withIfMatch(csrfH, "2"))
	if status != 200 {
		t.Fatalf("retire: %d %v", status, body)
	}

	// Logout revokes the session.
	status, _, _ = do(t, c, "POST", srv.URL+"/api/v1/auth/logout", "", csrfH)
	if status != 200 {
		t.Fatalf("logout: %d", status)
	}
	status, _, _ = do(t, c, "GET", srv.URL+"/api/v1/auth/me", "", nil)
	if status != 401 {
		t.Fatalf("me after logout: want 401, got %d", status)
	}
}

func withIfMatch(h map[string]string, v string) map[string]string {
	out := map[string]string{}
	for k, x := range h {
		out[k] = x
	}
	out["If-Match"] = v
	return out
}

func TestBearerTokenAuth(t *testing.T) {
	srv, svc := newTestServer(t)
	ctx := context.Background()
	pair, err := svc.Setup(ctx, "test-secret", "admin", "long-password-123", nil, "setup")
	if err != nil {
		t.Fatal(err)
	}
	admin := domain.Actor{Type: "user", ID: pair.User.ID, Name: pair.User.Username, Role: domain.RoleAdmin}
	tok, err := svc.CreateAPIToken(ctx, admin, "agent",
		[]string{domain.ScopeRead, domain.ScopeWrite}, nil, "r")
	if err != nil {
		t.Fatal(err)
	}

	c := srv.Client()
	bearer := map[string]string{"Authorization": "Bearer " + tok.Secret}

	// Bearer-auth mutations do not require CSRF (no ambient cookie).
	status, body, _ := do(t, c, "POST", srv.URL+"/api/v1/resources",
		`{"kind":"server","name":"api-01"}`, bearer)
	if status != 201 {
		t.Fatalf("token create: %d %v", status, body)
	}

	status, body, _ = do(t, c, "GET", srv.URL+"/api/v1/resources",
		"", map[string]string{"Authorization": "Bearer wrong"})
	if status != 401 {
		t.Fatalf("bad bearer: want 401, got %d %v", status, body)
	}
}

// TestValidationErrorEnvelope proves the runtime validator surfaces
// through the REST error envelope with field-level details.
func TestValidationErrorEnvelope(t *testing.T) {
	srv, svc := newTestServer(t)
	ctx := context.Background()
	pair, _ := svc.Setup(ctx, "test-secret", "admin", "long-password-123", nil, "setup")
	admin := domain.Actor{Type: "user", ID: pair.User.ID, Name: pair.User.Username, Role: domain.RoleAdmin}
	tok, _ := svc.CreateAPIToken(ctx, admin, "agent",
		[]string{domain.ScopeRead, domain.ScopeWrite}, nil, "r")

	c := srv.Client()
	status, body, _ := do(t, c, "POST", srv.URL+"/api/v1/resources",
		`{"kind":"server","name":"x","status":"bogus"}`,
		map[string]string{"Authorization": "Bearer " + tok.Secret})
	if status != 422 || body["code"] != "validation" {
		t.Fatalf("want 422 validation, got %d %v", status, body)
	}
	details, ok := body["details"].([]any)
	if !ok || len(details) == 0 {
		t.Fatalf("missing field details in envelope: %v", body)
	}
	fe := details[0].(map[string]any)
	if fe["field"] != "status" || fe["rule"] != "oneof" {
		t.Fatalf("unexpected field error: %v", fe)
	}
}

func TestBadJSONEnvelopes(t *testing.T) {
	srv, svc := newTestServer(t)
	ctx := context.Background()
	pair, _ := svc.Setup(ctx, "test-secret", "admin", "long-password-123", nil, "setup")
	admin := domain.Actor{Type: "user", ID: pair.User.ID, Name: pair.User.Username, Role: domain.RoleAdmin}
	tok, _ := svc.CreateAPIToken(ctx, admin, "agent",
		[]string{domain.ScopeRead, domain.ScopeWrite}, nil, "r")
	bearer := map[string]string{"Authorization": "Bearer " + tok.Secret}
	c := srv.Client()

	status, body, _ := do(t, c, "POST", srv.URL+"/api/v1/resources", `{`, bearer)
	if status != 400 || body["code"] != "bad_json" {
		t.Fatalf("truncated JSON: want 400 bad_json, got %d %v", status, body)
	}
	status, body, _ = do(t, c, "POST", srv.URL+"/api/v1/resources",
		`{"kind":"server","name":"x","zzz":1}`, bearer)
	if status != 400 || body["code"] != "bad_json" {
		t.Fatalf("unknown field: want 400 bad_json, got %d %v", status, body)
	}
}

func TestResponseHeaders(t *testing.T) {
	srv, _ := newTestServer(t)
	c := srv.Client()

	_, _, resp := do(t, c, "GET", srv.URL+"/healthz", "", nil)
	if resp.Header.Get("X-Request-ID") == "" {
		t.Fatal("missing X-Request-ID")
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}
	if resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatal("missing frame denial")
	}

	// A caller-supplied request ID is echoed back.
	_, _, resp = do(t, c, "GET", srv.URL+"/healthz", "",
		map[string]string{"X-Request-ID": "my-trace-1"})
	if resp.Header.Get("X-Request-ID") != "my-trace-1" {
		t.Fatalf("request ID not echoed: %q", resp.Header.Get("X-Request-ID"))
	}
}
