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
        "RONCE_TOKEN": "rnct_..."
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
      "headers": { "Authorization": "Bearer rnct_..." }
    }
  }
}
```

Browser-sourced MCP clients additionally need their origin in the
server's `RONCE_ALLOWED_ORIGINS` (else `forbidden_origin`). No OAuth
discovery is supported — bearer tokens only.

## Tools

`search_resources`, `get_resource`, `list_relationships`,
`get_topology`, `get_dependencies`, `get_dependents`,
`get_blast_radius`, `create_resource`, `update_resource`,
`link_resources`, `update_relationship`, `unlink_resources`,
`retire_resource`, `get_audit_log`.

Conventions mirror the CLI:

- `search_resources` before `create_resource` — avoid duplicates.
- `update_*` requires `expected_version` (same If-Match semantics); on
  `version_conflict` re-read and retry.
- `create_resource` tags `source: "agent"`; human edits are `"manual"`.
- `get_blast_radius` reports *potential* impact — not a predicted outage.
- `retire_resource` / `unlink_resources` need the `retire` scope and are
  soft deletes; there is no hard delete.
