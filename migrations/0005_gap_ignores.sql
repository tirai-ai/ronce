CREATE TABLE gap_ignores (
    resource_id TEXT NOT NULL REFERENCES resources(id),
    issue TEXT NOT NULL CHECK (issue IN ('missing_owner', 'unknown_status', 'missing_backup_documentation', 'stale_verification')),
    reason TEXT NOT NULL DEFAULT '',
    expires_at TEXT,
    actor_id TEXT NOT NULL,
    actor_type TEXT NOT NULL,
    actor_name TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (resource_id, issue)
);
