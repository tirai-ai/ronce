package httpapi

import (
	"encoding/json"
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
