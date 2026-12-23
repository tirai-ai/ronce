package service

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/tirai/ronce/internal/auth"
	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/internal/validate"
)

// SessionPair is returned on login/setup: the opaque session token for
// the cookie plus a CSRF token bound to the session.
type SessionPair struct {
	SessionToken string
	CSRFToken    string
	User         *domain.User
	ExpiresAt    time.Time
}

func validatePassword(pw string) error {
	if err := validate.Var("password", pw, "min=10,max=256"); err != nil {
		de := domain.AsErr(err)
		de.Code = "weak_password"
		return de
	}
	return nil
}

// NeedsSetup reports whether first-run setup is available.
func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	has, err := s.db.AdminExists(ctx)
	return !has, err
}

// Setup creates the initial admin, protected by the one-time bootstrap
// secret. Disabled permanently once an admin exists. seedDemo is the
// request's demo-import choice: nil means "no preference" (server
// config decides), false opts out — it can never enable seeding the
// operator disabled.
func (s *Service) Setup(ctx context.Context, bootstrapSecret, username, password string, seedDemo *bool, requestID string) (*SessionPair, error) {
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
	if err := validate.Var("username", username, "username"); err != nil {
		return nil, err
	}
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return nil, err
	}
	u := &domain.User{ID: uuid.NewString(), Username: username, Role: domain.RoleAdmin, Active: true}
	// The no-admin check and the insert must share one transaction:
	// the outer NeedsSetup read is a hint only — without the in-tx
	// recheck, two concurrent setups could both pass it and mint two
	// admins from a single-use secret.
	err = s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		n, err := sqlite.ActiveAdminCountTx(ctx, tx)
		if err != nil {
			return err
		}
		if n > 0 {
			return domain.NewErr(403, "setup_complete", "initial setup has already been completed")
		}
		if err := sqlite.CreateUserInTx(ctx, tx, u, hash); err != nil {
			return err
		}
		return audit(ctx, tx, domain.Actor{Type: "user", ID: u.ID, Name: u.Username},
			requestID, "setup", "user", u.ID, nil,
			map[string]any{"username": u.Username, "role": u.Role})
	})
	if err != nil {
		return nil, err
	}
	// Seed the demo topology so the first sign-in isn't an empty graph.
	if s.seedDemo && (seedDemo == nil || *seedDemo) {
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
// revoking all of the user's sessions (including the caller's).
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
	return s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		if err := sqlite.SetUserPasswordInTx(ctx, tx, actor.ID, newHash, false); err != nil {
			return err
		}
		if err := sqlite.RevokeUserSessionsInTx(ctx, tx, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, requestID, "password_change", "user", actor.ID, nil, nil)
	})
}

// ---- Admin: users ----

func (s *Service) ListUsers(ctx context.Context, actor domain.Actor) ([]domain.User, error) {
	if !actor.Can(domain.PermUsersManage) {
		return nil, domain.NewErr(403, "forbidden", "admin session required")
	}
	return s.db.ListUsers(ctx)
}

func (s *Service) CreateUser(ctx context.Context, actor domain.Actor, username, email, password, role, requestID string) (*domain.User, error) {
	if !actor.Can(domain.PermUsersManage) {
		return nil, domain.NewErr(403, "forbidden", "admin session required")
	}
	if err := validate.Var("username", username, "username"); err != nil {
		return nil, err
	}
	if err := validate.Var("email", email, "omitempty,email"); err != nil {
		return nil, err
	}
	if err := validate.Var("role", role, "oneof=admin editor viewer"); err != nil {
		return nil, err
	}
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return nil, err
	}
	u := &domain.User{
		ID: uuid.NewString(), Username: username, Email: email, Role: role,
		Active: true, MustReset: true,
	}
	err = s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		if err := sqlite.CreateUserInTx(ctx, tx, u, hash); err != nil {
			return err
		}
		return audit(ctx, tx, actor, requestID, "create", "user", u.ID, nil,
			map[string]any{"username": u.Username, "role": u.Role})
	})
	if err != nil {
		return nil, err
	}
	return u, nil
}

// UserInput is the PATCH payload for UpdateUser; nil fields are ignored.
type UserInput struct {
	Username *string `json:"username" validate:"omitempty,username"`
	Email    *string `json:"email"    validate:"omitempty,email"`
	Role     *string `json:"role"     validate:"omitempty,oneof=admin editor viewer"`
	Active   *bool   `json:"active"`
}

// UpdateUser patches role/active/username with last-admin protection.
// Read, guard, write, session revocation and audit share one
// transaction — the write pool is serialized, so no other admin can be
// demoted between the count and the update, and the mutation can never
// commit without its audit event or session cleanup.
func (s *Service) UpdateUser(ctx context.Context, actor domain.Actor, id string, in UserInput, requestID string) (*domain.User, error) {
	if !actor.Can(domain.PermUsersManage) {
		return nil, domain.NewErr(403, "forbidden", "admin session required")
	}
	if err := validate.Struct(in); err != nil {
		return nil, err
	}
	var u *domain.User
	err := s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		var err error
		u, err = sqlite.GetUserInTx(ctx, tx, id)
		if err != nil {
			return err
		}
		before := *u
		if in.Username != nil {
			u.Username = *in.Username
		}
		if in.Email != nil {
			u.Email = *in.Email
		}
		if in.Role != nil {
			u.Role = *in.Role
		}
		if in.Active != nil {
			u.Active = *in.Active
		}
		// Prevent removal or disabling of the last active admin. The
		// guard only applies when the update actually removes an active
		// admin: editing an already-inactive admin cannot reduce the
		// active count (they are not part of it). The count is read
		// inside this tx: two concurrent demotions serialize on the
		// single write connection, so the second one observes the
		// first's commit and is rejected.
		demoting := before.Role == domain.RoleAdmin && before.Active &&
			(u.Role != domain.RoleAdmin || !u.Active)
		if demoting {
			n, err := sqlite.ActiveAdminCountTx(ctx, tx)
			if err != nil {
				return err
			}
			if n <= 1 {
				return domain.NewErr(422, "last_admin",
					"cannot demote or disable the last active admin")
			}
		}
		if err := sqlite.UpdateUserInTx(ctx, tx, u); err != nil {
			return err
		}
		if !u.Active {
			if err := sqlite.RevokeUserSessionsInTx(ctx, tx, u.ID); err != nil {
				return err
			}
		}
		return audit(ctx, tx, actor, requestID, "update", "user", u.ID,
			map[string]any{"username": before.Username, "role": before.Role, "active": before.Active},
			map[string]any{"username": u.Username, "role": u.Role, "active": u.Active})
	})
	if err != nil {
		return nil, err
	}
	return u, nil
}

// ResetPassword sets a new password (admin-initiated) and forces reset.
func (s *Service) ResetPassword(ctx context.Context, actor domain.Actor, userID, newPW, requestID string) error {
	if !actor.Can(domain.PermUsersManage) {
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
	return s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		if err := sqlite.SetUserPasswordInTx(ctx, tx, userID, hash, true); err != nil {
			return err
		}
		if err := sqlite.RevokeUserSessionsInTx(ctx, tx, userID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, requestID, "password_reset", "user", userID, nil, nil)
	})
}

// ---- API tokens ----

// CreatedToken carries the one-time secret.
type CreatedToken struct {
	Token  *domain.APIToken `json:"token"`
	Secret string           `json:"secret"` // shown exactly once
}

func (s *Service) ListAPITokens(ctx context.Context, actor domain.Actor) ([]domain.APIToken, error) {
	if !actor.Can(domain.PermTokensManage) {
		return nil, domain.NewErr(403, "forbidden", "admin session required")
	}
	return s.db.ListAPITokens(ctx)
}

func (s *Service) CreateAPIToken(ctx context.Context, actor domain.Actor, name string, scopes []string, expiresAt *time.Time, requestID string) (*CreatedToken, error) {
	if !actor.Can(domain.PermTokensManage) {
		return nil, domain.NewErr(403, "forbidden", "admin session required")
	}
	if err := validate.Var("name", name, "required,max=128"); err != nil {
		return nil, err
	}
	if len(scopes) == 0 {
		scopes = []string{domain.ScopeRead}
	}
	if err := validate.Var("scopes", scopes, "dive,oneof=read write retire audit scratchpad_read scratchpad_write"); err != nil {
		return nil, err
	}
	secret, prefix := auth.NewAPIToken()
	t := &domain.APIToken{
		ID: uuid.NewString(), Name: name, Prefix: prefix,
		Scopes: scopes, CreatedBy: actor.ID,
		CreatedAt: time.Now().UTC(), ExpiresAt: expiresAt,
	}
	err := s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		if err := sqlite.CreateAPITokenInTx(ctx, tx, t, auth.HashToken(secret)); err != nil {
			return err
		}
		return audit(ctx, tx, actor, requestID, "create", "api_token", t.ID, nil,
			map[string]any{"name": t.Name, "prefix": t.Prefix, "scopes": t.Scopes})
	})
	if err != nil {
		return nil, err
	}
	return &CreatedToken{Token: t, Secret: secret}, nil
}

func (s *Service) RevokeAPIToken(ctx context.Context, actor domain.Actor, id, requestID string) error {
	if !actor.Can(domain.PermTokensManage) {
		return domain.NewErr(403, "forbidden", "admin session required")
	}
	return s.db.InWriteTx(ctx, func(tx *sql.Tx) error {
		if err := sqlite.RevokeAPITokenInTx(ctx, tx, id); err != nil {
			return err
		}
		return audit(ctx, tx, actor, requestID, "revoke", "api_token", id, nil, nil)
	})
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
