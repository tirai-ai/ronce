package service

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/oauth"
	"github.com/tirai/ronce/internal/store/sqlite"
)

// OAuthProvider is one configured login provider plus its policy.
type OAuthProvider struct {
	Provider oauth.Provider
	// AllowedDomains restricts logins to these email domains
	// (lowercase, e.g. "corp.example"). Empty allows any verified email.
	AllowedDomains []string
}

// ProviderInfo is the public descriptor the login page renders.
type ProviderInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// OAuthProviders lists configured providers for GET /auth/providers.
func (s *Service) OAuthProviders() []ProviderInfo {
	out := make([]ProviderInfo, 0, len(s.oauthProviders))
	for id, p := range s.oauthProviders {
		out = append(out, ProviderInfo{ID: id, Name: p.Provider.Name()})
	}
	return out
}

func (s *Service) oauthProvider(id string) (*OAuthProvider, error) {
	p, ok := s.oauthProviders[id]
	if !ok {
		return nil, domain.NewErr(404, "oauth_provider", "unknown or unconfigured OAuth provider")
	}
	return &p, nil
}

// OAuthAuthURL builds the provider consent URL for the redirect step.
func (s *Service) OAuthAuthURL(providerID, state, verifier string) (string, error) {
	p, err := s.oauthProvider(providerID)
	if err != nil {
		return "", err
	}
	return p.Provider.AuthCodeURL(state, verifier), nil
}

// OAuthLogin completes the code exchange and maps the verified identity
// to a local user: an existing oauth_identities link wins, then a user
// with the same verified email gets linked, otherwise a viewer account
// is provisioned. All link/provision writes commit in one transaction
// with their audit event.
func (s *Service) OAuthLogin(ctx context.Context, providerID, code, verifier, requestID string) (*SessionPair, error) {
	p, err := s.oauthProvider(providerID)
	if err != nil {
		return nil, err
	}
	id, err := p.Provider.Exchange(ctx, code, verifier)
	if err != nil {
		return nil, domain.NewErr(401, "oauth_exchange", "authorization code exchange failed")
	}
	if !id.EmailVerified {
		return nil, domain.NewErr(403, "oauth_email_unverified",
			"provider email is not verified")
	}
	if len(p.AllowedDomains) > 0 && !domainAllowed(id.Email, p.AllowedDomains) {
		return nil, domain.NewErr(403, "oauth_domain",
			"email domain is not allowed for this deployment")
	}

	var user *domain.User
	err = s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		userID, err := sqlite.GetOAuthUserIDInTx(ctx, tx, providerID, id.Subject)
		if err == nil {
			user, err = sqlite.GetUserInTx(ctx, tx, userID)
			return err
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		// No link yet: attach to a user with the same verified email,
		// else auto-provision a viewer account.
		user, err = sqlite.GetUserByEmailInTx(ctx, tx, id.Email)
		switch {
		case err == nil:
		case errors.Is(err, domain.ErrNotFound):
			user, err = s.provisionOAuthUserTx(ctx, tx, id, requestID)
			if err != nil {
				return err
			}
		default:
			return err
		}
		if err := sqlite.CreateOAuthIdentityInTx(ctx, tx,
			uuid.NewString(), user.ID, providerID, id.Subject, id.Email); err != nil {
			return err
		}
		actor := domain.Actor{Type: "user", ID: user.ID, Name: user.Username, Role: user.Role}
		return audit(ctx, tx, actor, requestID, "oauth_link", "user", user.ID, nil,
			map[string]any{"provider": providerID, "email": id.Email})
	})
	if err != nil {
		return nil, err
	}
	if !user.Active {
		return nil, domain.NewErr(403, "forbidden", "account is disabled")
	}
	return s.newSession(ctx, user)
}

// provisionOAuthUserTx creates a viewer account for a first-time OAuth
// login. The username derives from the email local part, deduplicated
// with -2, -3… suffixes; the write pool is serialized so the
// check-then-insert cannot race. OAuth-only users get no password.
func (s *Service) provisionOAuthUserTx(ctx context.Context, tx *sql.Tx, id *oauth.Identity, requestID string) (*domain.User, error) {
	base := oauthUsername(id.Email)
	for i := 0; ; i++ {
		name := base
		if i > 0 {
			name = base + "-" + strconv.Itoa(i+1)
		}
		exists, err := sqlite.UsernameExistsInTx(ctx, tx, name)
		if err != nil {
			return nil, err
		}
		if !exists {
			u := &domain.User{
				ID: uuid.NewString(), Username: name, Email: id.Email,
				Role: domain.RoleViewer, Active: true,
			}
			if err := sqlite.CreateUserInTx(ctx, tx, u, ""); err != nil {
				return nil, err
			}
			actor := domain.Actor{Type: "user", ID: u.ID, Name: u.Username, Role: u.Role}
			if err := audit(ctx, tx, actor, requestID, "create", "user", u.ID, nil,
				map[string]any{"username": u.Username, "role": u.Role,
					"email": u.Email, "via": "oauth"}); err != nil {
				return nil, err
			}
			return u, nil
		}
	}
}

// oauthUsername turns an email local part into a valid username
// ([a-zA-Z0-9_.-]{1,64}); falls back to "user" when nothing survives.
func oauthUsername(email string) string {
	local, _, _ := strings.Cut(email, "@")
	var b strings.Builder
	for _, r := range local {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '_', r == '.', r == '-':
			b.WriteRune(r)
		}
		if b.Len() >= 60 { // leave room for -NN dedupe suffixes
			break
		}
	}
	if b.Len() == 0 {
		return "user"
	}
	return b.String()
}

// domainAllowed reports whether the email's domain is in the allowlist.
func domainAllowed(email string, allowed []string) bool {
	_, dom, ok := strings.Cut(email, "@")
	if !ok {
		return false
	}
	for _, d := range allowed {
		if strings.EqualFold(dom, d) {
			return true
		}
	}
	return false
}
