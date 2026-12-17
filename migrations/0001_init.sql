-- Ronce schema v1
-- All timestamps are RFC3339 UTC strings. JSON columns are validated by CHECK constraints.

CREATE TABLE schema_migrations (
    version    INTEGER PRIMARY KEY,
    applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE resource_kinds (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    built_in    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE relationship_kinds (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    built_in    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE resources (
    id          TEXT PRIMARY KEY,
    kind        TEXT NOT NULL REFERENCES resource_kinds(name),
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    environment TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'unknown',
    owner       TEXT NOT NULL DEFAULT '',
    criticality TEXT NOT NULL DEFAULT '',
    tags        TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tags) AND json_type(tags) = 'array'),
    properties  TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(properties) AND json_type(properties) = 'object'),
    source      TEXT NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'agent', 'import')),
    verified_at TEXT,
    version     INTEGER NOT NULL DEFAULT 1,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    deleted_at  TEXT
);

CREATE INDEX idx_resources_kind ON resources(kind) WHERE deleted_at IS NULL;
CREATE INDEX idx_resources_environment ON resources(environment) WHERE deleted_at IS NULL;
CREATE INDEX idx_resources_status ON resources(status) WHERE deleted_at IS NULL;
CREATE INDEX idx_resources_owner ON resources(owner) WHERE deleted_at IS NULL;
CREATE INDEX idx_resources_created_id ON resources(created_at, id);

CREATE TABLE relationships (
    id         TEXT PRIMARY KEY,
    source_id  TEXT NOT NULL REFERENCES resources(id),
    target_id  TEXT NOT NULL REFERENCES resources(id),
    kind       TEXT NOT NULL REFERENCES relationship_kinds(name),
    properties TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(properties) AND json_type(properties) = 'object'),
    source     TEXT NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'agent', 'import')),
    version    INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    deleted_at TEXT
);

-- Uniqueness of active (source, target, kind) edges.
CREATE UNIQUE INDEX uq_relationships_active ON relationships(source_id, target_id, kind)
    WHERE deleted_at IS NULL;
CREATE INDEX idx_relationships_source ON relationships(source_id) WHERE deleted_at IS NULL;
CREATE INDEX idx_relationships_target ON relationships(target_id) WHERE deleted_at IS NULL;
CREATE INDEX idx_relationships_kind ON relationships(kind) WHERE deleted_at IS NULL;

CREATE TABLE users (
    id                  TEXT PRIMARY KEY,
    username            TEXT NOT NULL UNIQUE COLLATE NOCASE,
    password_hash       TEXT NOT NULL,
    role                TEXT NOT NULL CHECK (role IN ('admin', 'editor', 'viewer')),
    active              INTEGER NOT NULL DEFAULT 1,
    must_reset_password INTEGER NOT NULL DEFAULT 0,
    created_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE sessions (
    id              TEXT PRIMARY KEY, -- sha256 hex of opaque session token
    user_id         TEXT NOT NULL REFERENCES users(id),
    csrf_token_hash TEXT NOT NULL,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    expires_at      TEXT NOT NULL, -- absolute expiry
    idle_expires_at TEXT NOT NULL, -- sliding idle expiry
    revoked_at      TEXT,
    ip              TEXT NOT NULL DEFAULT '',
    user_agent      TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_sessions_user ON sessions(user_id);

CREATE TABLE api_tokens (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    prefix       TEXT NOT NULL, -- non-secret identifying prefix
    token_hash   TEXT NOT NULL UNIQUE, -- sha256 hex of token
    scopes       TEXT NOT NULL DEFAULT '["read"]' CHECK (json_valid(scopes) AND json_type(scopes) = 'array'),
    created_by   TEXT REFERENCES users(id),
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    last_used_at TEXT,
    expires_at   TEXT,
    revoked_at   TEXT
);

CREATE INDEX idx_api_tokens_hash ON api_tokens(token_hash);

CREATE TABLE audit_events (
    id          TEXT PRIMARY KEY,
    actor_id    TEXT NOT NULL,
    actor_type  TEXT NOT NULL CHECK (actor_type IN ('user', 'token', 'system')),
    actor_name  TEXT NOT NULL DEFAULT '',
    action      TEXT NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    request_id  TEXT NOT NULL DEFAULT '',
    before      TEXT CHECK (before IS NULL OR json_valid(before)),
    after       TEXT CHECK (after IS NULL OR json_valid(after)),
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX idx_audit_entity ON audit_events(entity_type, entity_id);
CREATE INDEX idx_audit_created ON audit_events(created_at, id);
CREATE INDEX idx_audit_actor ON audit_events(actor_id);

CREATE TABLE idempotency_keys (
    key          TEXT NOT NULL,
    actor_id     TEXT NOT NULL,
    endpoint     TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    status_code  INTEGER NOT NULL,
    response     TEXT NOT NULL,
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (key, actor_id, endpoint)
);

-- Full-text search over human-facing fields, maintained transactionally.
CREATE VIRTUAL TABLE resources_fts USING fts5(
    name, description, owner, tags,
    content = 'resources', content_rowid = 'rowid'
);

CREATE TRIGGER resources_fts_ai AFTER INSERT ON resources BEGIN
    INSERT INTO resources_fts(rowid, name, description, owner, tags)
    VALUES (new.rowid, new.name, new.description, new.owner, new.tags);
END;

CREATE TRIGGER resources_fts_ad AFTER DELETE ON resources BEGIN
    INSERT INTO resources_fts(resources_fts, rowid, name, description, owner, tags)
    VALUES ('delete', old.rowid, old.name, old.description, old.owner, old.tags);
END;

CREATE TRIGGER resources_fts_au AFTER UPDATE ON resources BEGIN
    INSERT INTO resources_fts(resources_fts, rowid, name, description, owner, tags)
    VALUES ('delete', old.rowid, old.name, old.description, old.owner, old.tags);
    INSERT INTO resources_fts(rowid, name, description, owner, tags)
    VALUES (new.rowid, new.name, new.description, new.owner, new.tags);
END;

-- Built-in resource kinds (spec §5).
INSERT INTO resource_kinds (id, name, description, built_in) VALUES
    ('rk_provider', 'provider', 'Cloud or infrastructure provider', 1),
    ('rk_region', 'region', 'Provider region or geographic area', 1),
    ('rk_site', 'site', 'Physical site or datacenter', 1),
    ('rk_network', 'network', 'Network or VPC', 1),
    ('rk_subnet', 'subnet', 'Subnetwork', 1),
    ('rk_server', 'server', 'Physical or virtual server', 1),
    ('rk_vm', 'vm', 'Virtual machine', 1),
    ('rk_cluster', 'cluster', 'Cluster of hosts or workloads', 1),
    ('rk_container', 'container', 'Container workload', 1),
    ('rk_application', 'application', 'Application', 1),
    ('rk_service', 'service', 'Service or workload', 1),
    ('rk_database', 'database', 'Database', 1),
    ('rk_load_balancer', 'load_balancer', 'Load balancer', 1),
    ('rk_dns_record', 'dns_record', 'DNS record', 1),
    ('rk_storage', 'storage', 'Storage volume or bucket', 1),
    ('rk_backup', 'backup', 'Backup target or job', 1),
    ('rk_firewall', 'firewall', 'Firewall or security group', 1);

-- Built-in relationship kinds (spec §5).
INSERT INTO relationship_kinds (id, name, description, built_in) VALUES
    ('lk_contains', 'contains', 'Logical or physical containment (acyclic)', 1),
    ('lk_hosts', 'hosts', 'Workload runs on host', 1),
    ('lk_depends_on', 'depends_on', 'Consumer requires dependency', 1),
    ('lk_connects_to', 'connects_to', 'Documented connectivity', 1),
    ('lk_backs_up_to', 'backs_up_to', 'Backup destination', 1),
    ('lk_replicates_to', 'replicates_to', 'Replication target', 1),
    ('lk_routes_to', 'routes_to', 'Routing relationship', 1);
