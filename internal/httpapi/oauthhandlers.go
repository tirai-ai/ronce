package httpapi

import (
	"net/http"
	"time"

	"golang.org/x/oauth2"

	"github.com/tirai/ronce/internal/auth"
	"github.com/tirai/ronce/internal/domain"
)

// authProviders lists configured OAuth login providers. Public: the
// login page needs it before any session exists, and it reveals only
// provider IDs and display names.
func (s *Server) authProviders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"data": s.svc.OAuthProviders()})
}

// Short-lived cookies carry the OAuth flow's CSRF state and PKCE
// verifier between the begin redirect and the provider callback.
// SameSite=Lax is required: the callback arrives as a top-level GET
// cross-site navigation, which Lax permits.
const (
	oauthStateCookie    = "ronce_oauth_state"
	oauthVerifierCookie = "ronce_oauth_verifier"
	oauthFlowTTL        = 10 * time.Minute
)

// oauthBegin starts the redirect flow: a random state (CSRF binding)
// and a PKCE verifier are stored in HttpOnly cookies, then the browser
// is sent to the provider's consent screen.
func (s *Server) oauthBegin(w http.ResponseWriter, r *http.Request) {
	state := auth.NewToken(16)
	verifier := oauth2.GenerateVerifier()
	url, err := s.svc.OAuthAuthURL(r.PathValue("provider"), state, verifier)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	s.setOAuthCookie(w, oauthStateCookie, state)
	s.setOAuthCookie(w, oauthVerifierCookie, verifier)
	http.Redirect(w, r, url, http.StatusFound)
}

// oauthCallback verifies the state cookie, completes the login and
// lands on the SPA. Failures redirect to /login?error=<code> so the
// login card can surface them; a bare JSON error is useless mid-flow.
func (s *Server) oauthCallback(w http.ResponseWriter, r *http.Request) {
	fail := func(code string) {
		s.clearOAuthCookies(w)
		http.Redirect(w, r, "/login?error="+code, http.StatusFound)
	}
	if r.URL.Query().Get("error") != "" {
		fail("oauth_denied")
		return
	}
	if !s.limiter.allow(clientIP(r)) {
		fail("rate_limited")
		return
	}
	stateCookie, err := r.Cookie(oauthStateCookie)
	if err != nil || stateCookie.Value == "" ||
		stateCookie.Value != r.URL.Query().Get("state") {
		fail("oauth_state")
		return
	}
	var verifier string
	if c, err := r.Cookie(oauthVerifierCookie); err == nil {
		verifier = c.Value
	}
	pair, err := s.svc.OAuthLogin(r.Context(), r.PathValue("provider"),
		r.URL.Query().Get("code"), verifier, RequestID(r.Context()))
	if err != nil {
		fail(domain.AsErr(err).Code)
		return
	}
	s.clearOAuthCookies(w)
	s.setSessionCookies(w, pair.SessionToken, pair.CSRFToken, pair.ExpiresAt)
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) setOAuthCookie(w http.ResponseWriter, name, value string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/api/v1/auth/oauth",
		HttpOnly: true,
		Secure:   s.svc.SecureCookies(),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(oauthFlowTTL.Seconds()),
	})
}

func (s *Server) clearOAuthCookies(w http.ResponseWriter) {
	for _, name := range []string{oauthStateCookie, oauthVerifierCookie} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/api/v1/auth/oauth",
			HttpOnly: true,
			Secure:   s.svc.SecureCookies(),
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
		})
	}
}
