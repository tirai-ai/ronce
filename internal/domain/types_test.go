package domain_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/tirai/ronce/internal/domain"
)

func TestActorAuthorizationMatrix(t *testing.T) {
	all := []domain.Permission{
		domain.PermGraphRead, domain.PermGraphWrite, domain.PermGraphRetire,
		domain.PermAuditRead, domain.PermUsersManage, domain.PermTokensManage,
		domain.PermScratchpadRead, domain.PermScratchpadWrite,
	}
	cases := []struct {
		name  string
		actor domain.Actor
		want  map[domain.Permission]bool
	}{
		{"admin", domain.Actor{Type: "user", Role: domain.RoleAdmin}, map[domain.Permission]bool{
			domain.PermGraphRead: true, domain.PermGraphWrite: true, domain.PermGraphRetire: true,
			domain.PermAuditRead: true, domain.PermUsersManage: true, domain.PermTokensManage: true,
			domain.PermScratchpadRead: true, domain.PermScratchpadWrite: true,
		}},
		{"editor", domain.Actor{Type: "user", Role: domain.RoleEditor}, map[domain.Permission]bool{
			domain.PermGraphRead: true, domain.PermGraphWrite: true, domain.PermGraphRetire: true,
			domain.PermScratchpadRead: true, domain.PermScratchpadWrite: true,
		}},
		{"viewer", domain.Actor{Type: "user", Role: domain.RoleViewer}, map[domain.Permission]bool{
			domain.PermGraphRead: true, domain.PermScratchpadRead: true,
		}},
		{"user unknown role", domain.Actor{Type: "user", Role: "superuser"}, nil},
		{"token read", domain.Actor{Type: "token", Scopes: []string{domain.ScopeRead}}, map[domain.Permission]bool{
			domain.PermGraphRead: true,
		}},
		{"token write only", domain.Actor{Type: "token", Scopes: []string{domain.ScopeWrite}}, map[domain.Permission]bool{
			domain.PermGraphWrite: true,
		}},
		{"token read+write", domain.Actor{Type: "token", Scopes: []string{domain.ScopeRead, domain.ScopeWrite}}, map[domain.Permission]bool{
			domain.PermGraphRead: true, domain.PermGraphWrite: true,
		}},
		{"token full", domain.Actor{Type: "token", Scopes: []string{domain.ScopeRead, domain.ScopeWrite, domain.ScopeRetire, domain.ScopeAudit}}, map[domain.Permission]bool{
			domain.PermGraphRead: true, domain.PermGraphWrite: true, domain.PermGraphRetire: true, domain.PermAuditRead: true,
		}},
		{"token scratchpad read+write", domain.Actor{Type: "token", Scopes: []string{domain.ScopeScratchpadRead, domain.ScopeScratchpadWrite}}, map[domain.Permission]bool{
			domain.PermScratchpadRead: true, domain.PermScratchpadWrite: true,
		}},
		{"token unknown scope", domain.Actor{Type: "token", Scopes: []string{"admin"}}, nil},
		{"empty actor", domain.Actor{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, perm := range all {
				if got := tc.actor.Can(perm); got != tc.want[perm] {
					t.Errorf("Can(%s) = %v, want %v", perm, got, tc.want[perm])
				}
			}
		})
	}

	// System actors are always authorized even though they do not carry an
	// explicit permission list.
	for _, perm := range all {
		if !((domain.Actor{Type: "system"}).Can(perm)) {
			t.Errorf("system actor cannot %s", perm)
		}
	}
}

func TestActorPermissions(t *testing.T) {
	perms := domain.Actor{Type: "user", Role: domain.RoleAdmin}.Permissions()
	if len(perms) != 8 {
		t.Fatalf("admin permissions = %v, want 8 entries", perms)
	}
	// Unknown scopes contribute nothing; duplicates collapse.
	perms = domain.Actor{Type: "token", Scopes: []string{
		domain.ScopeRead, domain.ScopeRead, "bogus"}}.Permissions()
	if len(perms) != 1 || perms[0] != domain.PermGraphRead {
		t.Fatalf("token permissions = %v, want [graph:read]", perms)
	}
}

func TestAsErr(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"not found", domain.ErrNotFound, 404, "not_found"},
		{"wrapped not found", fmt.Errorf("get resource: %w", domain.ErrNotFound), 404, "not_found"},
		{"version conflict", domain.ErrVersionConflict, 412, "version_conflict"},
		{"domain err passthrough", domain.NewErr(403, "forbidden", "nope"), 403, "forbidden"},
		{"unknown", errors.New("boom"), 500, "internal_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			de := domain.AsErr(tc.err)
			if de.StatusCode != tc.wantStatus || de.Code != tc.wantCode {
				t.Fatalf("AsErr = %d/%s, want %d/%s", de.StatusCode, de.Code, tc.wantStatus, tc.wantCode)
			}
		})
	}
}

func TestValidPredicates(t *testing.T) {
	for _, s := range []string{domain.StatusPlanned, domain.StatusActive, domain.StatusRetired, domain.StatusUnknown} {
		if !domain.ValidStatus(s) {
			t.Errorf("ValidStatus(%q) = false", s)
		}
	}
	for _, s := range []string{"", "Active", "deleted", "bogus"} {
		if domain.ValidStatus(s) {
			t.Errorf("ValidStatus(%q) = true", s)
		}
	}

	for _, s := range []string{"server", "a", strings.Repeat("x", 64), "k8s_node"} {
		if !domain.ValidKindName(s) {
			t.Errorf("ValidKindName(%q) = false", s)
		}
	}
	for _, s := range []string{"", "Server", "9lives", "-x", "has space", strings.Repeat("x", 65)} {
		if domain.ValidKindName(s) {
			t.Errorf("ValidKindName(%q) = true", s)
		}
	}

	for _, s := range []string{"admin", "a.b-c_d", strings.Repeat("u", 64)} {
		if !domain.ValidUsername(s) {
			t.Errorf("ValidUsername(%q) = false", s)
		}
	}
	for _, s := range []string{"", "has space", "bad/name", strings.Repeat("u", 65)} {
		if domain.ValidUsername(s) {
			t.Errorf("ValidUsername(%q) = true", s)
		}
	}

	for _, s := range []string{"", domain.LayerInfra, domain.LayerL3, domain.LayerL4, domain.LayerL7} {
		if !domain.ValidOSILayer(s) {
			t.Errorf("ValidOSILayer(%q) = false", s)
		}
	}
	for _, s := range []string{"L2", "l3", "layer3"} {
		if domain.ValidOSILayer(s) {
			t.Errorf("ValidOSILayer(%q) = true", s)
		}
	}
}

func TestEdgeRules(t *testing.T) {
	// depends_on is deliberately unconstrained.
	if !domain.EdgeAllowed(domain.RelDependsOn, "application", "region") {
		t.Fatal("depends_on must be unconstrained")
	}
	// Constrained matrix entries.
	if !domain.EdgeAllowed(domain.RelHosts, "server", "application") {
		t.Fatal("server hosts application should be allowed")
	}
	if domain.EdgeAllowed(domain.RelHosts, "application", "server") {
		t.Fatal("application hosts server must be rejected (infra→workload only)")
	}
	if !domain.EdgeAllowed(domain.RelContains, "site", "server") {
		t.Fatal("site contains server should be allowed")
	}
	// Source kind missing from the matrix means no allowed targets.
	if domain.EdgeAllowed(domain.RelContains, "api_endpoint", "server") {
		t.Fatal("api_endpoint contains anything must be rejected")
	}
	// Unknown relationship kinds are rejected (not treated as unconstrained).
	if domain.EdgeAllowed("no_such_rel", "server", "server") {
		t.Fatal("unknown edge kind must be rejected")
	}
	// EdgeTargets: unconstrained kind → nil; constrained → explicit list.
	if got := domain.EdgeTargets(domain.RelDependsOn, "server"); got != nil {
		t.Fatalf("depends_on targets should be nil (unconstrained), got %v", got)
	}
	got := domain.EdgeTargets(domain.RelContains, "server")
	if len(got) == 0 {
		t.Fatal("server should have contains targets")
	}
}
