CREATE TABLE scratchpads (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    document TEXT NOT NULL CHECK (json_valid(document) AND json_type(document) = 'object'),
    source TEXT NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'agent', 'import')),
    created_by_actor_id TEXT NOT NULL DEFAULT '',
    created_by_actor_type TEXT NOT NULL DEFAULT '',
    created_by_actor_name TEXT NOT NULL DEFAULT '',
    version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    archived_at TEXT
);

CREATE INDEX idx_scratchpads_archived_updated_id
    ON scratchpads(archived_at, updated_at DESC, id DESC);
