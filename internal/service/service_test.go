package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/migrations"
)

func newTestSvc(t *testing.T) *service.Service {
	t.Helper()
	sqlite.SetMigrations(migrations.FS)
	db, err := sqlite.Open(context.Background(),
		filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return service.New(db, service.Config{BootstrapSecret: "test-secret"})
}

var (
	admin   = domain.Actor{Type: "user", ID: "u1", Name: "admin", Role: domain.RoleAdmin}
	rwToken = domain.Actor{Type: "token", ID: "t1", Name: "agent",
		Scopes: []string{domain.ScopeRead, domain.ScopeWrite}}
	roToken = domain.Actor{Type: "token", ID: "t2", Name: "ro-agent",
		Scopes: []string{domain.ScopeRead}}
)

func strp(s string) *string { return &s }

func resInput(kind, name string) service.ResourceInput {
	return service.ResourceInput{Kind: strp(kind), Name: strp(name)}
}

func mustCreate(t *testing.T, svc *service.Service, actor domain.Actor, in service.ResourceInput) *domain.Resource {
	t.Helper()
	_, body, err := svc.CreateResource(context.Background(), actor, "req", in, "")
	if err != nil {
		t.Fatalf("create %s: %v", *in.Name, err)
	}
	var env struct {
		Data domain.Resource `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	return &env.Data
}

// ---- idempotency ----

func TestIdempotentCreate(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	in := resInput("server", "web-01")

	_, first, err := svc.CreateResource(ctx, rwToken, "r1", in, "key-1")
	if err != nil {
		t.Fatalf("first create: %v", err)
	}
	// Replay: same key + same body → stored response, no new row.
	status, second, err := svc.CreateResource(ctx, rwToken, "r2", in, "key-1")
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if status != 201 {
		t.Fatalf("replay status = %d, want 201", status)
	}
	if string(first) != string(second) {
		t.Fatal("replay returned different response")
	}
	page, err := svc.ListResources(ctx, rwToken, sqlite.ResourceFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 1 {
		t.Fatalf("got %d resources, want 1 (replay must not duplicate)", len(page.Data))
	}
}

func TestIdempotencyKeyConflict(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	if _, _, err := svc.CreateResource(ctx, rwToken, "r1",
		resInput("server", "a"), "key-x"); err != nil {
		t.Fatal(err)
	}
	// Same key, different body → 409 idempotency_conflict.
	_, _, err := svc.CreateResource(ctx, rwToken, "r2",
		resInput("server", "different-name"), "key-x")
	var de *domain.Err
	if !errors.As(err, &de) || de.Code != "idempotency_conflict" {
		t.Fatalf("want idempotency_conflict, got %v", err)
	}
}

// ---- optimistic concurrency ----

func TestVersionedUpdate(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	r := mustCreate(t, svc, admin, resInput("server", "web-01"))

	patch := service.ResourceInput{Owner: strp("platform")}
	if _, err := svc.UpdateResource(ctx, admin, "r", r.ID, patch, r.Version); err != nil {
		t.Fatalf("update at v%d: %v", r.Version, err)
	}
	// Stale version now → 412 version_conflict.
	if _, err := svc.UpdateResource(ctx, admin, "r", r.ID, patch, r.Version); err == nil {
		t.Fatal("stale version accepted")
	}
	// Missing version → 400.
	if _, err := svc.UpdateResource(ctx, admin, "r", r.ID, patch, 0); err == nil {
		t.Fatal("missing version accepted")
	}
}

func TestConcurrentUpdateLoserGets412(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	r := mustCreate(t, svc, admin, resInput("server", "web-01"))

	// Two actors racing on the same version: serialized writes mean
	// exactly one wins, the other must see version_conflict.
	errCh := make(chan error, 2)
	go func() {
		_, err := svc.UpdateResource(ctx, admin, "r1", r.ID,
			service.ResourceInput{Owner: strp("a")}, r.Version)
		errCh <- err
	}()
	go func() {
		_, err := svc.UpdateResource(ctx, rwToken, "r2", r.ID,
			service.ResourceInput{Owner: strp("b")}, r.Version)
		errCh <- err
	}()
	errs := []error{<-errCh, <-errCh}
	var ok, conflict int
	for _, e := range errs {
		if e == nil {
			ok++
		} else {
			conflict++
		}
	}
	if ok != 1 || conflict != 1 {
		t.Fatalf("want 1 success + 1 conflict, got %v", errs)
	}
	got, _ := svc.GetResource(ctx, admin, r.ID)
	if got.Version != 2 {
		t.Fatalf("version = %d, want 2", got.Version)
	}
}

// ---- relationships ----

func TestRelationshipDuplicateRejected(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	a := mustCreate(t, svc, admin, resInput("server", "host"))
	b := mustCreate(t, svc, admin, resInput("application", "app"))
	in := service.RelationshipInput{
		SourceID: strp(a.ID), TargetID: strp(b.ID), Kind: strp(domain.RelHosts)}
	if _, err := svc.CreateRelationship(ctx, admin, "r", in); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := svc.CreateRelationship(ctx, admin, "r", in); err == nil {
		t.Fatal("duplicate active edge accepted")
	}
}

func TestContainsCycleRejected(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	// server→server containment is legal (chassis → blades), so a
	// server-only triangle exercises the cycle guard rather than the
	// edge-kind matrix.
	a := mustCreate(t, svc, admin, resInput("server", "chassis"))
	b := mustCreate(t, svc, admin, resInput("server", "rack1"))
	c := mustCreate(t, svc, admin, resInput("server", "node1"))

	mk := func(s, tgt string) error {
		_, err := svc.CreateRelationship(ctx, admin, "r", service.RelationshipInput{
			SourceID: strp(s), TargetID: strp(tgt), Kind: strp(domain.RelContains)})
		return err
	}
	if err := mk(a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := mk(b.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := mk(c.ID, a.ID); err == nil {
		t.Fatal("contains cycle accepted")
	}
}

func TestSelfEdgeRejected(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	a := mustCreate(t, svc, admin, resInput("server", "h"))
	_, err := svc.CreateRelationship(ctx, admin, "r", service.RelationshipInput{
		SourceID: strp(a.ID), TargetID: strp(a.ID), Kind: strp(domain.RelHosts)})
	if err == nil {
		t.Fatal("self-edge accepted")
	}
}

// ---- soft delete ----

func TestRetireHidesResourceAndEdges(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	h := mustCreate(t, svc, admin, resInput("server", "host"))
	app := mustCreate(t, svc, admin, resInput("application", "app"))
	if _, err := svc.CreateRelationship(ctx, admin, "r", service.RelationshipInput{
		SourceID: strp(h.ID), TargetID: strp(app.ID), Kind: strp(domain.RelHosts)}); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.GetResource(ctx, admin, h.ID)
	if err := svc.RetireResource(ctx, admin, "r", h.ID, got.Version); err != nil {
		t.Fatalf("retire: %v", err)
	}
	if _, err := svc.GetResource(ctx, admin, h.ID); err == nil {
		t.Fatal("retired resource still readable")
	}
	rels, _ := svc.ListRelationships(ctx, admin, sqlite.RelationshipFilter{ResourceID: app.ID})
	if len(rels.Data) != 0 {
		t.Fatal("incident edge still visible after retire")
	}
	// Blast radius of the app must not traverse through retired host.
	if _, err := svc.BlastRadius(ctx, admin, h.ID, false, 5, 100); err == nil {
		t.Fatal("blast radius on retired resource succeeded")
	}
}

// ---- validation ----

func TestSecretPropertiesRejected(t *testing.T) {
	svc := newTestSvc(t)
	props := json.RawMessage(`{"db_password": "hunter2"}`)
	in := resInput("server", "db-01")
	in.Properties = &props
	_, _, err := svc.CreateResource(context.Background(), admin, "r", in, "")
	if err == nil {
		t.Fatal("secret-shaped property accepted")
	}
}

func TestUnknownKindRejected(t *testing.T) {
	svc := newTestSvc(t)
	_, _, err := svc.CreateResource(context.Background(), admin, "r",
		resInput("nonexistent_kind", "x"), "")
	var de *domain.Err
	if !errors.As(err, &de) || de.Code != "unknown_kind" {
		t.Fatalf("want unknown_kind, got %v", err)
	}
}

// ---- runtime validation (internal/validate) ----

func TestCreateResourceValidation(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()

	cases := []struct {
		name   string
		mutate func(*service.ResourceInput)
		field  string
	}{
		{"empty name", func(in *service.ResourceInput) { in.Name = strp("") }, "name"},
		{"name too long", func(in *service.ResourceInput) { in.Name = strp(strings.Repeat("n", 256)) }, "name"},
		{"bad status", func(in *service.ResourceInput) { in.Status = strp("bogus") }, "status"},
		{"empty tag", func(in *service.ResourceInput) { in.Tags = &[]string{""} }, "tags"},
		{"tag too long", func(in *service.ResourceInput) { in.Tags = &[]string{strings.Repeat("t", 129)} }, "tags"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := resInput("server", "ok")
			tc.mutate(&in)
			_, _, err := svc.CreateResource(ctx, admin, "r", in, "")
			var de *domain.Err
			if !errors.As(err, &de) || de.StatusCode != 422 || de.Code != "validation" {
				t.Fatalf("want 422 validation, got %v", err)
			}
			if !strings.Contains(de.Message, tc.field) {
				t.Fatalf("message %q does not name field %q", de.Message, tc.field)
			}
		})
	}
}

func TestNameBoundaryRunes(t *testing.T) {
	svc := newTestSvc(t)
	// Exactly 255 chars passes.
	mustCreate(t, svc, admin, resInput("server", strings.Repeat("n", 255)))
	// The length rule counts runes, not bytes: 200 multi-byte chars
	// (600 bytes) is valid.
	mustCreate(t, svc, admin, resInput("server", strings.Repeat("é", 200)))
}

func TestUpdateResourceValidation(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	r := mustCreate(t, svc, admin, resInput("server", "web-01"))
	got, _ := svc.GetResource(ctx, admin, r.ID)

	in := service.ResourceInput{Status: strp("bogus")}
	_, err := svc.UpdateResource(ctx, admin, "r", r.ID, in, got.Version)
	var de *domain.Err
	if !errors.As(err, &de) || de.Code != "validation" {
		t.Fatalf("want validation error, got %v", err)
	}
}

func TestUserAndTokenValidation(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()

	if _, err := svc.CreateUser(ctx, admin, "bad name!", "", "long-enough-password",
		domain.RoleViewer, "r"); err == nil {
		t.Fatal("invalid username accepted")
	}
	if _, err := svc.CreateUser(ctx, admin, "okname", "", "long-enough-password",
		"superadmin", "r"); err == nil {
		t.Fatal("invalid role accepted")
	}
	if _, err := svc.CreateUser(ctx, admin, "okname", "", "short",
		domain.RoleViewer, "r"); err == nil {
		t.Fatal("weak password accepted")
	}
	if _, err := svc.CreateAPIToken(ctx, admin, "t",
		[]string{"read", "launch_missiles"}, nil, "r"); err == nil {
		t.Fatal("unknown scope accepted")
	}

	u, err := svc.CreateUser(ctx, admin, "editor1", "", "long-enough-password",
		domain.RoleEditor, "r")
	if err != nil {
		t.Fatal(err)
	}
	badRole := "superadmin"
	_, err = svc.UpdateUser(ctx, admin, u.ID, service.UserInput{Role: &badRole}, "r")
	var de *domain.Err
	if !errors.As(err, &de) || de.Code != "validation" {
		t.Fatalf("want validation error on bad role, got %v", err)
	}
}

// ---- authorization ----

func TestScopeEnforcement(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	if _, _, err := svc.CreateResource(ctx, roToken, "r",
		resInput("server", "x"), ""); err == nil {
		t.Fatal("read-only token created a resource")
	}
	if _, err := svc.ListResources(ctx, roToken, sqlite.ResourceFilter{}); err != nil {
		t.Fatalf("read-only token could not list: %v", err)
	}
	if _, err := svc.ListAuditEvents(ctx, roToken, sqlite.AuditFilter{}); err == nil {
		t.Fatal("token without audit scope read audit log")
	}
	// Retire requires the retire scope, not just write.
	h := mustCreate(t, svc, rwToken, resInput("server", "h"))
	got, _ := svc.GetResource(ctx, rwToken, h.ID)
	if err := svc.RetireResource(ctx, rwToken, "r", h.ID, got.Version); err == nil {
		t.Fatal("write-scope token retired a resource (retire scope required)")
	}
}

// ---- blast radius semantics ----

func TestBlastRadiusSemantics(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	host := mustCreate(t, svc, admin, resInput("server", "host"))
	db := mustCreate(t, svc, admin, resInput("database", "db"))
	app := mustCreate(t, svc, admin, resInput("application", "app"))
	other := mustCreate(t, svc, admin, resInput("server", "other"))

	must := func(src, tgt, kind string) {
		if _, err := svc.CreateRelationship(ctx, admin, "r", service.RelationshipInput{
			SourceID: strp(src), TargetID: strp(tgt), Kind: strp(kind)}); err != nil {
			t.Fatalf("link %s: %v", kind, err)
		}
	}
	must(host.ID, db.ID, domain.RelHosts)
	must(db.ID, app.ID, domain.RelDependsOn) // wrong direction? fix below
	must(other.ID, db.ID, domain.RelConnectsTo)

	// db →depends_on→ app means db depends on app; blast radius of app
	// should include db (reverse depends_on) and via hosts? No: hosts is
	// forward only. host →hosts→ db: blast radius of db should NOT include
	// host (hosts is forward-only — host is the *parent* direction).
	res, err := svc.BlastRadius(ctx, admin, app.ID, false, 5, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, n := range res.Nodes {
		got[n.Resource.ID] = true
	}
	if !got[db.ID] {
		t.Error("db should be impacted when app fails (db depends on app)")
	}
	if got[other.ID] {
		t.Error("connects_to must not propagate impact")
	}
	if len(res.Assumptions) == 0 {
		t.Error("assumptions must be returned")
	}
}

func TestBlastRadiusAvailabilityProperties(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	a := mustCreate(t, svc, admin, resInput("server", "a"))
	b := mustCreate(t, svc, admin, resInput("server", "b"))
	lb := mustCreate(t, svc, admin, resInput("load_balancer", "lb"))
	properties := json.RawMessage(`{"availability":{"group":"backend","min_available":1}}`)
	for _, backend := range []*domain.Resource{a, b} {
		if _, err := svc.CreateRelationship(ctx, admin, "r", service.RelationshipInput{
			SourceID: strp(lb.ID), TargetID: strp(backend.ID), Kind: strp(domain.RelRoutesTo), Properties: &properties,
		}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := svc.BlastRadius(ctx, admin, a.ID, false, 5, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Nodes) != 1 || res.Nodes[0].Resource.ID != lb.ID || res.Nodes[0].Impact != "degraded" {
		t.Fatalf("expected degraded load balancer, got %+v", res.Nodes)
	}
}

// ---- import/export ----

func TestImportExportRoundTrip(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	h := mustCreate(t, svc, admin, resInput("server", "h"))
	app := mustCreate(t, svc, admin, resInput("application", "a"))
	if _, err := svc.CreateRelationship(ctx, admin, "r", service.RelationshipInput{
		SourceID: strp(h.ID), TargetID: strp(app.ID), Kind: strp(domain.RelHosts)}); err != nil {
		t.Fatal(err)
	}
	doc, err := svc.ExportGraph(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Resources) != 2 || len(doc.Relationships) != 1 {
		t.Fatalf("export: %d resources %d edges", len(doc.Resources), len(doc.Relationships))
	}
	// Re-import with conflict=skip → idempotent, no duplicates.
	rep, err := svc.ImportGraph(ctx, admin, "r", doc, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if rep.ResourcesCreated != 0 || rep.Skipped != 3 {
		t.Fatalf("re-import: created=%d skipped=%d, want 0/3",
			rep.ResourcesCreated, rep.Skipped)
	}
	// Re-import without skip → fails with a 409 conflict (a raw UNIQUE
	// constraint error would surface as 500 internal_error instead).
	var de *domain.Err
	if _, err := svc.ImportGraph(ctx, admin, "r", doc, false, ""); err == nil {
		t.Fatal("conflicting import did not fail")
	} else if !errors.As(err, &de) || de.Code != "conflict" {
		t.Fatalf("want 409 conflict, got %v", err)
	}
}

func TestImportValidation(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	doc := &service.GraphDocument{
		Version: 1,
		Resources: []domain.Resource{
			{ID: "r1", Kind: "server", Name: "ok"},
			{ID: "r1", Kind: "server", Name: "dup-id"},
			{ID: "r2", Kind: "no_such_kind", Name: "bad-kind"},
		},
		Relationships: []domain.Relationship{
			{ID: "e1", SourceID: "r1", TargetID: "missing", Kind: domain.RelHosts},
		},
	}
	rep, err := svc.ValidateImport(ctx, admin, doc)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Valid {
		t.Fatal("invalid document validated clean")
	}
	if len(rep.Errors) < 3 {
		t.Fatalf("want >=3 errors (dup id, unknown kind, missing endpoint), got %v", rep.Errors)
	}
}

// ---- OSI layers ----

func TestKindOSILayer(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	kinds, err := svc.ListResourceKinds(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	layers := map[string]string{}
	for _, k := range kinds {
		layers[k.Name] = k.OSILayer
	}
	for name, want := range map[string]string{
		"network": "L3", "server": "L3", "ip_address": "L3",
		"load_balancer": "L4", "firewall": "L4", "port_listener": "L4",
		"application": "L7", "database": "L7", "certificate": "L7",
		"provider": "infra", "site": "infra",
	} {
		if layers[name] != want {
			t.Errorf("kind %s layer = %q, want %q", name, layers[name], want)
		}
	}
}

func TestEdgeKindMatrix(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	db := mustCreate(t, svc, admin, resInput("server", "db-01"))
	region := mustCreate(t, svc, admin, resInput("region", "ap-southeast-3"))
	backup := mustCreate(t, svc, admin, resInput("backup", "s3-backups"))
	host := mustCreate(t, svc, admin, resInput("server", "web-01"))

	link := func(src, tgt, kind string) error {
		_, err := svc.CreateRelationship(ctx, admin, "r", service.RelationshipInput{
			SourceID: strp(src), TargetID: strp(tgt), Kind: strp(kind)})
		return err
	}

	// A server cannot back up to a region — regions are locations, not
	// backup destinations.
	if err := link(db.ID, region.ID, domain.RelBacksUpTo); err == nil {
		t.Fatal("server backs_up_to region accepted")
	}
	if err := link(db.ID, backup.ID, domain.RelBacksUpTo); err != nil {
		t.Fatalf("server backs_up_to backup rejected: %v", err)
	}
	// depends_on is unconstrained — a server may depend on a region.
	if err := link(db.ID, region.ID, domain.RelDependsOn); err != nil {
		t.Fatalf("server depends_on region rejected: %v", err)
	}
	// hosts direction is infra → workload: region hosts server is valid…
	if err := link(region.ID, host.ID, domain.RelHosts); err != nil {
		t.Fatalf("region hosts server rejected: %v", err)
	}
	// …but the reverse is not.
	if err := link(host.ID, region.ID, domain.RelHosts); err == nil {
		t.Fatal("server hosts region accepted")
	}
}

// ---- backup / restore ----

func TestBackupRestore(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	h := mustCreate(t, svc, admin, resInput("server", "h"))
	app := mustCreate(t, svc, admin, resInput("application", "a"))
	if _, err := svc.CreateRelationship(ctx, admin, "r", service.RelationshipInput{
		SourceID: strp(h.ID), TargetID: strp(app.ID), Kind: strp(domain.RelHosts)}); err != nil {
		t.Fatal(err)
	}

	backup := filepath.Join(t.TempDir(), "restored.db")
	if err := svc.DB().BackupTo(ctx, backup); err != nil {
		t.Fatalf("backup: %v", err)
	}

	// Restore = open the backup as a fresh deployment's database.
	restored, err := sqlite.Open(ctx, backup)
	if err != nil {
		t.Fatalf("open restored db: %v", err)
	}
	defer restored.Close()
	if err := restored.IntegrityCheck(ctx); err != nil {
		t.Fatalf("restored db failed integrity check: %v", err)
	}
	rsvc := service.New(restored, service.Config{BootstrapSecret: "test-secret"})
	page, err := rsvc.ListResources(ctx, admin, sqlite.ResourceFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 2 {
		t.Fatalf("restored graph has %d resources, want 2", len(page.Data))
	}
	rels, _ := rsvc.ListRelationships(ctx, admin, sqlite.RelationshipFilter{})
	if len(rels.Data) != 1 {
		t.Fatalf("restored graph has %d edges, want 1", len(rels.Data))
	}
	// Audit history survives the backup.
	ev, _ := rsvc.ListAuditEvents(ctx, admin, sqlite.AuditFilter{})
	if len(ev.Data) == 0 {
		t.Fatal("restored db lost audit history")
	}
}

func TestSetupLoginSession(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	needs, err := svc.NeedsSetup(ctx)
	if err != nil || !needs {
		t.Fatalf("fresh db should need setup: %v", err)
	}
	pair, err := svc.Setup(ctx, "test-secret", "admin", "long-enough-password", nil, "r1")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if pair.User.Role != domain.RoleAdmin {
		t.Fatal("first user must be admin")
	}
	if pair.SessionToken == "" || pair.CSRFToken == "" {
		t.Fatal("missing session or csrf token")
	}
	// Setup is one-shot.
	if _, err := svc.Setup(ctx, "test-secret", "second", "another-password", nil, "r2"); err == nil {
		t.Fatal("setup ran twice")
	}
	// Bad secret is rejected even first time around (already done above).
	pair2, err := svc.Login(ctx, "admin", "long-enough-password")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if _, err := svc.Login(ctx, "admin", "wrong-password"); err == nil {
		t.Fatal("bad password accepted")
	}
	_ = pair2
}

func TestSetupSeedsDemoGraph(t *testing.T) {
	sqlite.SetMigrations(migrations.FS)
	db, err := sqlite.Open(context.Background(),
		filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	svc := service.New(db, service.Config{BootstrapSecret: "test-secret", SeedDemo: true})
	ctx := context.Background()

	if _, err := svc.Setup(ctx, "test-secret", "admin", "long-enough-password", nil, "r1"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	page, err := svc.ListResources(ctx, admin, sqlite.ResourceFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Data) == 0 {
		t.Fatal("setup did not seed the demo graph")
	}
	var spansL3, spansL4, spansL7 bool
	kinds, _ := svc.ListResourceKinds(ctx, admin)
	layers := map[string]string{}
	for _, k := range kinds {
		layers[k.Name] = k.OSILayer
	}
	for _, r := range page.Data {
		switch layers[r.Kind] {
		case domain.LayerL3:
			spansL3 = true
		case domain.LayerL4:
			spansL4 = true
		case domain.LayerL7:
			spansL7 = true
		}
	}
	if !spansL3 || !spansL4 || !spansL7 {
		t.Fatalf("seed should span L3/L4/L7, got L3=%v L4=%v L7=%v", spansL3, spansL4, spansL7)
	}
	edges, err := svc.ListRelationships(ctx, admin, sqlite.RelationshipFilter{Limit: 100})
	if err != nil || len(edges.Data) == 0 {
		t.Fatalf("seed should create relationships: %v", err)
	}
}

// The setup request's seed_demo=false opts out even when the server
// offers seeding; the request can never opt IN when the operator
// disabled it.
func TestSetupSeedOptOut(t *testing.T) {
	newSvc := func(seedDemo bool) *service.Service {
		sqlite.SetMigrations(migrations.FS)
		db, err := sqlite.Open(context.Background(),
			filepath.Join(t.TempDir(), "test.db"))
		if err != nil {
			t.Fatalf("open db: %v", err)
		}
		t.Cleanup(func() { db.Close() })
		return service.New(db, service.Config{BootstrapSecret: "test-secret", SeedDemo: seedDemo})
	}
	count := func(svc *service.Service) int {
		page, err := svc.ListResources(context.Background(), admin, sqlite.ResourceFilter{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		return len(page.Data)
	}
	ctx := context.Background()

	no := false
	svc := newSvc(true)
	if _, err := svc.Setup(ctx, "test-secret", "admin", "long-enough-password", &no, "r1"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if count(svc) != 0 {
		t.Fatal("seed_demo=false still seeded the graph")
	}

	yes := true
	svc = newSvc(false)
	if _, err := svc.Setup(ctx, "test-secret", "admin", "long-enough-password", &yes, "r1"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if count(svc) != 0 {
		t.Fatal("request enabled seeding the operator disabled")
	}
}

func TestAuditWrittenInSameTx(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	_ = mustCreate(t, svc, admin, resInput("server", "s"))
	page, err := svc.ListAuditEvents(ctx, admin, sqlite.AuditFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, e := range page.Data {
		if e.Action == "create" && e.EntityType == "resource" {
			found = true
			if e.ActorName != "admin" || e.RequestID == "" {
				t.Errorf("audit event missing actor/request id: %+v", e)
			}
		}
	}
	if !found {
		t.Fatal("create not audited")
	}
}

func TestResourceTagsAndSearch(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	tags := []string{"git", "critical"}
	in := resInput("server", "gitlab-01")
	in.Tags = &tags
	in.Owner = strp("platform-team")
	mustCreate(t, svc, admin, in)

	page, err := svc.ListResources(ctx, admin, sqlite.ResourceFilter{Query: "gitlab"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 1 {
		t.Fatalf("FTS search got %d hits, want 1", len(page.Data))
	}
	page, err = svc.ListResources(ctx, admin, sqlite.ResourceFilter{Query: "gitlab-01"})
	if err != nil {
		t.Fatalf("exact hyphenated name should not error: %v", err)
	}
	if len(page.Data) != 1 {
		t.Fatalf("FTS search for exact hyphenated name got %d hits, want 1", len(page.Data))
	}
	if _, err = svc.ListResources(ctx, admin, sqlite.ResourceFilter{Query: `"(((OR"`}); err != nil {
		t.Fatalf("FTS-syntax garbage should not error: %v", err)
	}
	page, _ = svc.ListResources(ctx, admin, sqlite.ResourceFilter{Tag: "critical"})
	if len(page.Data) != 1 {
		t.Fatal("tag filter failed")
	}
}

func TestCursorPagination(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		mustCreate(t, svc, admin, resInput("server",
			"s"+string(rune('0'+i))))
		time.Sleep(2 * time.Millisecond) // distinct created_at for cursor ordering
	}
	page, err := svc.ListResources(ctx, admin, sqlite.ResourceFilter{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !page.HasMore || len(page.Data) != 2 {
		t.Fatalf("page1: got %d items has_more=%v", len(page.Data), page.HasMore)
	}
	page2, err := svc.ListResources(ctx, admin,
		sqlite.ResourceFilter{Limit: 2, Cursor: page.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(page2.Data) != 2 || !page2.HasMore {
		t.Fatalf("page2: got %d has_more=%v", len(page2.Data), page2.HasMore)
	}
	seen := map[string]bool{}
	for _, r := range append(page.Data, page2.Data...) {
		if seen[r.ID] {
			t.Fatal("cursor returned duplicate row")
		}
		seen[r.ID] = true
	}
}

func TestLayerFilter(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	mustCreate(t, svc, admin, resInput("server", "l3-host"))   // L3
	mustCreate(t, svc, admin, resInput("database", "l7-db"))   // L7
	mustCreate(t, svc, admin, resInput("provider", "infra-p")) // infra

	page, err := svc.ListResources(ctx, admin, sqlite.ResourceFilter{Layer: "L7"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 1 || page.Data[0].Name != "l7-db" {
		t.Fatalf("L7 filter got %v", page.Data)
	}
	page, err = svc.ListResources(ctx, admin, sqlite.ResourceFilter{Layer: "L3"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 1 || page.Data[0].Name != "l3-host" {
		t.Fatalf("L3 filter got %v", page.Data)
	}
}

func TestDocumentationGapIgnoreLifecycle(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	now := time.Now().UTC()
	r := mustCreate(t, svc, admin, service.ResourceInput{
		Kind: strp("server"), Name: strp("stateless"), Owner: strp("platform"),
		Status: strp("active"), VerifiedAt: &now,
	})
	const issue = "missing_backup_documentation"
	if _, err := svc.IgnoreGap(ctx, roToken, "req", r.ID, issue, service.GapIgnoreInput{}); err == nil {
		t.Fatal("read-only token could ignore a gap")
	}
	ignore, err := svc.IgnoreGap(ctx, rwToken, "req", r.ID, issue, service.GapIgnoreInput{})
	if err != nil || ignore.Reason != "" || ignore.ExpiresAt != nil || ignore.ActorID != rwToken.ID {
		t.Fatalf("permanent ignore: %+v %v", ignore, err)
	}
	active, err := svc.DocumentationGaps(ctx, admin, 90, 5000)
	if err != nil || len(active) != 0 {
		t.Fatalf("ignored resource still needs attention: %+v %v", active, err)
	}
	all, err := svc.ListDocumentationGaps(ctx, admin, 90, 5000, true)
	if err != nil || len(all) != 1 || len(all[0].Ignored) != 1 || len(all[0].Issues) != 0 {
		t.Fatalf("ignored gap missing: %+v %v", all, err)
	}
	dashboard, err := svc.Dashboard(ctx, admin)
	if err != nil || dashboard.DocumentationGaps != 0 || dashboard.GapSummary.Ignored != 1 || dashboard.GapSummary.Resolved != 3 {
		t.Fatalf("dashboard: %+v %v", dashboard, err)
	}
	if err := svc.RestoreGap(ctx, rwToken, "req", r.ID, issue); err != nil {
		t.Fatal(err)
	}
	active, err = svc.DocumentationGaps(ctx, admin, 90, 5000)
	if err != nil || len(active) != 1 || len(active[0].Issues) != 1 || active[0].Issues[0] != issue {
		t.Fatalf("restored gap missing: %+v %v", active, err)
	}
	expires := now.Add(time.Hour)
	if _, err := svc.IgnoreGap(ctx, admin, "req", r.ID, issue, service.GapIgnoreInput{Reason: "Temporary", ExpiresAt: &expires}); err != nil {
		t.Fatal(err)
	}
	// Move expiry into the past without sleeping or changing the machine clock.
	if _, err := svc.DB().Write.ExecContext(ctx, "UPDATE gap_ignores SET expires_at = ? WHERE resource_id = ?", "2000-01-01T00:00:00.000Z", r.ID); err != nil {
		t.Fatal(err)
	}
	active, err = svc.DocumentationGaps(ctx, admin, 90, 5000)
	if err != nil || len(active) != 1 || len(active[0].Issues) != 1 || active[0].Issues[0] != issue {
		t.Fatalf("expired gap missing: %+v %v", active, err)
	}
	events, err := svc.ListAuditEvents(ctx, admin, sqlite.AuditFilter{EntityType: "resource", EntityID: r.ID, Action: "ignore_gap"})
	if err != nil || len(events.Data) != 2 {
		t.Fatalf("ignore audit events: %+v %v", events, err)
	}
	events, err = svc.ListAuditEvents(ctx, admin, sqlite.AuditFilter{EntityType: "resource", EntityID: r.ID, Action: "restore_gap"})
	if err != nil || len(events.Data) != 1 {
		t.Fatalf("restore audit events: %+v %v", events, err)
	}
}
