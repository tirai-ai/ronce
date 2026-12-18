package domain_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/tirai/ronce/internal/domain"
)

func TestActorAuthorizationMatrix(t *testing.T) {
	cases := []struct {
		name                        string
		actor                       domain.Actor
		read, mutate, retire, audit bool
	}{
		{"system", domain.Actor{Type: "system"}, true, true, true, true},
		{"admin", domain.Actor{Type: "user", Role: domain.RoleAdmin}, true, true, true, true},
		{"editor", domain.Actor{Type: "user", Role: domain.RoleEditor}, true, true, true, false},
		{"viewer", domain.Actor{Type: "user", Role: domain.RoleViewer}, true, false, false, false},
		{"token read", domain.Actor{Type: "token", Scopes: []string{domain.ScopeRead}}, true, false, false, false},
		{"token write", domain.Actor{Type: "token", Scopes: []string{domain.ScopeRead, domain.ScopeWrite}}, true, true, false, false},
		{"token full", domain.Actor{Type: "token", Scopes: []string{domain.ScopeRead, domain.ScopeWrite, domain.ScopeRetire, domain.ScopeAudit}}, true, true, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.actor.HasScope(domain.ScopeRead); got != tc.read {
				t.Errorf("HasScope(read) = %v, want %v", got, tc.read)
			}
			if got := tc.actor.CanMutate(); got != tc.mutate {
				t.Errorf("CanMutate() = %v, want %v", got, tc.mutate)
			}
			if got := tc.actor.CanRetire(); got != tc.retire {
				t.Errorf("CanRetire() = %v, want %v", got, tc.retire)
			}
			if got := tc.actor.CanAudit(); got != tc.audit {
				t.Errorf("CanAudit() = %v, want %v", got, tc.audit)
			}
		})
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
