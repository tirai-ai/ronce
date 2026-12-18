package auth_test

import (
	"strings"
	"testing"

	"github.com/tirai/ronce/internal/auth"
)

func TestHashVerifyPassword(t *testing.T) {
	hash, err := auth.HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("hash missing OWASP argon2id params: %q", hash)
	}
	if !auth.VerifyPassword("correct horse battery staple", hash) {
		t.Fatal("correct password rejected")
	}
	if auth.VerifyPassword("wrong password", hash) {
		t.Fatal("wrong password accepted")
	}
	// Random salt: two hashes of the same password must differ.
	hash2, _ := auth.HashPassword("correct horse battery staple")
	if hash == hash2 {
		t.Fatal("salt reuse: identical hashes for same password")
	}
}

func TestVerifyPasswordMalformed(t *testing.T) {
	valid, _ := auth.HashPassword("pw")
	for _, bad := range []string{
		"",
		"not-a-hash",
		"$argon2id$v=19",
		"$argon2id$v=19$m=19456,t=2,p=1$!!notb64!!$aaaa",
		"$argon2id$v=19$m=19456,t=2,p=1$AAAA$!!notb64!!",
		"$bcrypt$v=19$m=19456,t=2,p=1$AAAA$AAAA",
		strings.Replace(valid, "v=19", "v=xx", 1),
	} {
		if auth.VerifyPassword("pw", bad) {
			t.Fatalf("malformed hash %q verified", bad)
		}
	}
}

func TestNewToken(t *testing.T) {
	tok := auth.NewToken(32)
	if len(tok) != 43 {
		t.Fatalf("32-byte token should encode to 43 chars, got %d", len(tok))
	}
	// Small sizes are clamped to the 256-bit minimum.
	if got := len(auth.NewToken(8)); got != 43 {
		t.Fatalf("NewToken(8) = %d chars, want clamped 43", got)
	}
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		tk := auth.NewToken(32)
		if seen[tk] {
			t.Fatal("token collision")
		}
		seen[tk] = true
		for _, c := range tk {
			if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_", c) {
				t.Fatalf("non URL-safe char %q in token", c)
			}
		}
	}
}

func TestNewAPIToken(t *testing.T) {
	secret, prefix := auth.NewAPIToken()
	if !strings.HasPrefix(secret, "rnc_") {
		t.Fatalf("secret missing rnc_ prefix: %q", secret)
	}
	if prefix != secret[:12] {
		t.Fatalf("prefix %q is not the secret's first 12 chars", prefix)
	}
	if len(secret) != 4+43 {
		t.Fatalf("secret len = %d, want 47", len(secret))
	}
}

func TestHashToken(t *testing.T) {
	h := auth.HashToken("opaque-token")
	if len(h) != 64 {
		t.Fatalf("sha256 hex must be 64 chars, got %d", len(h))
	}
	if auth.HashToken("opaque-token") != h {
		t.Fatal("HashToken not deterministic")
	}
	if auth.HashToken("other") == h {
		t.Fatal("different tokens hash identically")
	}
}
