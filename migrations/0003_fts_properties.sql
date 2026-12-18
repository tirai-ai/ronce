-- Rebuild resources_fts to also index the properties JSON so IP addresses,
-- CIDRs and other property values are searchable (prefix included).
DROP TRIGGER IF EXISTS resources_fts_ai;
DROP TRIGGER IF EXISTS resources_fts_ad;
DROP TRIGGER IF EXISTS resources_fts_au;
DROP TABLE IF EXISTS resources_fts;

CREATE VIRTUAL TABLE resources_fts USING fts5(
    name, description, owner, tags, properties,
    content = 'resources', content_rowid = 'rowid'
);

INSERT INTO resources_fts(rowid, name, description, owner, tags, properties)
SELECT rowid, name, description, owner, tags, properties FROM resources;

CREATE TRIGGER resources_fts_ai AFTER INSERT ON resources BEGIN
    INSERT INTO resources_fts(rowid, name, description, owner, tags, properties)
    VALUES (new.rowid, new.name, new.description, new.owner, new.tags, new.properties);
END;

CREATE TRIGGER resources_fts_ad AFTER DELETE ON resources BEGIN
    INSERT INTO resources_fts(resources_fts, rowid, name, description, owner, tags, properties)
    VALUES ('delete', old.rowid, old.name, old.description, old.owner, old.tags, old.properties);
END;

CREATE TRIGGER resources_fts_au AFTER UPDATE ON resources BEGIN
    INSERT INTO resources_fts(resources_fts, rowid, name, description, owner, tags, properties)
    VALUES ('delete', old.rowid, old.name, old.description, old.owner, old.tags, old.properties);
    INSERT INTO resources_fts(rowid, name, description, owner, tags, properties)
    VALUES (new.rowid, new.name, new.description, new.owner, new.tags, new.properties);
END;
