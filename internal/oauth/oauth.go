// Package oauth implements OAuth2/OIDC login providers. Providers are
// configured at startup; the HTTP layer drives the redirect flow while
// internal/service turns a verified Identity into a local session.
package oauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

// Identity is the normalized account claim returned by a provider.
type Identity struct {
	Provider      string
	Subject       string // provider's stable account ID (OIDC sub)
	Email         string
	EmailVerified bool
	Name          string
}

// Provider is one configured OAuth2/OIDC login provider.
type Provider interface {
	// ID is the provider slug used in URLs: /api/v1/auth/oauth/{id}.
	ID() string
	// Name is the human-facing label for the login button.
	Name() string
	// AuthCodeURL builds the provider consent URL. state is the CSRF
	// token; verifier is the PKCE code verifier (may be empty if the
	// provider does not support PKCE).
	AuthCodeURL(state, verifier string) string
	// Exchange trades the callback code (+ PKCE verifier) for the
	// provider-verified account identity.
	Exchange(ctx context.Context, code, verifier string) (*Identity, error)
}

// Google implements Provider against Google's OIDC endpoints.
type Google struct {
	conf oauth2.Config
}

// NewGoogle configures a Google provider. redirectURL is the registered
// callback: {publicURL}/api/v1/auth/oauth/google/callback.
func NewGoogle(clientID, clientSecret, redirectURL string) *Google {
	return &Google{conf: oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
		Scopes:       []string{"openid", "email", "profile"},
		Endpoint:     google.Endpoint,
	}}
}

func (g *Google) ID() string   { return "google" }
func (g *Google) Name() string { return "Google" }

func (g *Google) AuthCodeURL(state, verifier string) string {
	opts := []oauth2.AuthCodeOption{oauth2.AccessTypeOnline}
	if verifier != "" {
		opts = append(opts, oauth2.S256ChallengeOption(verifier))
	}
	return g.conf.AuthCodeURL(state, opts...)
}

// googleUserinfo is the OIDC userinfo response shape we consume.
type googleUserinfo struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
}

func (g *Google) Exchange(ctx context.Context, code, verifier string) (*Identity, error) {
	opts := []oauth2.AuthCodeOption{}
	if verifier != "" {
		opts = append(opts, oauth2.VerifierOption(verifier))
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tok, err := g.conf.Exchange(ctx, code, opts...)
	if err != nil {
		return nil, fmt.Errorf("code exchange: %w", err)
	}
	// Fetch userinfo with the access token; Google's OIDC userinfo
	// endpoint returns the verified sub/email/name claims.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://openidconnect.googleapis.com/v1/userinfo", nil)
	if err != nil {
		return nil, err
	}
	tok.SetAuthHeader(req)
	resp, err := g.conf.Client(ctx, tok).Do(req)
	if err != nil {
		return nil, fmt.Errorf("userinfo: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("userinfo read: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("userinfo: status %d", resp.StatusCode)
	}
	var ui googleUserinfo
	if err := json.Unmarshal(body, &ui); err != nil {
		return nil, fmt.Errorf("userinfo decode: %w", err)
	}
	if ui.Sub == "" || ui.Email == "" {
		return nil, fmt.Errorf("userinfo: missing sub or email claim")
	}
	return &Identity{
		Provider:      g.ID(),
		Subject:       ui.Sub,
		Email:         strings.ToLower(ui.Email),
		EmailVerified: ui.EmailVerified,
		Name:          ui.Name,
	}, nil
}
