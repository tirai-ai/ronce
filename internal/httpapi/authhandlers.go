package httpapi

import (
	"net/http"
	"time"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/service"
)

// setupState reports whether first-run setup is still required. Public:
// it only reveals whether an admin exists, which the login page needs.
func (s *Server) setupState(w http.ResponseWriter, r *http.Request) {
	needs, err := s.svc.NeedsSetup(r.Context())
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": map[string]bool{
		"required":       needs,
		"seed_available": s.svc.SeedDemoEnabled(),
	}})
}

type setupRequest struct {
	Secret   string `json:"secret"`
	Username string `json:"username"`
	Password string `json:"password"`
	SeedDemo *bool  `json:"seed_demo"`
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allow(clientIP(r)) {
		writeErr(w, r, domain.NewErr(429, "rate_limited", "too many attempts; try later"))
		return
	}
	var in setupRequest
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	pair, err := s.svc.Setup(r.Context(), in.Secret, in.Username, in.Password, in.SeedDemo, RequestID(r.Context()))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	s.setSessionCookies(w, pair.SessionToken, pair.CSRFToken, pair.ExpiresAt)
	writeJSON(w, 201, map[string]any{
		"data": map[string]any{"user": pair.User, "csrf_token": pair.CSRFToken},
	})
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allow(clientIP(r)) {
		writeErr(w, r, domain.NewErr(429, "rate_limited", "too many attempts; try later"))
		return
	}
	var in loginRequest
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	pair, err := s.svc.Login(r.Context(), in.Username, in.Password)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	s.setSessionCookies(w, pair.SessionToken, pair.CSRFToken, pair.ExpiresAt)
	writeJSON(w, 200, map[string]any{
		"data": map[string]any{"user": pair.User, "csrf_token": pair.CSRFToken},
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if sess := Session(r.Context()); sess != nil {
		// A failed revoke must surface: swallowing it would report
		// success while the session stays valid server-side.
		if err := s.svc.Logout(r.Context(), sess); err != nil {
			writeErr(w, r, err)
			return
		}
	}
	s.clearSessionCookie(w)
	writeJSON(w, 200, map[string]any{"data": map[string]string{"status": "ok"}})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	actor := Actor(r.Context())
	sess := Session(r.Context())
	resp := map[string]any{
		"actor":       actor,
		"permissions": actor.Permissions(),
	}
	if sess != nil {
		u, hash, err := s.svc.DB().GetUserWithHash(r.Context(), actor.ID)
		if err == nil {
			resp["user"] = u
			resp["has_password"] = hash != ""
		}
		if provs, err := s.svc.DB().ListOAuthProviders(r.Context(), actor.ID); err == nil {
			resp["oauth_providers"] = provs
		}
	}
	writeJSON(w, 200, map[string]any{"data": resp})
}

type passwordRequest struct {
	Current string `json:"current_password"`
	New     string `json:"new_password"`
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	actor := Actor(r.Context())
	if actor.Type != "user" {
		writeErr(w, r, domain.NewErr(403, "forbidden", "browser session required"))
		return
	}
	var in passwordRequest
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	if err := s.svc.ChangePassword(r.Context(), actor, in.Current, in.New, RequestID(r.Context())); err != nil {
		writeErr(w, r, err)
		return
	}
	s.clearSessionCookie(w)
	writeJSON(w, 200, map[string]any{"data": map[string]string{"status": "ok"}})
}

// ---- users (admin) ----

type createUserRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.svc.ListUsers(r.Context(), Actor(r.Context()))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": users})
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var in createUserRequest
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	u, err := s.svc.CreateUser(r.Context(), Actor(r.Context()),
		in.Username, in.Email, in.Password, in.Role, RequestID(r.Context()))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 201, map[string]any{"data": u})
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	var in service.UserInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	u, err := s.svc.UpdateUser(r.Context(), Actor(r.Context()), r.PathValue("id"), in, RequestID(r.Context()))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": u})
}

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	if err := s.svc.ResetPassword(r.Context(), Actor(r.Context()),
		r.PathValue("id"), in.Password, RequestID(r.Context())); err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": map[string]string{"status": "ok"}})
}

// ---- api tokens (admin) ----

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := s.svc.ListAPITokens(r.Context(), Actor(r.Context()))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": tokens})
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      string     `json:"name"`
		Scopes    []string   `json:"scopes"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	t, err := s.svc.CreateAPIToken(r.Context(), Actor(r.Context()),
		in.Name, in.Scopes, in.ExpiresAt, RequestID(r.Context()))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 201, map[string]any{"data": t})
}

func (s *Server) revokeToken(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.RevokeAPIToken(r.Context(), Actor(r.Context()),
		r.PathValue("id"), RequestID(r.Context())); err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": map[string]string{"status": "revoked"}})
}

// ---- cookies ----

const csrfCookie = "ronce_csrf"

// setSessionCookies sets the HttpOnly session cookie plus a JS-readable
// CSRF cookie. The SPA echoes the CSRF cookie in X-CSRF-Token; the server
// checks the header against the hash bound to the session.
func (s *Server) setSessionCookies(w http.ResponseWriter, token, csrf string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.svc.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookie,
		Value:    csrf,
		Path:     "/",
		HttpOnly: false,
		Secure:   s.svc.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	for _, name := range []string{sessionCookie, csrfCookie} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			HttpOnly: name == sessionCookie,
			Secure:   s.svc.SecureCookies(),
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
		})
	}
}
