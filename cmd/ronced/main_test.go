package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnvOr(t *testing.T) {
	t.Setenv("RONCE_TEST_SET", "x")
	if got := envOr("RONCE_TEST_SET", "def"); got != "x" {
		t.Fatalf("envOr set = %q", got)
	}
	if got := envOr("RONCE_TEST_UNSET", "def"); got != "def" {
		t.Fatalf("envOr unset = %q", got)
	}
}

func TestBootstrapSecretFromFile(t *testing.T) {
	// Docker-secret style: file path wins over the plain env var and
	// trailing newline is trimmed.
	f := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(f, []byte("s3cr3t-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RONCE_BOOTSTRAP_SECRET_FILE", f)
	t.Setenv("RONCE_BOOTSTRAP_SECRET", "env-value")
	if got := bootstrapSecret(); got != "s3cr3t-file" {
		t.Fatalf("file secret = %q", got)
	}

	// A file that cannot be read (e.g. wrong ownership on a bind-mounted
	// secret) falls back to the env var rather than failing silently.
	t.Setenv("RONCE_BOOTSTRAP_SECRET_FILE", filepath.Join(t.TempDir(), "missing"))
	if got := bootstrapSecret(); got != "env-value" {
		t.Fatalf("unreadable-file fallback = %q", got)
	}

	t.Setenv("RONCE_BOOTSTRAP_SECRET_FILE", "")
	if got := bootstrapSecret(); got != "env-value" {
		t.Fatalf("env fallback = %q", got)
	}
}

func TestStringTrim(t *testing.T) {
	cases := map[string]string{
		"abc\n":   "abc",
		"abc\r\n": "abc",
		"abc   ":  "abc",
		"abc":     "abc",
		"  abc\n": "  abc", // leading whitespace kept
		"a b\n":   "a b",
		"":        "",
	}
	for in, want := range cases {
		if got := stringTrim([]byte(in)); got != want {
			t.Errorf("stringTrim(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRootCommandTree(t *testing.T) {
	root := root()
	want := map[string]bool{"serve": false, "backup": false, "migrate": false, "version": false}
	for _, c := range root.Commands() {
		if _, ok := want[c.Name()]; ok {
			want[c.Name()] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("missing subcommand %q", name)
		}
	}
}
