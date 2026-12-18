package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLoginLimiter(t *testing.T) {
	l := newLoginLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		if !l.allow("1.2.3.4") {
			t.Fatalf("attempt %d rejected, want allowed", i+1)
		}
	}
	if l.allow("1.2.3.4") {
		t.Fatal("4th attempt within window should be denied")
	}
	// Buckets are per-IP.
	if !l.allow("5.6.7.8") {
		t.Fatal("different IP should get its own budget")
	}
}

// INVARIANT: per-IP budgets are never reset under map pressure. When
// the map is saturated with live buckets, untracked IPs are denied
// rather than wiping all state — a reset would grant every attacker a
// fresh budget exactly when limiting matters.
func TestLoginLimiterSaturationFailsClosed(t *testing.T) {
	l := newLoginLimiter(2, time.Hour)
	for i := 0; i < 4096; i++ {
		ip := fmt.Sprintf("10.%d.%d.%d", i/65536, i/256%256, i%256)
		if !l.allow(ip) {
			t.Fatalf("first attempt for %s rejected", ip)
		}
	}
	// Saturated: a brand-new IP is denied instead of resetting everyone.
	if l.allow("192.0.2.1") {
		t.Fatal("untracked IP allowed under saturation")
	}
	// A tracked IP keeps its remaining budget — no global reset.
	if !l.allow("10.0.0.0") {
		t.Fatal("tracked IP lost its budget under saturation")
	}
	if l.allow("10.0.0.0") {
		t.Fatal("tracked IP exceeded its rate after saturation")
	}
}

// INVARIANT: behind the shipped reverse proxy the limiter sees the real
// client IP — the last X-Forwarded-For element nginx appends — not the
// proxy's address (which would collapse every client into one bucket).
func TestClientIPForwardedFor(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.9.9.9:1234"
	// Earlier XFF elements are client-controlled; the last one is the
	// address the proxy actually connected to.
	req.Header.Set("X-Forwarded-For", "203.0.113.1, 198.51.100.2")
	if got := clientIP(req); got != "198.51.100.2" {
		t.Fatalf("want rightmost XFF element, got %q", got)
	}

	req = httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.9.9.9:1234"
	if got := clientIP(req); got != "10.9.9.9" {
		t.Fatalf("no XFF should fall back to RemoteAddr host, got %q", got)
	}
}

func TestWithOriginCheck(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	})
	h := WithOriginCheck([]string{" https://app.example.com ", "https://admin.example.com"}, next)

	req := httptest.NewRequest("POST", "/mcp", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 204 {
		t.Fatalf("request without Origin: want 204, got %d", w.Code)
	}

	req = httptest.NewRequest("POST", "/mcp", nil)
	req.Header.Set("Origin", "https://app.example.com")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 204 {
		t.Fatalf("allowed Origin (list had whitespace): want 204, got %d", w.Code)
	}

	req = httptest.NewRequest("POST", "/mcp", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("disallowed Origin: want 403, got %d", w.Code)
	}
	var env map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	if env["code"] != "forbidden_origin" {
		t.Fatalf("want forbidden_origin, got %v", env)
	}
}

func TestRecoverMiddleware(t *testing.T) {
	h := withRecover(withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("kaboom")
	})))
	req := httptest.NewRequest("GET", "/explode", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 500 {
		t.Fatalf("panic should produce 500, got %d", w.Code)
	}
	var env map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	if env["code"] != "internal_error" {
		t.Fatalf("want internal_error envelope, got %v", env)
	}
}

func TestRequestIDMiddleware(t *testing.T) {
	var gotID string
	h := withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID = RequestID(r.Context())
	}))

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Request-ID", "client-supplied")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if gotID != "client-supplied" {
		t.Fatalf("request ID not passed through: %q", gotID)
	}

	// Oversized IDs are replaced with a fresh UUID.
	req = httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Request-ID", strings.Repeat("x", 65))
	h.ServeHTTP(httptest.NewRecorder(), req)
	if len(gotID) != 36 {
		t.Fatalf("oversized request ID should be replaced by UUID, got %q", gotID)
	}
}
