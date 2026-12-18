package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/tirai/ronce/internal/domain"
)

// ---- Users ----

func scanUser(row interface{ Scan(...any) error }) (*domain.User, error) {
	var u domain.User
	var active, mustReset int
	var createdAt, updatedAt string
	err := row.Scan(&u.ID, &u.Username, &u.Email, &u.Role, &active, &mustReset,
		&createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	u.Active = active == 1
	u.MustReset = mustReset == 1
	u.CreatedAt, _ = parseTime(createdAt)
	u.UpdatedAt, _ = parseTime(updatedAt)
	return &u, nil
}

const userCols = `id, username, email, role, active, must_reset_password, created_at, updated_at`

// scanUserWithHash scans userCols + password_hash (credential checks).
func scanUserWithHash(row interface{ Scan(...any) error }) (*domain.User, string, error) {
	var u domain.User
	var hash string
	var active, mustReset int
	var createdAt, updatedAt string
	err := row.Scan(&u.ID, &u.Username, &u.Email, &u.Role, &active, &mustReset,
		&createdAt, &updatedAt, &hash)
	if err == sql.ErrNoRows {
		return nil, "", domain.ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	u.Active = active == 1
	u.MustReset = mustReset == 1
	u.CreatedAt, _ = parseTime(createdAt)
	u.UpdatedAt, _ = parseTime(updatedAt)
	return &u, hash, nil
}

func (db *DB) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := db.Read.QueryContext(ctx,
		`SELECT `+userCols+` FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (db *DB) GetUser(ctx context.Context, id string) (*domain.User, error) {
	row := db.Read.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users WHERE id = ?`, id)
	u, err := scanUser(row)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	return u, err
}

func (db *DB) GetUserByName(ctx context.Context, username string) (*domain.User, string, error) {
	row := db.Read.QueryRowContext(ctx,
		`SELECT `+userCols+`, password_hash FROM users WHERE username = ?`, username)
	return scanUserWithHash(row)
}

// GetUserByEmail finds a user by email (case-insensitive) for OAuth
// account linking. Empty-email rows never match.
func (db *DB) GetUserByEmail(ctx context.Context, email string) (*domain.User, error) {
	row := db.Read.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users WHERE email = ? COLLATE NOCASE AND email <> ''`, email)
	u, err := scanUser(row)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	return u, err
}

// GetUserByEmailInTx is the in-transaction variant for link/provision.
func GetUserByEmailInTx(ctx context.Context, tx *sql.Tx, email string) (*domain.User, error) {
	row := tx.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users WHERE email = ? COLLATE NOCASE AND email <> ''`, email)
	u, err := scanUser(row)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	return u, err
}

// GetUserWithHash returns user + password hash for credential checks.
func (db *DB) GetUserWithHash(ctx context.Context, id string) (*domain.User, string, error) {
	row := db.Read.QueryRowContext(ctx,
		`SELECT `+userCols+`, password_hash FROM users WHERE id = ?`, id)
	return scanUserWithHash(row)
}

// GetUserPasswordHashInTx returns user + hash inside a tx.
func GetUserPasswordHashInTx(ctx context.Context, tx *sql.Tx, id string) (*domain.User, string, error) {
	row := tx.QueryRowContext(ctx,
		`SELECT `+userCols+`, password_hash FROM users WHERE id = ?`, id)
	return scanUserWithHash(row)
}

// GetUserInTx returns one user inside tx for read-modify-write.
func GetUserInTx(ctx context.Context, tx *sql.Tx, id string) (*domain.User, error) {
	row := tx.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users WHERE id = ?`, id)
	u, err := scanUser(row)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	return u, err
}

// AdminExists reports whether any active admin user exists.
func (db *DB) AdminExists(ctx context.Context) (bool, error) {
	n, err := db.ActiveAdminCount(ctx)
	return n > 0, err
}

// ActiveAdminCount counts active admins (to protect the last admin).
func (db *DB) ActiveAdminCount(ctx context.Context) (int, error) {
	var n int
	err := db.Read.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE role='admin' AND active=1`).Scan(&n)
	return n, err
}

// ActiveAdminCountTx is the in-transaction variant. The last-admin
// guard is only correct when the count is read inside the mutation's
// transaction — otherwise two concurrent demotions can each see a
// count of 2 and drain the system to zero admins.
func ActiveAdminCountTx(ctx context.Context, tx *sql.Tx) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE role='admin' AND active=1`).Scan(&n)
	return n, err
}

func (db *DB) CreateUser(ctx context.Context, u *domain.User, passwordHash string) error {
	return db.inWriteTx(ctx, func(tx *sql.Tx) error {
		return CreateUserInTx(ctx, tx, u, passwordHash)
	})
}

// CreateUserInTx inserts a user inside tx. OAuth-only users pass an
// empty passwordHash — argon parsing rejects it, so password login is
// impossible until an admin sets one.
func CreateUserInTx(ctx context.Context, tx *sql.Tx, u *domain.User, passwordHash string) error {
	ts := now()
	_, err := tx.ExecContext(ctx, `INSERT INTO users
		(id, username, email, password_hash, role, active, must_reset_password, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		u.ID, u.Username, u.Email, passwordHash, u.Role, boolToInt(u.Active),
		boolToInt(u.MustReset), ts, ts)
	if isUniqueViolation(err) {
		return domain.NewErr(409, "conflict", "username already exists")
	}
	if err == nil {
		u.CreatedAt, u.UpdatedAt = mustParse(ts), mustParse(ts)
	}
	return err
}

func (db *DB) UpdateUser(ctx context.Context, u *domain.User) error {
	return db.inWriteTx(ctx, func(tx *sql.Tx) error {
		return UpdateUserInTx(ctx, tx, u)
	})
}

// UpdateUserInTx writes a merged user row inside tx.
func UpdateUserInTx(ctx context.Context, tx *sql.Tx, u *domain.User) error {
	res, err := tx.ExecContext(ctx, `UPDATE users SET
		username=?, email=?, role=?, active=?, must_reset_password=?, updated_at=?
		WHERE id=?`,
		u.Username, u.Email, u.Role, boolToInt(u.Active), boolToInt(u.MustReset), now(), u.ID)
	if isUniqueViolation(err) {
		return domain.NewErr(409, "conflict", "username already exists")
	}
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// SetUserPassword updates a password hash and optionally forces reset.
func (db *DB) SetUserPassword(ctx context.Context, id, hash string, mustReset bool) error {
	return db.inWriteTx(ctx, func(tx *sql.Tx) error {
		return SetUserPasswordInTx(ctx, tx, id, hash, mustReset)
	})
}

// SetUserPasswordInTx is the in-transaction variant.
func SetUserPasswordInTx(ctx context.Context, tx *sql.Tx, id, hash string, mustReset bool) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE users SET password_hash=?, must_reset_password=?, updated_at=? WHERE id=?`,
		hash, boolToInt(mustReset), now(), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// RevokeUserSessions invalidates all sessions for a user (e.g. after
// password change or disable).
func (db *DB) RevokeUserSessions(ctx context.Context, userID string) error {
	return db.inWriteTx(ctx, func(tx *sql.Tx) error {
		return RevokeUserSessionsInTx(ctx, tx, userID)
	})
}

// RevokeUserSessionsInTx is the in-transaction variant so revocation
// commits atomically with the change that triggered it.
func RevokeUserSessionsInTx(ctx context.Context, tx *sql.Tx, userID string) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE sessions SET revoked_at=? WHERE user_id=? AND revoked_at IS NULL`, now(), userID)
	return err
}

// ---- OAuth identities ----

// UsernameExistsInTx reports whether a username is taken (users.username
// is UNIQUE COLLATE NOCASE, so plain = matches case-insensitively).
func UsernameExistsInTx(ctx context.Context, tx *sql.Tx, username string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE username=?`, username).Scan(&n)
	return n > 0, err
}

// GetOAuthUserIDInTx resolves a provider identity to a local user ID.
func GetOAuthUserIDInTx(ctx context.Context, tx *sql.Tx, provider, subject string) (string, error) {
	var userID string
	err := tx.QueryRowContext(ctx,
		`SELECT user_id FROM oauth_identities WHERE provider=? AND subject=?`,
		provider, subject).Scan(&userID)
	if err == sql.ErrNoRows {
		return "", domain.ErrNotFound
	}
	return userID, err
}

// CreateOAuthIdentityInTx links a provider identity to a user.
func CreateOAuthIdentityInTx(ctx context.Context, tx *sql.Tx, id, userID, provider, subject, email string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO oauth_identities
		(id, user_id, provider, subject, email) VALUES (?,?,?,?,?)`,
		id, userID, provider, subject, email)
	if isUniqueViolation(err) {
		return domain.NewErr(409, "conflict", "identity already linked")
	}
	return err
}

// ListOAuthProviders returns provider names linked to a user.
func (db *DB) ListOAuthProviders(ctx context.Context, userID string) ([]string, error) {
	rows, err := db.Read.QueryContext(ctx,
		`SELECT provider FROM oauth_identities WHERE user_id=? ORDER BY provider`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ---- Sessions ----

// Session is the stored session record; the cookie carries only the
// opaque token whose sha256 is ID.
type Session struct {
	ID            string
	UserID        string
	CSRFTokenHash string
	CreatedAt     time.Time
	ExpiresAt     time.Time
	IdleExpiresAt time.Time
	RevokedAt     *time.Time
}

func (db *DB) CreateSession(ctx context.Context, s *Session) error {
	_, err := db.Write.ExecContext(ctx, `INSERT INTO sessions
		(id, user_id, csrf_token_hash, created_at, expires_at, idle_expires_at, ip, user_agent)
		VALUES (?,?,?,?,?,?,?,?)`,
		s.ID, s.UserID, s.CSRFTokenHash, formatTime(s.CreatedAt),
		formatTime(s.ExpiresAt), formatTime(s.IdleExpiresAt), "", "")
	return err
}

// GetValidSession returns an active session and slides its idle expiry.
func (db *DB) GetValidSession(ctx context.Context, id string, idleTTL time.Duration) (*Session, error) {
	var s Session
	var createdAt, expiresAt, idleAt string
	var revokedAt sql.NullString
	err := db.Read.QueryRowContext(ctx,
		`SELECT id, user_id, csrf_token_hash, created_at, expires_at, idle_expires_at, revoked_at
		 FROM sessions WHERE id = ?`, id).
		Scan(&s.ID, &s.UserID, &s.CSRFTokenHash, &createdAt, &expiresAt, &idleAt, &revokedAt)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.CreatedAt, _ = parseTime(createdAt)
	s.ExpiresAt, _ = parseTime(expiresAt)
	s.IdleExpiresAt, _ = parseTime(idleAt)
	if revokedAt.Valid {
		t, _ := parseTime(revokedAt.String)
		s.RevokedAt = &t
	}
	nowT := time.Now().UTC()
	if s.RevokedAt != nil || nowT.After(s.ExpiresAt) || nowT.After(s.IdleExpiresAt) {
		return nil, domain.ErrNotFound
	}
	// Slide the idle window.
	newIdle := nowT.Add(idleTTL)
	if newIdle.After(s.ExpiresAt) {
		newIdle = s.ExpiresAt
	}
	if _, err := db.Write.ExecContext(ctx,
		`UPDATE sessions SET idle_expires_at=? WHERE id=?`, formatTime(newIdle), id); err != nil {
		return nil, err
	}
	s.IdleExpiresAt = newIdle
	return &s, nil
}

func (db *DB) RevokeSession(ctx context.Context, id string) error {
	_, err := db.Write.ExecContext(ctx,
		`UPDATE sessions SET revoked_at=? WHERE id=? AND revoked_at IS NULL`, now(), id)
	return err
}

// ---- API tokens ----

func scanToken(row interface{ Scan(...any) error }) (*domain.APIToken, error) {
	var t domain.APIToken
	var scopes, createdAt string
	var lastUsed, expiresAt, revokedAt sql.NullString
	var createdBy sql.NullString
	err := row.Scan(&t.ID, &t.Name, &t.Prefix, &t.TokenHash, &scopes,
		&createdBy, &createdAt, &lastUsed, &expiresAt, &revokedAt)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(scopes), &t.Scopes)
	t.CreatedAt, _ = parseTime(createdAt)
	if createdBy.Valid {
		t.CreatedBy = createdBy.String
	}
	t.LastUsedAt, _ = parseTimePtr(lastUsed)
	t.ExpiresAt, _ = parseTimePtr(expiresAt)
	t.RevokedAt, _ = parseTimePtr(revokedAt)
	return &t, nil
}

// TokenHash is stored internally; extend APIToken with it via this struct.
func (db *DB) ListAPITokens(ctx context.Context) ([]domain.APIToken, error) {
	rows, err := db.Read.QueryContext(ctx,
		`SELECT id, name, prefix, token_hash, scopes, created_by, created_at,
		        last_used_at, expires_at, revoked_at
		 FROM api_tokens ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.APIToken{}
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// GetAPITokenByHash resolves a bearer token hash to a live token.
func (db *DB) GetAPITokenByHash(ctx context.Context, hash string) (*domain.APIToken, error) {
	row := db.Read.QueryRowContext(ctx,
		`SELECT id, name, prefix, token_hash, scopes, created_by, created_at,
		        last_used_at, expires_at, revoked_at
		 FROM api_tokens WHERE token_hash = ?`, hash)
	t, err := scanToken(row)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	nowT := time.Now().UTC()
	if t.RevokedAt != nil {
		return nil, domain.ErrNotFound
	}
	if t.ExpiresAt != nil && nowT.After(*t.ExpiresAt) {
		return nil, domain.ErrNotFound
	}
	// Best-effort last_used update; ignore errors.
	_, _ = db.Write.ExecContext(ctx,
		`UPDATE api_tokens SET last_used_at=? WHERE id=?`, formatTime(nowT), t.ID)
	return t, nil
}

func (db *DB) CreateAPIToken(ctx context.Context, t *domain.APIToken, tokenHash string) error {
	return db.inWriteTx(ctx, func(tx *sql.Tx) error {
		return CreateAPITokenInTx(ctx, tx, t, tokenHash)
	})
}

// CreateAPITokenInTx inserts a token inside tx.
func CreateAPITokenInTx(ctx context.Context, tx *sql.Tx, t *domain.APIToken, tokenHash string) error {
	scopes, _ := json.Marshal(t.Scopes)
	var expiresAt sql.NullString
	if t.ExpiresAt != nil {
		expiresAt = sql.NullString{String: formatTime(*t.ExpiresAt), Valid: true}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO api_tokens
		(id, name, prefix, token_hash, scopes, created_by, created_at, expires_at)
		VALUES (?,?,?,?,?,?,?,?)`,
		t.ID, t.Name, t.Prefix, tokenHash, string(scopes), t.CreatedBy,
		formatTime(t.CreatedAt), expiresAt)
	return err
}

func (db *DB) RevokeAPIToken(ctx context.Context, id string) error {
	return db.inWriteTx(ctx, func(tx *sql.Tx) error {
		return RevokeAPITokenInTx(ctx, tx, id)
	})
}

// RevokeAPITokenInTx is the in-transaction variant.
func RevokeAPITokenInTx(ctx context.Context, tx *sql.Tx, id string) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE api_tokens SET revoked_at=? WHERE id=? AND revoked_at IS NULL`, now(), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
