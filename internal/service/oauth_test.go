package service_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/oauth"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/migrations"
)

// fakeProvider is a stub oauth.Provider: Exchange returns whatever
// identity the test configured.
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

func newOAuthSvc(t *testing.T, p *fakeProvider, domains []string) *service.Service {
	t.Helper()
	sqlite.SetMigrations(migrations.FS)
	db, err := sqlite.Open(context.Background(),
		filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return service.New(db, service.Config{
		BootstrapSecret: "test-secret",
		OAuthProviders: map[string]service.OAuthProvider{
			"google": {Provider: p, AllowedDomains: domains},
		},
	})
}

func googleIdentity(email string) *oauth.Identity {
	return &oauth.Identity{
		Provider: "google", Subject: "sub-" + email,
		Email: email, EmailVerified: true, Name: "Test",
	}
}

func TestOAuthProvisionFirstLogin(t *testing.T) {
	fp := &fakeProvider{identity: googleIdentity("alice@corp.example")}
	svc := newOAuthSvc(t, fp, nil)
	ctx := context.Background()

	pair, err := svc.OAuthLogin(ctx, "google", "code", "verifier", "req-1")
	if err != nil {
		t.Fatalf("OAuthLogin: %v", err)
	}
	u := pair.User
	if u.Username != "alice" || u.Role != domain.RoleViewer || u.Email != "alice@corp.example" {
		t.Fatalf("provisioned user = %+v", u)
	}
	if pair.SessionToken == "" || pair.CSRFToken == "" {
		t.Fatal("session tokens missing")
	}
	// OAuth-only user has no usable password.
	_, hash, err := svc.DB().GetUserWithHash(ctx, u.ID)
	if err != nil || hash != "" {
		t.Fatalf("password hash = %q, want empty", hash)
	}
	provs, _ := svc.DB().ListOAuthProviders(ctx, u.ID)
	if len(provs) != 1 || provs[0] != "google" {
		t.Fatalf("linked providers = %v", provs)
	}

	// Second login resolves the same user — no duplicate, no re-provision.
	pair2, err := svc.OAuthLogin(ctx, "google", "code2", "verifier", "req-2")
	if err != nil {
		t.Fatalf("second OAuthLogin: %v", err)
	}
	if pair2.User.ID != u.ID {
		t.Fatalf("second login user %s, want %s", pair2.User.ID, u.ID)
	}
	users, _ := svc.DB().ListUsers(ctx)
	if len(users) != 1 {
		t.Fatalf("users = %d, want 1", len(users))
	}
}

func TestOAuthLinksByEmail(t *testing.T) {
	fp := &fakeProvider{identity: googleIdentity("bob@corp.example")}
	svc := newOAuthSvc(t, fp, nil)
	ctx := context.Background()

	// Pre-provisioned editor with matching email gets linked, keeping
	// the admin-assigned role instead of the viewer default.
	existing, err := svc.CreateUser(ctx, admin, "bobby", "bob@corp.example",
		"long-enough-password", domain.RoleEditor, "r1")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	pair, err := svc.OAuthLogin(ctx, "google", "code", "v", "r2")
	if err != nil {
		t.Fatalf("OAuthLogin: %v", err)
	}
	if pair.User.ID != existing.ID || pair.User.Role != domain.RoleEditor {
		t.Fatalf("linked user = %+v, want editor %s", pair.User, existing.ID)
	}
}

func TestOAuthUsernameDedupe(t *testing.T) {
	// Same local part, different domains → suffixes -2.
	fp := &fakeProvider{identity: googleIdentity("sam@a.example")}
	svc := newOAuthSvc(t, fp, nil)
	ctx := context.Background()
	first, err := svc.OAuthLogin(ctx, "google", "c", "v", "r")
	if err != nil {
		t.Fatalf("first login: %v", err)
	}
	fp.identity = googleIdentity("sam@b.example")
	second, err := svc.OAuthLogin(ctx, "google", "c", "v", "r")
	if err != nil {
		t.Fatalf("second login: %v", err)
	}
	if first.User.Username != "sam" || second.User.Username != "sam-2" {
		t.Fatalf("usernames = %q, %q", first.User.Username, second.User.Username)
	}
}

func TestOAuthPolicyRejections(t *testing.T) {
	ctx := context.Background()

	// Unverified provider email is never trusted.
	fp := &fakeProvider{identity: &oauth.Identity{
		Provider: "google", Subject: "s1", Email: "x@corp.example", EmailVerified: false}}
	svc := newOAuthSvc(t, fp, nil)
	if _, err := svc.OAuthLogin(ctx, "google", "c", "v", "r"); err == nil ||
		domain.AsErr(err).Code != "oauth_email_unverified" {
		t.Fatalf("unverified email: %v", err)
	}

	// Domain allowlist rejects foreign domains.
	fp = &fakeProvider{identity: googleIdentity("x@evil.example")}
	svc = newOAuthSvc(t, fp, []string{"corp.example"})
	if _, err := svc.OAuthLogin(ctx, "google", "c", "v", "r"); err == nil ||
		domain.AsErr(err).Code != "oauth_domain" {
		t.Fatalf("foreign domain: %v", err)
	}
	// …and accepts listed ones (case-insensitive on both sides).
	fp.identity = googleIdentity("ok@Corp.Example")
	if _, err := svc.OAuthLogin(ctx, "google", "c", "v", "r"); err != nil {
		t.Fatalf("allowed domain: %v", err)
	}

	// Exchange failure maps to oauth_exchange.
	fp = &fakeProvider{err: errors.New("google down")}
	svc = newOAuthSvc(t, fp, nil)
	if _, err := svc.OAuthLogin(ctx, "google", "c", "v", "r"); err == nil ||
		domain.AsErr(err).Code != "oauth_exchange" {
		t.Fatalf("exchange failure: %v", err)
	}

	// Unknown provider is a 404.
	if _, err := svc.OAuthLogin(ctx, "github", "c", "v", "r"); err == nil ||
		domain.AsErr(err).StatusCode != 404 {
		t.Fatalf("unknown provider: %v", err)
	}
}

func TestOAuthDisabledUserRejected(t *testing.T) {
	fp := &fakeProvider{identity: googleIdentity("gone@corp.example")}
	svc := newOAuthSvc(t, fp, nil)
	ctx := context.Background()
	pair, err := svc.OAuthLogin(ctx, "google", "c", "v", "r")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	off := false
	if _, err := svc.UpdateUser(ctx, admin, pair.User.ID,
		service.UserInput{Active: &off}, "r"); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := svc.OAuthLogin(ctx, "google", "c", "v", "r"); err == nil ||
		domain.AsErr(err).StatusCode != 403 {
		t.Fatalf("disabled user login: %v", err)
	}
}
