package httpapi_test

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/tirai/ronce/internal/httpapi"
	"github.com/tirai/ronce/internal/oauth"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/migrations"
)

// fakeProvider stubs the provider half of the flow; Exchange returns a
// fixed identity so the callback can be exercised without Google.
type fakeProvider struct {
	identity *oauth.Identity
	err      error
	authURL  string
}

func (f *fakeProvider) ID() string   { return "google" }
func (f *fakeProvider) Name() string { return "Google" }
func (f *fakeProvider) AuthCodeURL(state, verifier string) string {
	return f.authURL + "?state=" + state
}
func (f *fakeProvider) Exchange(_ context.Context, _, _ string) (*oauth.Identity, error) {
	return f.identity, f.err
}

func newOAuthServer(t *testing.T, p *fakeProvider) *httptest.Server {
	t.Helper()
	sqlite.SetMigrations(migrations.FS)
	db, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	svc := service.New(db, service.Config{
		BootstrapSecret: "test-secret",
		SecureCookies:   false,
		OAuthProviders: map[string]service.OAuthProvider{
			"google": {Provider: p},
		},
	})
	srv := httptest.NewServer(httpapi.New(svc, "test-1.0").Handler())
	t.Cleanup(srv.Close)
	return srv
}

// noFollow prevents the test client from chasing redirects so the
// flow's 302s can be inspected directly.
func noFollow(c *http.Client) *http.Client {
	c.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return c
}

func cookieValue(t *testing.T, c *http.Client, baseURL, name string) string {
	t.Helper()
	// Flow cookies are path-scoped to /api/v1/auth/oauth — query the jar
	// with a URL under that path or they won't be returned.
	u, err := url.Parse(baseURL + "/api/v1/auth/oauth/x")
	if err != nil {
		t.Fatal(err)
	}
	jar, ok := c.Jar.(*cookiejar.Jar)
	if !ok {
		t.Fatal("client has no cookie jar")
	}
	for _, ck := range jar.Cookies(u) {
		if ck.Name == name {
			return ck.Value
		}
	}
	return ""
}

func sessionCookieValue(t *testing.T, c *http.Client, baseURL string) string {
	t.Helper()
	u, err := url.Parse(baseURL + "/")
	if err != nil {
		t.Fatal(err)
	}
	jar, _ := c.Jar.(*cookiejar.Jar)
	for _, ck := range jar.Cookies(u) {
		if ck.Name == "ronce_session" {
			return ck.Value
		}
	}
	return ""
}

func TestAuthProvidersEndpoint(t *testing.T) {
	srv, _ := newTestServer(t)
	status, body, _ := do(t, srv.Client(), "GET", srv.URL+"/api/v1/auth/providers", "", nil)
	if status != 200 {
		t.Fatalf("providers: %d %v", status, body)
	}
	if d, ok := body["data"].([]any); !ok || len(d) != 0 {
		t.Fatalf("want empty provider list, got %v", body["data"])
	}

	osrv := newOAuthServer(t, &fakeProvider{})
	status, body, _ = do(t, osrv.Client(), "GET", osrv.URL+"/api/v1/auth/providers", "", nil)
	if status != 200 {
		t.Fatalf("providers: %d %v", status, body)
	}
	d, ok := body["data"].([]any)
	if !ok || len(d) != 1 {
		t.Fatalf("want 1 provider, got %v", body["data"])
	}
	p := d[0].(map[string]any)
	if p["id"] != "google" || p["name"] != "Google" {
		t.Fatalf("provider = %v", p)
	}
}

func TestOAuthBeginRedirect(t *testing.T) {
	fp := &fakeProvider{authURL: "https://accounts.google.com/o/oauth2/v2/auth"}
	srv := newOAuthServer(t, fp)
	c := noFollow(jarClient(t))

	resp, err := c.Get(srv.URL + "/api/v1/auth/oauth/google")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 302 {
		t.Fatalf("begin status = %d, want 302", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if loc == "" || loc[:10] != "https://ac" {
		t.Fatalf("redirect = %q", loc)
	}
	if cookieValue(t, c, srv.URL, "ronce_oauth_state") == "" {
		t.Fatal("state cookie not set")
	}
	if cookieValue(t, c, srv.URL, "ronce_oauth_verifier") == "" {
		t.Fatal("verifier cookie not set")
	}

	// Unknown provider → 404 JSON, no redirect.
	status, body, _ := do(t, c, "GET", srv.URL+"/api/v1/auth/oauth/github", "", nil)
	if status != 404 || body["code"] != "oauth_provider" {
		t.Fatalf("unknown provider: %d %v", status, body)
	}
}

func TestOAuthCallbackStateGuard(t *testing.T) {
	fp := &fakeProvider{
		authURL:  "https://example.test/auth",
		identity: &oauth.Identity{Provider: "google", Subject: "s", Email: "a@b.c", EmailVerified: true},
	}
	srv := newOAuthServer(t, fp)
	c := noFollow(jarClient(t))

	// Callback without a prior begin: no state cookie → bounced to
	// /login?error=oauth_state (login CSRF protection).
	resp, err := c.Get(srv.URL + "/api/v1/auth/oauth/google/callback?code=x&state=forged")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 302 || resp.Header.Get("Location") != "/login?error=oauth_state" {
		t.Fatalf("forged state: %d → %s", resp.StatusCode, resp.Header.Get("Location"))
	}

	// Begin, then replay with a *different* state than the cookie.
	if _, err := c.Get(srv.URL + "/api/v1/auth/oauth/google"); err != nil {
		t.Fatal(err)
	}
	resp, err = c.Get(srv.URL + "/api/v1/auth/oauth/google/callback?code=x&state=forged")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.Header.Get("Location") != "/login?error=oauth_state" {
		t.Fatalf("mismatched state: → %s", resp.Header.Get("Location"))
	}
}

func TestOAuthCallbackSuccess(t *testing.T) {
	fp := &fakeProvider{
		authURL: "https://example.test/auth",
		identity: &oauth.Identity{
			Provider: "google", Subject: "sub-1",
			Email: "new@corp.example", EmailVerified: true,
		},
	}
	srv := newOAuthServer(t, fp)
	c := noFollow(jarClient(t))

	if _, err := c.Get(srv.URL + "/api/v1/auth/oauth/google"); err != nil {
		t.Fatal(err)
	}
	state := cookieValue(t, c, srv.URL, "ronce_oauth_state")
	if state == "" {
		t.Fatal("no state cookie after begin")
	}
	resp, err := c.Get(srv.URL +
		"/api/v1/auth/oauth/google/callback?code=authcode&state=" + state)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 302 || resp.Header.Get("Location") != "/" {
		t.Fatalf("callback: %d → %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	if sessionCookieValue(t, c, srv.URL) == "" {
		t.Fatal("session cookie not set after callback")
	}

	// The issued session is real: /auth/me resolves and reports the
	// linked provider plus viewer permissions (no password).
	status, body, _ := do(t, c, "GET", srv.URL+"/api/v1/auth/me", "", nil)
	if status != 200 {
		t.Fatalf("me: %d %v", status, body)
	}
	d := dataOf(t, body)
	if d["has_password"] != false {
		t.Fatalf("has_password = %v, want false for OAuth-only account", d["has_password"])
	}
	provs, ok := d["oauth_providers"].([]any)
	if !ok || len(provs) != 1 || provs[0] != "google" {
		t.Fatalf("oauth_providers = %v", d["oauth_providers"])
	}
	perms, _ := d["permissions"].([]any)
	if len(perms) != 2 || perms[0] != "graph:read" || perms[1] != "scratchpad:read" {
		t.Fatalf("permissions = %v, want [graph:read scratchpad:read] for provisioned viewer", perms)
	}
	// Flow cookies are cleared after use.
	if cookieValue(t, c, srv.URL, "ronce_oauth_state") != "" {
		t.Fatal("state cookie not cleared")
	}
}

func TestOAuthCallbackErrorMapping(t *testing.T) {
	fp := &fakeProvider{
		authURL: "https://example.test/auth",
		identity: &oauth.Identity{
			Provider: "google", Subject: "s",
			Email: "x@other.example", EmailVerified: true,
		},
	}
	srv := newOAuthServer(t, fp)
	c := noFollow(jarClient(t))

	// Provider-side denial short-circuits before state is even checked.
	resp, err := c.Get(srv.URL + "/api/v1/auth/oauth/google/callback?error=access_denied")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.Header.Get("Location") != "/login?error=oauth_denied" {
		t.Fatalf("denied: → %s", resp.Header.Get("Location"))
	}
}
