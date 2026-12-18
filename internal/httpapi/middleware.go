package httpapi

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
)

type ctxKey int

const (
	ctxRequestID ctxKey = iota
	ctxActor
	ctxSession
)

// RequestID returns the request ID from context.
func RequestID(ctx context.Context) string {
	if v, ok := ctx.Value(ctxRequestID).(string); ok {
		return v
	}
	return ""
}

// Actor returns the authenticated actor, or zero-value.
func Actor(ctx context.Context) domain.Actor {
	if v, ok := ctx.Value(ctxActor).(domain.Actor); ok {
		return v
	}
	return domain.Actor{}
}

// Session returns the browser session if cookie-authenticated.
func Session(ctx context.Context) *sqlite.Session {
	if v, ok := ctx.Value(ctxSession).(*sqlite.Session); ok {
		return v
	}
	return nil
}

const sessionCookie = "ronce_session"

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" || len(id) > 64 {
			id = uuid.NewString()
		}
		ctx := context.WithValue(r.Context(), ctxRequestID, id)
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func withRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("panic", "request_id", RequestID(r.Context()), "err", rec)
				writeErr(w, r, domain.NewErr(500, "internal_error", "internal error"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		slog.Info("request",
			"request_id", RequestID(r.Context()),
			"method", r.Method, "path", r.URL.Path,
			"status", sw.status, "ms", time.Since(start).Milliseconds())
	})
}

type statusWriter struct {
	http.ResponseWriter
	status  int
	written bool
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.written {
		w.status = code
		w.written = true
	}
	w.ResponseWriter.WriteHeader(code)
}

// Flush preserves streaming for MCP/SSE through the wrapper.
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// authn resolves the caller: Bearer token first, then session cookie.
type authn struct {
	svc *service.Service
}

func (a *authn) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		authz := r.Header.Get("Authorization")
		if strings.HasPrefix(authz, "Bearer ") {
			actor, err := a.svc.ResolveAPIToken(ctx, strings.TrimPrefix(authz, "Bearer "))
			if err != nil {
				writeErr(w, r, domain.NewErr(401, "unauthorized", "invalid or expired token"))
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, ctxActor, actor)))
			return
		}
		if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
			u, sess, err := a.svc.ResolveSession(ctx, c.Value)
			if err != nil {
				writeErr(w, r, domain.NewErr(401, "unauthorized", "invalid or expired session"))
				return
			}
			actor := domain.Actor{Type: "user", ID: u.ID, Name: u.Username, Role: u.Role}
			ctx = context.WithValue(ctx, ctxActor, actor)
			ctx = context.WithValue(ctx, ctxSession, sess)
			// CSRF: cookie-authenticated mutations require the bound token.
			if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
				if !service.CheckCSRF(sess, r.Header.Get("X-CSRF-Token")) {
					writeErr(w, r, domain.NewErr(403, "csrf", "missing or invalid CSRF token"))
					return
				}
			}
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		writeErr(w, r, domain.NewErr(401, "unauthorized", "authentication required"))
	})
}

// loginLimiter rate-limits login/setup attempts per remote IP.
type loginLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rate    int
	per     time.Duration
}

type bucket struct {
	tokens int
	reset  time.Time
}

func newLoginLimiter(rate int, per time.Duration) *loginLimiter {
	return &loginLimiter{buckets: map[string]*bucket{}, rate: rate, per: per}
}

func (l *loginLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	b, ok := l.buckets[ip]
	if ok && now.After(b.reset) {
		delete(l.buckets, ip)
		ok = false
	}
	if !ok {
		// Bound the map: evict stale buckets, then fail closed for
		// untracked IPs. Clearing all buckets under pressure would hand
		// every attacker a fresh budget exactly when limiting matters.
		if len(l.buckets) >= 4096 {
			for k, b := range l.buckets {
				if now.After(b.reset) {
					delete(l.buckets, k)
				}
			}
			if len(l.buckets) >= 4096 {
				return false
			}
		}
		l.buckets[ip] = &bucket{tokens: l.rate - 1, reset: now.Add(l.per)}
		return true
	}
	if b.tokens <= 0 {
		return false
	}
	b.tokens--
	return true
}

// WithOriginCheck rejects requests bearing an Origin header that is not
// in the allowlist. It protects the MCP endpoint against DNS-rebinding
// and cross-origin browser POSTs; requests without an Origin header
// (CLI, agents, curl) are unaffected.
func WithOriginCheck(allowed []string, next http.Handler) http.Handler {
	set := make(map[string]bool, len(allowed))
	for _, o := range allowed {
		if o = strings.TrimSpace(o); o != "" {
			set[o] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && !set[origin] {
			slog.Warn("rejected origin", "origin", origin, "path", r.URL.Path)
			writeErr(w, r, domain.NewErr(403, "forbidden_origin",
				"origin not allowed; configure RONCE_ALLOWED_ORIGINS"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP returns the client address for rate limiting. Behind the
// shipped reverse proxy, nginx appends the real client IP as the last
// X-Forwarded-For element — earlier elements are client-controlled and
// must not be trusted. Direct requests (no proxy) fall back to
// RemoteAddr. This assumes the API is not publicly reachable except
// through the proxy (compose only publishes the web service).
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if i := strings.LastIndexByte(xff, ','); i >= 0 {
			xff = xff[i+1:]
		}
		if ip := strings.TrimSpace(xff); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
