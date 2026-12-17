package service

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/tirai/ronce/internal/auth"
	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/store/sqlite"
)

// SessionPair is returned on login/setup: the opaque session token for
// the cookie plus a CSRF token bound to the session.
type SessionPair struct {
	SessionToken string
	CSRFToken    string
	User         *domain.User
	ExpiresAt    time.Time
}

var usernameRE = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)

func validatePassword(pw string) error {
	if len(pw) < 12 {
		return domain.NewErr(422, "weak_password", "password must be at least 12 characters")
	}
	if len(pw) > 256 {
		return domain.NewErr(422, "weak_password", "password too long")
	}
	return nil
}

// NeedsSetup reports whether first-run setup is available.
func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	has, err := s.db.AdminExists(ctx)
	return !has, err
}

// Setup creates the initial admin, protected by the one-time bootstrap
// secret. Disabled permanently once an admin exists.
func (s *Service) Setup(ctx context.Context, bootstrapSecret, username, password, requestID string) (*SessionPair, error) {
	needs, err := s.NeedsSetup(ctx)
	if err != nil {
		return nil, err
	}
	if !needs {
		return nil, domain.NewErr(403, "setup_complete", "initial setup has already been completed")
	}
	if s.bootstrapSecret == "" {
		return nil, domain.NewErr(403, "setup_disabled", "bootstrap secret is not configured on the server")
	}
	if subtleCompare(bootstrapSecret, s.bootstrapSecret) != 1 {
		return nil, domain.NewErr(403, "forbidden", "invalid bootstrap secret")
	}
	if !usernameRE.MatchString(username) {
		return nil, domain.NewErr(422, "validation", "invalid username")
	}
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return nil, err
	}
	u := &domain.User{ID: uuid.NewString(), Username: username, Role: domain.RoleAdmin, Active: true}
	if err := s.db.CreateUser(ctx, u, hash); err != nil {
		return nil, err
	}
	// Audit the bootstrap.
	_ = s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		return audit(ctx, tx, domain.Actor{Type: "user", ID: u.ID, Name: u.Username},
			requestID, "setup", "user", u.ID, nil, map[string]any{"username": u.Username, "role": u.Role})
	})
	// Seed the demo topology so the first sign-in isn't an empty graph.
	if s.seedDemo {
		s.SeedGraph(ctx, domain.Actor{Type: "user", ID: u.ID, Name: u.Username, Role: u.Role},
			requestID)
	}
	return s.newSession(ctx, u)
}

// Login authenticates by username+password and creates a session.
func (s *Service) Login(ctx context.Context, username, password string) (*SessionPair, error) {
	u, hash, err := s.db.GetUserByName(ctx, username)
	if err != nil || !u.Active || !auth.VerifyPassword(password, hash) {
		// Generic error to avoid user enumeration.
		return nil, domain.NewErr(401, "invalid_credentials", "invalid username or password")
	}
	return s.newSession(ctx, u)
}

func (s *Service) newSession(ctx context.Context, u *domain.User) (*SessionPair, error) {
	token := auth.NewToken(32)
	csrf := auth.NewToken(32)
	nowT := time.Now().UTC()
	sess := &sqlite.Session{
		ID:            auth.HashToken(token),
		UserID:        u.ID,
		CSRFTokenHash: auth.HashToken(csrf),
		CreatedAt:     nowT,
		ExpiresAt:     nowT.Add(s.absoluteTTL),
		IdleExpiresAt: nowT.Add(s.idleTTL),
	}
	if err := s.db.CreateSession(ctx, sess); err != nil {
		return nil, err
	}
	return &SessionPair{
		SessionToken: token, CSRFToken: csrf, User: u, ExpiresAt: sess.ExpiresAt,
	}, nil
}

// ResolveSession maps a session cookie token to an actor + session.
func (s *Service) ResolveSession(ctx context.Context, token string) (*domain.User, *sqlite.Session, error) {
	sess, err := s.db.GetValidSession(ctx, auth.HashToken(token), s.idleTTL)
	if err != nil {
		return nil, nil, err
	}
	u, err := s.db.GetUser(ctx, sess.UserID)
	if err != nil || !u.Active {
		return nil, nil, domain.ErrNotFound
	}
	return u, sess, nil
}

// CheckCSRF verifies the CSRF token bound to a session.
func CheckCSRF(sess *sqlite.Session, csrfToken string) bool {
	if sess == nil || csrfToken == "" {
		return false
	}
	return subtleCompare(auth.HashToken(csrfToken), sess.CSRFTokenHash) == 1
}

// Logout revokes the session.
func (s *Service) Logout(ctx context.Context, sess *sqlite.Session) error {
	if sess == nil {
		return nil
	}
	return s.db.RevokeSession(ctx, sess.ID)
}

// ChangePassword validates the current password and sets a new one,
// revoking other sessions.
func (s *Service) ChangePassword(ctx context.Context, actor domain.Actor, currentPW, newPW, requestID string) error {
	_, hash, err := s.db.GetUserWithHash(ctx, actor.ID)
	if err != nil {
		return err
	}
	if !auth.VerifyPassword(currentPW, hash) {
		return domain.NewErr(401, "invalid_credentials", "current password is incorrect")
	}
	if err := validatePassword(newPW); err != nil {
		return err
	}
	newHash, err := auth.HashPassword(newPW)
	if err != nil {
		return err
	}
	if err := s.db.SetUserPassword(ctx, actor.ID, newHash, false); err != nil {
		return err
	}
	_ = s.db.RevokeUserSessions(ctx, actor.ID)
	_ = s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		return audit(ctx, tx, actor, requestID, "password_change", "user", actor.ID, nil, nil)
	})
	return nil
}

// ---- Admin: users ----

func (s *Service) ListUsers(ctx context.Context, actor domain.Actor) ([]domain.User, error) {
	if actor.Role != domain.RoleAdmin || actor.Type != "user" {
		return nil, domain.NewErr(403, "forbidden", "admin session required")
	}
	return s.db.ListUsers(ctx)
}

func (s *Service) CreateUser(ctx context.Context, actor domain.Actor, username, password, role, requestID string) (*domain.User, error) {
	if actor.Role != domain.RoleAdmin || actor.Type != "user" {
		return nil, domain.NewErr(403, "forbidden", "admin session required")
	}
	if !usernameRE.MatchString(username) {
		return nil, domain.NewErr(422, "validation", "invalid username")
	}
	switch role {
	case domain.RoleAdmin, domain.RoleEditor, domain.RoleViewer:
	default:
		return nil, domain.NewErr(422, "validation", "role must be admin, editor or viewer")
	}
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return nil, err
	}
	u := &domain.User{
		ID: uuid.NewString(), Username: username, Role: role,
		Active: true, MustReset: true,
	}
	if err := s.db.CreateUser(ctx, u, hash); err != nil {
		return nil, err
	}
	_ = s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		return audit(ctx, tx, actor, requestID, "create", "user", u.ID, nil,
			map[string]any{"username": u.Username, "role": u.Role})
	})
	return u, nil
}

// UpdateUser patches role/active/username with last-admin protection.
func (s *Service) UpdateUser(ctx context.Context, actor domain.Actor, id string, in struct {
	Username *string `json:"username"`
	Role     *string `json:"role"`
	Active   *bool   `json:"active"`
}, requestID string) (*domain.User, error) {
	if actor.Role != domain.RoleAdmin || actor.Type != "user" {
		return nil, domain.NewErr(403, "forbidden", "admin session required")
	}
	u, err := s.db.GetUser(ctx, id)
	if err != nil {
		return nil, err
	}
	before := *u
	if in.Username != nil {
		if !usernameRE.MatchString(*in.Username) {
			return nil, domain.NewErr(422, "validation", "invalid username")
		}
		u.Username = *in.Username
	}
	if in.Role != nil {
		switch *in.Role {
		case domain.RoleAdmin, domain.RoleEditor, domain.RoleViewer:
			u.Role = *in.Role
		default:
			return nil, domain.NewErr(422, "validation", "invalid role")
		}
	}
	if in.Active != nil {
		u.Active = *in.Active
	}
	// Prevent removal or disabling of the last active admin.
	demoting := before.Role == domain.RoleAdmin && (u.Role != domain.RoleAdmin || !u.Active)
	if demoting {
		n, err := s.db.ActiveAdminCount(ctx)
		if err != nil {
			return nil, err
		}
		if n <= 1 {
			return nil, domain.NewErr(422, "last_admin",
				"cannot demote or disable the last active admin")
		}
	}
	if err := s.db.UpdateUser(ctx, u); err != nil {
		return nil, err
	}
	if !u.Active {
		_ = s.db.RevokeUserSessions(ctx, u.ID)
	}
	_ = s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		return audit(ctx, tx, actor, requestID, "update", "user", u.ID,
			map[string]any{"username": before.Username, "role": before.Role, "active": before.Active},
			map[string]any{"username": u.Username, "role": u.Role, "active": u.Active})
	})
	return u, nil
}

// ResetPassword sets a new password (admin-initiated) and forces reset.
func (s *Service) ResetPassword(ctx context.Context, actor domain.Actor, userID, newPW, requestID string) error {
	if actor.Role != domain.RoleAdmin || actor.Type != "user" {
		return domain.NewErr(403, "forbidden", "admin session required")
	}
	if err := validatePassword(newPW); err != nil {
		return err
	}
	if _, err := s.db.GetUser(ctx, userID); err != nil {
		return err
	}
	hash, err := auth.HashPassword(newPW)
	if err != nil {
		return err
	}
	if err := s.db.SetUserPassword(ctx, userID, hash, true); err != nil {
		return err
	}
	_ = s.db.RevokeUserSessions(ctx, userID)
	_ = s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		return audit(ctx, tx, actor, requestID, "password_reset", "user", userID, nil, nil)
	})
	return nil
}

// ---- API tokens ----

// CreatedToken carries the one-time secret.
type CreatedToken struct {
	Token  *domain.APIToken `json:"token"`
	Secret string           `json:"secret"` // shown exactly once
}

func (s *Service) ListAPITokens(ctx context.Context, actor domain.Actor) ([]domain.APIToken, error) {
	if actor.Role != domain.RoleAdmin || actor.Type != "user" {
		return nil, domain.NewErr(403, "forbidden", "admin session required")
	}
	return s.db.ListAPITokens(ctx)
}

func (s *Service) CreateAPIToken(ctx context.Context, actor domain.Actor, name string, scopes []string, expiresAt *time.Time, requestID string) (*CreatedToken, error) {
	if actor.Role != domain.RoleAdmin || actor.Type != "user" {
		return nil, domain.NewErr(403, "forbidden", "admin session required")
	}
	if name == "" || len(name) > 128 {
		return nil, domain.NewErr(422, "validation", "name is required (max 128 chars)")
	}
	if len(scopes) == 0 {
		scopes = []string{domain.ScopeRead}
	}
	for _, sc := range scopes {
		switch sc {
		case domain.ScopeRead, domain.ScopeWrite, domain.ScopeRetire, domain.ScopeAudit:
		default:
			return nil, domain.Errf(422, "validation", "unknown scope %q", sc)
		}
	}
	secret, prefix := auth.NewAPIToken()
	t := &domain.APIToken{
		ID: uuid.NewString(), Name: name, Prefix: prefix,
		Scopes: scopes, CreatedBy: actor.ID,
		CreatedAt: time.Now().UTC(), ExpiresAt: expiresAt,
	}
	if err := s.db.CreateAPIToken(ctx, t, auth.HashToken(secret)); err != nil {
		return nil, err
	}
	_ = s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		return audit(ctx, tx, actor, requestID, "create", "api_token", t.ID, nil,
			map[string]any{"name": t.Name, "prefix": t.Prefix, "scopes": t.Scopes})
	})
	return &CreatedToken{Token: t, Secret: secret}, nil
}

func (s *Service) RevokeAPIToken(ctx context.Context, actor domain.Actor, id, requestID string) error {
	if actor.Role != domain.RoleAdmin || actor.Type != "user" {
		return domain.NewErr(403, "forbidden", "admin session required")
	}
	if err := s.db.RevokeAPIToken(ctx, id); err != nil {
		return err
	}
	_ = s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		return audit(ctx, tx, actor, requestID, "revoke", "api_token", id, nil, nil)
	})
	return nil
}

// ResolveAPIToken maps a bearer token to an actor.
func (s *Service) ResolveAPIToken(ctx context.Context, token string) (domain.Actor, error) {
	t, err := s.db.GetAPITokenByHash(ctx, auth.HashToken(token))
	if err != nil {
		return domain.Actor{}, errors.New("invalid token")
	}
	return domain.Actor{Type: "token", ID: t.ID, Name: t.Name, Scopes: t.Scopes}, nil
}

// subtleCompare avoids importing crypto/subtle at call sites.
func subtleCompare(a, b string) int {
	if len(a) != len(b) {
		return 0
	}
	var v byte
	for i := 0; i < len(a); i++ {
		v |= a[i] ^ b[i]
	}
	if v == 0 {
		return 1
	}
	return 0
}
