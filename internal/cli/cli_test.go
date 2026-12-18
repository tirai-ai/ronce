package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/httpapi"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/migrations"
	"github.com/tirai/ronce/pkg/client"
)

// testServer boots a real REST API and points the CLI's package-level
// flags at it, so each command runs through client.New like production.
func testServer(t *testing.T) *httptest.Server {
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
	tok, err := svc.CreateAPIToken(ctx, admin, "cli-test",
		[]string{domain.ScopeRead, domain.ScopeWrite, domain.ScopeRetire, domain.ScopeAudit}, nil, "r")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpapi.New(svc, "test-1.0").Handler())
	t.Cleanup(srv.Close)
	testURL, testToken = srv.URL, tok.Secret
	return srv
}

var testURL, testToken string

// run executes the CLI with --url/--token pointed at the test server.
// Passing them as flags (rather than mutating flagURL) exercises the
// same flag parsing the binary uses.
func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := rootCmd()
	var out, errb bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errb)
	root.SetArgs(append([]string{"--url", testURL, "--token", testToken}, args...))
	err := root.Execute()
	return out.String(), err
}

// runBare executes without server flags (for config-error paths).
func runBare(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := rootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestResourceLifecycleViaCLI(t *testing.T) {
	testServer(t)

	// create --file: write a resource document, expect an id back.
	f := filepath.Join(t.TempDir(), "res.json")
	if err := os.WriteFile(f, []byte(`{"kind":"server","name":"cli-01","status":"active"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "resource", "create", "--file", f)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var env struct {
		Data domain.Resource `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.Data.ID == "" {
		t.Fatalf("create output: %q err %v", out, err)
	}
	id := env.Data.ID

	out, err = run(t, "resource", "get", id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if !strings.Contains(out, `"cli-01"`) {
		t.Fatalf("get output missing name: %q", out)
	}

	// Text output renders the resource table.
	out, err = run(t, "-o", "text", "resource", "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, "ID") || !strings.Contains(out, "cli-01") {
		t.Fatalf("text list missing table: %q", out)
	}

	// retire requires --version.
	out, err = run(t, "resource", "retire", id, "--version", "1")
	if err != nil {
		t.Fatalf("retire: %v out=%q", err, out)
	}
}

func TestCLIErrorSurfacesAPIError(t *testing.T) {
	testServer(t)
	_, err := run(t, "resource", "get", "no-such-id")
	if err == nil {
		t.Fatal("get missing resource succeeded")
	}
	// Execute() maps APIError to exit codes — the error must keep the type.
	var ae *client.APIError
	if !errors.As(err, &ae) || ae.ExitCode() != 5 {
		t.Fatalf("want APIError with exit code 5, got %T: %v", err, err)
	}
}

func TestExportImportViaCLI(t *testing.T) {
	testServer(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "r.json"),
		[]byte(`{"kind":"server","name":"exp-01"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "resource", "create", "--file", filepath.Join(dir, "r.json")); err != nil {
		t.Fatal(err)
	}

	out, err := run(t, "export")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	var doc service.GraphDocument
	if err := json.Unmarshal([]byte(out), &doc); err != nil || len(doc.Resources) != 1 {
		t.Fatalf("export doc: %v resources=%d", err, len(doc.Resources))
	}

	_, err = run(t, "import", filepath.Join(dir, "doc.json"), "--dry-run")
	if err == nil {
		t.Fatalf("import should fail on missing file")
	}
	docPath := filepath.Join(dir, "doc.json")
	raw, _ := json.Marshal(doc)
	if err := os.WriteFile(docPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = run(t, "import", docPath, "--dry-run")
	if err != nil {
		t.Fatalf("dry-run import: %v", err)
	}
	if !strings.Contains(out, `"valid"`) {
		t.Fatalf("dry-run output: %q", out)
	}
}

func TestVersionCmd(t *testing.T) {
	testServer(t)
	out, err := run(t, "version")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "ronce CLI") || !strings.Contains(out, "server test-1.0") {
		t.Fatalf("version output: %q", out)
	}
}

func TestMissingConfig(t *testing.T) {
	_, err := runBare(t, "resource", "list")
	if err == nil || !strings.Contains(err.Error(), "RONCE_URL") {
		t.Fatalf("want config error, got %v", err)
	}
}
