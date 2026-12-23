# Ronce over MCP

Two transports expose the same tool set with identical authorization
and audit — prefer whichever the agent host speaks.

## stdio bridge: `ronce mcp`

For hosts that only speak MCP over stdio. The CLI runs the tool set
locally and forwards each call to `$RONCE_URL` with `$RONCE_TOKEN`:

```json
{
  "mcpServers": {
    "ronce": {
      "command": "ronce",
      "args": ["mcp"],
      "env": {
        "RONCE_URL": "https://ronce.example.com",
        "RONCE_TOKEN": "rnc_..."
      }
    }
  }
}
```

## Streamable HTTP

For hosts that speak MCP over HTTP (Claude Code / mcp-remote style):

```json
{
  "mcpServers": {
    "ronce": {
      "type": "http",
      "url": "https://ronce.example.com/mcp",
      "headers": { "Authorization": "Bearer rnc_..." }
    }
  }
}
```

Browser-sourced MCP clients additionally need their origin in the
server's `RONCE_ALLOWED_ORIGINS` (else `forbidden_origin`). No OAuth
discovery is supported — bearer tokens only.

## Tools

`search_resources`, `get_resource`, `list_relationships`,
`get_relationship`, `get_topology`, `get_neighbors`,
`get_dependencies`, `get_dependents`, `get_blast_radius`,
`get_documentation_gaps`, `ignore_documentation_gap`, `restore_documentation_gap`, `get_dashboard`,
`list_resource_kinds`, `list_relationship_kinds`, `list_edge_rules`,
`create_resource`, `update_resource`, `verify_resource`,
`link_resources`, `update_relationship`, `unlink_resources`,
`retire_resource`, `export_graph`, `validate_import`, `import_graph`,
`get_audit_log`, `list_scratchpads`, `get_scratchpad`,
`validate_scratchpad`, `create_scratchpad`, `update_scratchpad`,
`archive_scratchpad`, `unarchive_scratchpad`.

Conventions mirror the CLI:

- `search_resources` before `create_resource` — avoid duplicates.
- `update_*` requires `expected_version` (same If-Match semantics); on
  `version_conflict` re-read and retry.
- `create_resource` tags `source: "agent"`; human edits are `"manual"`.
- `create_resource`/`update_resource` take every resource field —
  `kind` (re-type checks incident edges), `name`, `description`,
  `environment`, `status`, `owner`, `criticality`, `tags`,
  `properties`, `verified_at` (RFC3339 or `"now"`). Relationship
  endpoints and kind are immutable: unlink + link to change them.
- `verify_resource` is the one-call "mark verified" (sets
  `verified_at` to now); pair it with `get_documentation_gaps` to find
  stale resources.
- `ignore_documentation_gap` takes `id` and `issue`, with optional
  `reason` and `expires_at` (future RFC3339 timestamp; omit for permanent).
  Use `get_documentation_gaps` with `include_ignored: true` to inspect
  exceptions. `restore_documentation_gap` takes `id` and `issue` and
  re-enables the check. Both mutations require the write scope.
- `create_resource`, `import_graph` and `create_scratchpad` accept
  `idempotency_key`.
- Scratchpads are visual drafts only, never inventory writes. Always call
  `validate_scratchpad` before `create_scratchpad`/`update_scratchpad`;
  updates replace the complete document. `layout.pins` is server-owned
  human presentation state and is rejected in agent input — see
  [scratchpads.md](scratchpads.md).
- `get_blast_radius` reports *potential* impact — not a predicted outage.
- `retire_resource` / `unlink_resources` need the `retire` scope and are
  soft deletes; there is no hard delete.
