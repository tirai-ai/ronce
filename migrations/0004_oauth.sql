-- OAuth identities: external provider accounts linked to local users.
-- users.email enables link-by-verified-email and is optional for
-- password-only accounts. OAuth-only users keep password_hash = ''
-- (argon parsing fails on it, so password login stays impossible).

ALTER TABLE users ADD COLUMN email TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_users_email ON users(email) WHERE email <> '';

CREATE TABLE oauth_identities (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id),
    provider   TEXT NOT NULL,               -- e.g. 'google'
    subject    TEXT NOT NULL,               -- provider's stable account ID (OIDC sub)
    email      TEXT NOT NULL DEFAULT '',    -- email seen at link time
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (provider, subject)
);

CREATE INDEX idx_oauth_identities_user ON oauth_identities(user_id);
