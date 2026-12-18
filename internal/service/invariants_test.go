package service_test

// Invariant regression tests. Each test pins a state invariant that was
// previously violable; see the inline comments for the invariant text.

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
)

// INVARIANT: an idempotency replay is detected by request *content*,
// not by request-object identity. Two HTTP requests carrying the same
// JSON body decode to distinct structs (distinct pointer addresses);
// the second must still replay the stored response.
func TestIdempotentReplayAcrossDecodedRequests(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()

	raw := `{"kind":"server","name":"web-01","tags":["a","b"],"properties":{"ip":"10.0.0.1"}}`
	var in1, in2 service.ResourceInput
	if err := json.Unmarshal([]byte(raw), &in1); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(raw), &in2); err != nil {
		t.Fatal(err)
	}

	status1, body1, err := svc.CreateResource(ctx, rwToken, "r1", in1, "key-decoded")
	if err != nil {
		t.Fatalf("first create: %v", err)
	}
	status2, body2, err := svc.CreateResource(ctx, rwToken, "r2", in2, "key-decoded")
	if err != nil {
		t.Fatalf("replay of identical body rejected — hash must not depend on object identity: %v", err)
	}
	if status1 != status2 || string(body1) != string(body2) {
		t.Fatal("replay returned a different response")
	}
	page, _ := svc.ListResources(ctx, rwToken, sqlite.ResourceFilter{})
	if len(page.Data) != 1 {
		t.Fatalf("replay created a duplicate: %d resources", len(page.Data))
	}
}

// INVARIANT: one idempotency key produces at most one mutation, even
// under concurrent submission.
func TestIdempotentConcurrentCreate(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()

	var wg sync.WaitGroup
	bodies := make([][]byte, 8)
	errs := make([]error, 8)
	for i := range bodies {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// Each goroutine decodes its own request body, like two
			// real HTTP requests would.
			var in service.ResourceInput
			_ = json.Unmarshal([]byte(`{"kind":"server","name":"web-01"}`), &in)
			_, body, err := svc.CreateResource(ctx, rwToken, "r", in, "key-race")
			bodies[i] = body
			errs[i] = err
		}(i)
	}
	wg.Wait()

	var first []byte
	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("request %d failed: %v", i, errs[i])
		}
		if first == nil {
			first = bodies[i]
		} else if string(bodies[i]) != string(first) {
			t.Fatal("concurrent replays returned divergent responses")
		}
	}
	page, _ := svc.ListResources(ctx, rwToken, sqlite.ResourceFilter{})
	if len(page.Data) != 1 {
		t.Fatalf("concurrent idempotent creates produced %d resources, want 1", len(page.Data))
	}
}

// INVARIANT: import honors Idempotency-Key — a replay returns the
// stored report and creates nothing new.
func TestImportIdempotency(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	doc := &service.GraphDocument{
		Version: 1,
		Resources: []domain.Resource{
			{ID: "r1", Kind: "server", Name: "s1"},
		},
	}
	rep1, err := svc.ImportGraph(ctx, admin, "r1", doc, false, "import-key")
	if err != nil {
		t.Fatal(err)
	}
	rep2, err := svc.ImportGraph(ctx, admin, "r2", doc, false, "import-key")
	if err != nil {
		t.Fatalf("import replay rejected: %v", err)
	}
	if rep2.ResourcesCreated != rep1.ResourcesCreated || rep2.EdgesCreated != rep1.EdgesCreated {
		t.Fatalf("replayed report diverges: %+v vs %+v", rep1, rep2)
	}
	page, _ := svc.ListResources(ctx, admin, sqlite.ResourceFilter{})
	if len(page.Data) != 1 {
		t.Fatalf("replayed import duplicated resources: %d", len(page.Data))
	}
}

// INVARIANT: contains is acyclic on every write path, including import.
func TestImportContainsCycleRejected(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	doc := &service.GraphDocument{
		Version: 1,
		Resources: []domain.Resource{
			{ID: "a", Kind: "server", Name: "a"},
			{ID: "b", Kind: "server", Name: "b"},
			{ID: "c", Kind: "server", Name: "c"},
		},
		Relationships: []domain.Relationship{
			{ID: "e1", SourceID: "a", TargetID: "b", Kind: domain.RelContains},
			{ID: "e2", SourceID: "b", TargetID: "c", Kind: domain.RelContains},
			{ID: "e3", SourceID: "c", TargetID: "a", Kind: domain.RelContains},
		},
	}
	if _, err := svc.ImportGraph(ctx, admin, "r", doc, false, ""); err == nil {
		t.Fatal("import accepted a containment cycle")
	}
	// Nothing may leak out of the failed import.
	page, _ := svc.ListResources(ctx, admin, sqlite.ResourceFilter{})
	if len(page.Data) != 0 {
		t.Fatalf("failed import left %d resources behind", len(page.Data))
	}
	rels, _ := svc.ListRelationships(ctx, admin, sqlite.RelationshipFilter{})
	if len(rels.Data) != 0 {
		t.Fatalf("failed import left %d edges behind", len(rels.Data))
	}
}

// INVARIANT: a cycle formed across the doc/DB boundary is rejected too —
// the check runs against stored edges plus the ones being inserted.
func TestImportContainsCycleAcrossBoundary(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	a := mustCreate(t, svc, admin, resInput("server", "a"))
	b := mustCreate(t, svc, admin, resInput("server", "b"))
	if _, err := svc.CreateRelationship(ctx, admin, "r", service.RelationshipInput{
		SourceID: strp(a.ID), TargetID: strp(b.ID), Kind: strp(domain.RelContains)}); err != nil {
		t.Fatal(err)
	}
	doc := &service.GraphDocument{
		Version:   1,
		Resources: []domain.Resource{{ID: a.ID, Kind: "server", Name: "a"}, {ID: b.ID, Kind: "server", Name: "b"}},
		Relationships: []domain.Relationship{
			{ID: "e-loop", SourceID: b.ID, TargetID: a.ID, Kind: domain.RelContains},
		},
	}
	if _, err := svc.ImportGraph(ctx, admin, "r", doc, true, ""); err == nil {
		t.Fatal("import created a containment cycle through pre-existing edges")
	}
}

// INVARIANT: every active edge satisfies the edge matrix against the
// endpoints' real stored kinds — not the document's claimed kinds.
func TestImportEdgeCheckedAgainstStoredKinds(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	// The DB already has a *database*; the document claims it is a
	// *server* and attaches a rule-violating edge.
	db := mustCreate(t, svc, admin, resInput("database", "pg"))
	app := mustCreate(t, svc, admin, resInput("application", "app"))
	doc := &service.GraphDocument{
		Version: 1,
		Resources: []domain.Resource{
			{ID: db.ID, Kind: "server", Name: "pg"}, // lies about kind
			{ID: app.ID, Kind: "application", Name: "app"},
		},
		Relationships: []domain.Relationship{
			// server→server contains is legal vs the doc's claim, but
			// the stored kind is database — contains on it is invalid.
			{ID: "e1", SourceID: db.ID, TargetID: app.ID, Kind: domain.RelContains},
		},
	}
	if _, err := svc.ImportGraph(ctx, admin, "r", doc, true, ""); err == nil {
		t.Fatal("import created an edge violating the matrix vs the stored kind")
	}
}

// INVARIANT: no self-edges on built-in kinds, including via import.
func TestImportSelfEdgeRejected(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	doc := &service.GraphDocument{
		Version:   1,
		Resources: []domain.Resource{{ID: "x", Kind: "server", Name: "x"}},
		Relationships: []domain.Relationship{
			{ID: "e1", SourceID: "x", TargetID: "x", Kind: domain.RelHosts},
		},
	}
	if _, err := svc.ImportGraph(ctx, admin, "r", doc, false, ""); err == nil {
		t.Fatal("import accepted a built-in self-edge")
	}
}

// INVARIANT: re-typing a resource must not strand incident edges —
// the update is rejected when the new kind violates the matrix.
func TestKindChangePreservesEdgeRules(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	h := mustCreate(t, svc, admin, resInput("server", "host"))
	app := mustCreate(t, svc, admin, resInput("application", "app"))
	if _, err := svc.CreateRelationship(ctx, admin, "r", service.RelationshipInput{
		SourceID: strp(h.ID), TargetID: strp(app.ID), Kind: strp(domain.RelHosts)}); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.GetResource(ctx, admin, h.ID)
	// Re-typing host to "provider" would leave provider —hosts→
	// application, which the matrix forbids.
	_, err := svc.UpdateResource(ctx, admin, "r", h.ID,
		service.ResourceInput{Kind: strp("provider")}, got.Version)
	var de *domain.Err
	if !errors.As(err, &de) || de.Code != "kind_change_breaks_edge" {
		t.Fatalf("want kind_change_breaks_edge, got %v", err)
	}
	// A kind change that keeps all edges legal is fine.
	if _, err := svc.UpdateResource(ctx, admin, "r", h.ID,
		service.ResourceInput{Kind: strp("cluster")}, got.Version); err != nil {
		t.Fatalf("legal kind change rejected: %v", err)
	}
}

// INVARIANT: at least one active admin always remains.
func TestLastAdminCannotBeDemoted(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	pair, err := svc.Setup(ctx, "test-secret", "admin", "long-enough-password", nil, "r1")
	if err != nil {
		t.Fatal(err)
	}
	viewerRole := domain.RoleViewer
	// Demote the only admin.
	self := domain.Actor{Type: "user", ID: pair.User.ID, Name: "admin", Role: domain.RoleAdmin}
	_, err = svc.UpdateUser(ctx, self, pair.User.ID, service.UserInput{Role: &viewerRole}, "r2")
	var de *domain.Err
	if !errors.As(err, &de) || de.Code != "last_admin" {
		t.Fatalf("want last_admin, got %v", err)
	}
}

// INVARIANT: when a second admin exists, exactly one of two concurrent
// demotions may commit — never both (would reach zero admins).
func TestConcurrentLastAdminRace(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	pair, err := svc.Setup(ctx, "test-secret", "admin", "long-enough-password", nil, "r1")
	if err != nil {
		t.Fatal(err)
	}
	adminActor := domain.Actor{Type: "user", ID: pair.User.ID, Name: "admin", Role: domain.RoleAdmin}
	u2, err := svc.CreateUser(ctx, adminActor, "admin2", "", "long-enough-password", domain.RoleAdmin, "r2")
	if err != nil {
		t.Fatal(err)
	}
	viewerRole := domain.RoleViewer

	var wg sync.WaitGroup
	errs := make([]error, 2)
	targets := []string{pair.User.ID, u2.ID}
	for i := range targets {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = svc.UpdateUser(ctx, adminActor, targets[i],
				service.UserInput{Role: &viewerRole}, "r")
		}(i)
	}
	wg.Wait()
	// At most one demotion may succeed; the survivor keeps the system
	// administerable.
	succeeded := 0
	for _, e := range errs {
		if e == nil {
			succeeded++
		}
	}
	if succeeded != 1 {
		t.Fatalf("want exactly 1 successful demotion, got %d (errs %v)", succeeded, errs)
	}
}

// INVARIANT: the last-admin guard counts *active* admins. Editing an
// already-inactive admin can never reduce that count, so it must not
// trip the guard even when only one active admin remains.
func TestInactiveAdminEditDoesNotTripLastAdmin(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	pair, err := svc.Setup(ctx, "test-secret", "admin", "long-enough-password", nil, "r1")
	if err != nil {
		t.Fatal(err)
	}
	adminActor := domain.Actor{Type: "user", ID: pair.User.ID, Name: "admin", Role: domain.RoleAdmin}
	u2, err := svc.CreateUser(ctx, adminActor, "admin2", "", "long-enough-password", domain.RoleAdmin, "r2")
	if err != nil {
		t.Fatal(err)
	}
	inactive := false
	if _, err := svc.UpdateUser(ctx, adminActor, u2.ID,
		service.UserInput{Active: &inactive}, "r3"); err != nil {
		t.Fatal(err)
	}
	// One active admin remains; demoting the inactive one must succeed.
	viewerRole := domain.RoleViewer
	if _, err := svc.UpdateUser(ctx, adminActor, u2.ID,
		service.UserInput{Role: &viewerRole}, "r4"); err != nil {
		t.Fatalf("editing an inactive admin tripped last_admin: %v", err)
	}
}

// INVARIANT: deactivating a user revokes their sessions atomically with
// the update — a session resolved after the commit must be dead.
func TestDeactivateRevokesSessionsAtomically(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	pair, err := svc.Setup(ctx, "test-secret", "admin", "long-enough-password", nil, "r1")
	if err != nil {
		t.Fatal(err)
	}
	adminActor := domain.Actor{Type: "user", ID: pair.User.ID, Name: "admin", Role: domain.RoleAdmin}
	u2, err := svc.CreateUser(ctx, adminActor, "bob", "", "long-enough-password", domain.RoleEditor, "r2")
	if err != nil {
		t.Fatal(err)
	}
	pair2, err := svc.Login(ctx, "bob", "long-enough-password")
	if err != nil {
		t.Fatal(err)
	}
	inactive := false
	if _, err := svc.UpdateUser(ctx, adminActor, u2.ID, service.UserInput{Active: &inactive}, "r3"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ResolveSession(ctx, pair2.SessionToken); err == nil {
		t.Fatal("session survived user deactivation")
	}
}
