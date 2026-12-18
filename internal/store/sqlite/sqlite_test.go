package sqlite_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tirai/ronce/internal/auth"
	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/migrations"
)

func openDB(t *testing.T) *sqlite.DB {
	t.Helper()
	sqlite.SetMigrations(migrations.FS)
	db, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func insertResource(t *testing.T, db *sqlite.DB, p sqlite.CreateResourceParams) *domain.Resource {
	t.Helper()
	var r *domain.Resource
	err := db.InWriteTx(context.Background(), func(tx *sql.Tx) error {
		var err error
		r, err = sqlite.CreateResource(context.Background(), tx, p)
		return err
	})
	if err != nil {
		t.Fatalf("insert %s: %v", p.ID, err)
	}
	return r
}

func TestInMemorySharedPools(t *testing.T) {
	// A :memory: database must be one store: the read pool has to see
	// everything the write pool commits. A plain per-connection
	// :memory: DSN would fork the schema.
	sqlite.SetMigrations(migrations.FS)
	db, err := sqlite.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open :memory:: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	insertResource(t, db, sqlite.CreateResourceParams{
		ID: "m1", Kind: "server", Name: "mem", Source: domain.SourceManual})
	r, err := db.GetResource(context.Background(), "m1")
	if err != nil {
		t.Fatalf("read pool cannot see write pool commit: %v", err)
	}
	if r.Name != "mem" {
		t.Fatalf("got %q", r.Name)
	}
}

func TestMigrationAndIntegrity(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	v, err := db.MigrationVersion(ctx)
	if err != nil || v < 3 {
		t.Fatalf("migration version = %d, want >= 3 (err %v)", v, err)
	}
	if err := db.IntegrityCheck(ctx); err != nil {
		t.Fatalf("fresh db failed integrity check: %v", err)
	}
	kinds, err := db.ListResourceKinds(ctx)
	if err != nil || len(kinds) == 0 {
		t.Fatalf("expected seeded resource kinds, got %v %v", kinds, err)
	}
}

func TestMigrationFileValidation(t *testing.T) {
	// A second file reusing an already-applied version must not be
	// silently skipped; neither may a non-<version>_<name>.sql name.
	cases := map[string]fstest.MapFS{
		"duplicate version": {
			"0001_a.sql": {Data: []byte("CREATE TABLE t (id TEXT);")},
			"0001_b.sql": {Data: []byte("CREATE TABLE u (id TEXT);")},
		},
		"missing version": {
			"schema.sql": {Data: []byte("CREATE TABLE t (id TEXT);")},
		},
		"zero version": {
			"0000_x.sql": {Data: []byte("CREATE TABLE t (id TEXT);")},
		},
	}
	for name, mfs := range cases {
		sqlite.SetMigrations(mfs)
		db, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
		if err == nil {
			db.Close()
			t.Fatalf("%s: expected error, got none", name)
		}
	}
	sqlite.SetMigrations(migrations.FS)
}

func TestListResourceFilters(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()

	a := insertResource(t, db, sqlite.CreateResourceParams{
		ID: "a", Kind: "server", Name: "web-01", Environment: "prod",
		Status: domain.StatusActive, Owner: "platform", Tags: []string{"web", "frontend"},
		Source: domain.SourceManual,
	})
	insertResource(t, db, sqlite.CreateResourceParams{
		ID: "b", Kind: "application", Name: "api-svc", Environment: "staging",
		Status: domain.StatusPlanned, Tags: []string{"backend"}, Source: domain.SourceManual,
	})
	insertResource(t, db, sqlite.CreateResourceParams{
		ID: "c", Kind: "server", Name: "db-01", Environment: "prod",
		Status: domain.StatusActive, Source: domain.SourceManual,
	})

	list := func(f sqlite.ResourceFilter) []domain.Resource {
		t.Helper()
		page, err := db.ListResources(ctx, f)
		if err != nil {
			t.Fatalf("list %+v: %v", f, err)
		}
		return page.Data
	}

	if got := list(sqlite.ResourceFilter{Kind: "server"}); len(got) != 2 {
		t.Fatalf("kind filter: %d, want 2", len(got))
	}
	if got := list(sqlite.ResourceFilter{Environment: "prod"}); len(got) != 2 {
		t.Fatalf("env filter: %d, want 2", len(got))
	}
	if got := list(sqlite.ResourceFilter{Status: domain.StatusPlanned}); len(got) != 1 {
		t.Fatalf("status filter: %d, want 1", len(got))
	}
	if got := list(sqlite.ResourceFilter{Tag: "frontend"}); len(got) != 1 || got[0].ID != a.ID {
		t.Fatalf("tag filter: %v", got)
	}
	// FTS query matches name prefix.
	if got := list(sqlite.ResourceFilter{Query: "web"}); len(got) != 1 || got[0].ID != a.ID {
		t.Fatalf("fts query: %v", got)
	}
	// FTS-hostile input is safely quoted — must not error out.
	if got := list(sqlite.ResourceFilter{Query: `" OR 1=1 --`}); len(got) != 0 {
		t.Fatalf("fts injection should match nothing safely, got %v", got)
	}
	// server is an L3 kind; application is L7.
	if got := list(sqlite.ResourceFilter{Layer: domain.LayerL3}); len(got) != 2 {
		t.Fatalf("layer filter: %d, want 2", len(got))
	}
	// IDs: nil = unrestricted, empty = no rows, set = restricted.
	if got := list(sqlite.ResourceFilter{IDs: []string{}}); len(got) != 0 {
		t.Fatalf("empty IDs must return no rows, got %d", len(got))
	}
	if got := list(sqlite.ResourceFilter{IDs: []string{a.ID, "missing"}}); len(got) != 1 {
		t.Fatalf("IDs filter: %d, want 1", len(got))
	}
}

func TestCursorPagination(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	for i := 0; i < 7; i++ {
		insertResource(t, db, sqlite.CreateResourceParams{
			ID: "res-" + string(rune('a'+i)), Kind: "server",
			Name: "n" + string(rune('a'+i)), Source: domain.SourceManual,
		})
	}

	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		page, err := db.ListResources(ctx, sqlite.ResourceFilter{Limit: 3, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Data {
			if seen[r.ID] {
				t.Fatalf("cursor returned %s twice", r.ID)
			}
			seen[r.ID] = true
		}
		pages++
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
	}
	if len(seen) != 7 {
		t.Fatalf("walked %d resources, want 7", len(seen))
	}
	if pages != 3 {
		t.Fatalf("want 3 pages (3+3+1), got %d", pages)
	}

	_, err := db.ListResources(ctx, sqlite.ResourceFilter{Cursor: "!!!notbase64!!!"})
	var de *domain.Err
	if !errors.As(err, &de) || de.Code != "invalid_cursor" {
		t.Fatalf("want invalid_cursor, got %v", err)
	}
}

func TestSoftDeleteCascadeAndGetAny(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	a := insertResource(t, db, sqlite.CreateResourceParams{
		ID: "a", Kind: "server", Name: "a", Source: domain.SourceManual})
	b := insertResource(t, db, sqlite.CreateResourceParams{
		ID: "b", Kind: "application", Name: "b", Source: domain.SourceManual})

	var edgeIDs []string
	err := db.InWriteTx(ctx, func(tx *sql.Tx) error {
		err := sqlite.CreateRelationship(ctx, tx, &domain.Relationship{
			ID: "e1", SourceID: a.ID, TargetID: b.ID, Kind: domain.RelHosts,
			Source: domain.SourceManual})
		if err != nil {
			return err
		}
		var err2 error
		edgeIDs, err2 = sqlite.SoftDeleteResourceInTx(ctx, tx, a.ID)
		return err2
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(edgeIDs) != 1 || edgeIDs[0] != "e1" {
		t.Fatalf("cascade should report edge e1, got %v", edgeIDs)
	}
	if _, err := db.GetResource(ctx, a.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted resource visible: %v", err)
	}
	_, deletedAt, err := db.GetResourceAny(ctx, a.ID)
	if err != nil || deletedAt == nil {
		t.Fatalf("GetResourceAny deleted_at=%v err=%v", deletedAt, err)
	}
	if _, err := db.GetRelationship(ctx, "e1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("cascaded edge visible: %v", err)
	}
	if _, err := db.GetResource(ctx, b.ID); err != nil {
		t.Fatalf("unrelated resource b was deleted: %v", err)
	}
}

func TestDuplicateIDRejected(t *testing.T) {
	db := openDB(t)
	insertResource(t, db, sqlite.CreateResourceParams{
		ID: "x", Kind: "server", Name: "first", Source: domain.SourceManual})
	err := db.InWriteTx(context.Background(), func(tx *sql.Tx) error {
		_, err := sqlite.CreateResource(context.Background(), tx,
			sqlite.CreateResourceParams{ID: "x", Kind: "server",
				Name: "second", Source: domain.SourceManual})
		return err
	})
	if !sqlite.IsUniqueViolation(err) {
		t.Fatalf("want unique violation, got %v", err)
	}
}

func newUser(t *testing.T, db *sqlite.DB, id, username string) *domain.User {
	t.Helper()
	u := &domain.User{ID: id, Username: username, Role: domain.RoleViewer, Active: true}
	if err := db.CreateUser(context.Background(), u, "hash"); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestSessionLifecycle(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	u := newUser(t, db, "u1", "alice")

	now := time.Now().UTC()
	sess := &sqlite.Session{
		ID: auth.HashToken("sess-1"), UserID: u.ID,
		CSRFTokenHash: auth.HashToken("csrf"),
		CreatedAt:     now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour),
	}
	if err := db.CreateSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetValidSession(ctx, sess.ID, time.Hour)
	if err != nil || got.UserID != u.ID {
		t.Fatalf("valid session not resolved: %v %v", got, err)
	}
	if err := db.RevokeSession(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetValidSession(ctx, sess.ID, time.Hour); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("revoked session still valid: %v", err)
	}

	// Absolute expiry rejects too.
	expired := &sqlite.Session{
		ID: auth.HashToken("sess-2"), UserID: u.ID, CSRFTokenHash: "x",
		CreatedAt:     now.Add(-2 * time.Hour),
		ExpiresAt:     now.Add(-time.Hour),
		IdleExpiresAt: now.Add(time.Hour),
	}
	if err := db.CreateSession(ctx, expired); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetValidSession(ctx, expired.ID, time.Hour); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expired session still valid: %v", err)
	}
}

func TestAPITokenLifecycle(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	u := newUser(t, db, "u1", "alice")

	tok := &domain.APIToken{
		ID: "t1", Name: "agent", Prefix: "rnc_abcd",
		Scopes: []string{domain.ScopeRead}, CreatedBy: u.ID,
		CreatedAt: time.Now().UTC(),
	}
	if err := db.CreateAPIToken(ctx, tok, auth.HashToken("secret")); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetAPITokenByHash(ctx, auth.HashToken("secret"))
	if err != nil || got.ID != "t1" {
		t.Fatalf("token not resolved: %v %v", got, err)
	}
	if got.LastUsedAt != nil {
		t.Fatalf("first resolve should have no prior last_used_at, got %v", got.LastUsedAt)
	}
	// Resolve stamps last_used_at for the next read.
	got, err = db.GetAPITokenByHash(ctx, auth.HashToken("secret"))
	if err != nil || got.LastUsedAt == nil {
		t.Fatalf("last_used_at should be stamped by prior resolve: %v %v", got, err)
	}
	if err := db.RevokeAPIToken(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetAPITokenByHash(ctx, auth.HashToken("secret")); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("revoked token still resolves: %v", err)
	}

	// Expired tokens reject.
	past := time.Now().UTC().Add(-time.Hour)
	exp := &domain.APIToken{
		ID: "t2", Name: "old", Prefix: "rnc_old", Scopes: []string{domain.ScopeRead},
		CreatedBy: u.ID, CreatedAt: past.Add(-time.Hour), ExpiresAt: &past,
	}
	if err := db.CreateAPIToken(ctx, exp, auth.HashToken("expired")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetAPITokenByHash(ctx, auth.HashToken("expired")); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expired token still resolves: %v", err)
	}
}

func TestIdempotencyKeys(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()

	err := db.InWriteTx(ctx, func(tx *sql.Tx) error {
		return sqlite.PutIdempotencyKey(ctx, tx, "k1", "actor1", "create_resource",
			"hash-of-request", 201, json.RawMessage(`{"data":{"id":"x"}}`))
	})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := db.GetIdempotencyKey(ctx, "k1", "actor1", "create_resource")
	if err != nil || rec == nil {
		t.Fatalf("stored key not found: %v %v", rec, err)
	}
	if rec.StatusCode != 201 || string(rec.Response) != `{"data":{"id":"x"}}` {
		t.Fatalf("record mismatch: %+v", rec)
	}
	// Keys are scoped per (key, actor, endpoint) — a different actor must
	// not replay another actor's response.
	rec, err = db.GetIdempotencyKey(ctx, "k1", "actor2", "create_resource")
	if err != nil || rec != nil {
		t.Fatalf("cross-actor replay leaked a response: %v %v", rec, err)
	}
	rec, err = db.GetIdempotencyKey(ctx, "k1", "actor1", "import")
	if err != nil || rec != nil {
		t.Fatalf("cross-endpoint replay leaked a response: %v %v", rec, err)
	}
}

func TestAuditFilterAndPagination(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()

	err := db.InWriteTx(ctx, func(tx *sql.Tx) error {
		for i, action := range []string{"create", "create", "update"} {
			err := sqlite.InsertAudit(ctx, tx, &domain.AuditEvent{
				ID: "ev-" + string(rune('a'+i)), ActorID: "u1", ActorType: "user",
				ActorName: "alice", Action: action, EntityType: "resource",
				EntityID: "r1", RequestID: "req",
				After: json.RawMessage(`{"x":1}`),
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	page, err := db.ListAuditEvents(ctx, sqlite.AuditFilter{Action: "create"})
	if err != nil || len(page.Data) != 2 {
		t.Fatalf("action filter: %v %v", page.Data, err)
	}
	page, err = db.ListAuditEvents(ctx, sqlite.AuditFilter{Limit: 2})
	if err != nil || len(page.Data) != 2 || !page.HasMore {
		t.Fatalf("limit page: %v", page.Data)
	}
	page2, err := db.ListAuditEvents(ctx, sqlite.AuditFilter{Limit: 2, Cursor: page.NextCursor})
	if err != nil || len(page2.Data) != 1 || page2.HasMore {
		t.Fatalf("cursor page: %v %v", page2.Data, err)
	}
}
