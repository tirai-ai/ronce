# Agent integration

Agents authenticate with static bearer tokens — never passwords, never
interactive login. Create tokens in **Settings → API Tokens**: the
secret is displayed once; only its hash and a non-secret prefix are
stored.

Scopes (least privilege — default to `read` only):

| Scope | Allows |
|---|---|
| `read` | search/get/list, topology, analysis |
| `write` | create + update resources and relationships |
| `retire` | retire resources, delete relationships |
| `audit` | read the audit log |

Scopes resolve to a static permission matrix (`read`→`graph:read`,
`write`→+`graph:write`, `retire`→+`graph:retire`, `audit`→+`audit:read`)
enforced server-side via `actor.Can(perm)`; `users:manage` and
`tokens:manage` exist only for admin browser sessions. `GET /auth/me`
returns the caller's resolved `permissions`.

## REST

```sh
export RONCE_URL=https://ronce.example.com   # or http://localhost:8080
export RONCE_TOKEN=rnct_...

curl -H "Authorization: Bearer $RONCE_TOKEN" \
     "$RONCE_URL/api/v1/resources?kind=server"
```

Mutations take an `If-Match` version header for optimistic concurrency —
`412` means re-read and retry. Creates accept `Idempotency-Key` for safe
retries. Errors carry a machine-readable `code` (`version_conflict`,
`idempotency_conflict`, `forbidden`, `not_found`, …).

## MCP (Streamable HTTP)

Endpoint: `POST $RONCE_URL/mcp` with `Authorization: Bearer $RONCE_TOKEN`.
Browser-sourced clients need their origin in `RONCE_ALLOWED_ORIGINS`
on the server. No OAuth discovery is supported in MVP.

Example client config (Claude Code / mcp-remote style):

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

## CLI (`ronce`)

Environment-configured, JSON-first — safe to pipe:

```sh
export RONCE_URL=http://localhost:8080
export RONCE_TOKEN=rnct_...

ronce resource list --kind server -o json
ronce resource get <id>
echo '{"kind":"server","name":"web-01"}' | ronce resource create --idempotency-key "$(uuidgen)"
ronce relationship create --from <host-id> --to <app-id> --kind hosts
ronce topology --root <id> --depth 2
ronce impact <id> --include-contains
ronce export > graph.json
ronce import graph.json --dry-run
ronce import graph.json --skip-conflicts
```

### MCP stdio bridge

For agents that speak MCP over stdio only, `ronce mcp` runs the same
tool set locally and forwards each call to REST — identical
authorization and audit:

```json
{
  "mcpServers": {
    "ronce": {
      "command": "ronce",
      "args": ["mcp"],
      "env": { "RONCE_URL": "https://ronce.example.com", "RONCE_TOKEN": "rnct_..." }
    }
  }
}
```

## Resource kinds, OSI layers and edge rules

`GET /api/v1/resource-kinds` lists the built-in kinds with their
`osi_layer` (`infra` | `L3` | `L4` | `L7`). The kind set is frozen —
only built-in kinds exist; there is no way to register custom kinds.
Layer membership drives the topology page's stratified OSI view.

`GET /api/v1/edge-rules` returns the edge-constraint matrix:
for each relationship kind, which source kinds may point at which
target kinds (`{"hosts": {"server": ["vm", "container", …]}, …}`).
`link_resources` enforces it — an invalid pair fails with 422
`invalid_edge`. `depends_on` is absent from the matrix and stays
unconstrained; `contains` is additionally acyclic.

## Tools

`search_resources`, `get_resource`, `list_relationships`,
`get_topology`, `get_dependencies`, `get_dependents`,
`get_blast_radius`, `get_documentation_gaps`, `ignore_documentation_gap`,
`restore_documentation_gap`, `create_resource`, `update_resource`,
`link_resources`, `update_relationship`, `unlink_resources`,
`retire_resource`, `get_audit_log`.

Conventions agents should follow:

- Documentation exceptions use `ignore_documentation_gap` with resource
  `id`, `issue`, optional `reason`, and optional future RFC3339
  `expires_at` (omitted for permanent). Read exceptions with
  `get_documentation_gaps` and `include_ignored: true`. Restore with
  `restore_documentation_gap`; both mutations require write permission.

- `search_resources` before `create_resource` — avoid duplicates.
- `create_resource` tags the graph `source: "agent"`; human edits show
  `source: "manual"`.
- `update_*` requires `expected_version` — get it from `get_resource`;
  on `version_conflict`, re-read and retry rather than force.
- `get_blast_radius` reports potential impact with explicit assumptions.
  Set `include_contains: true` to match the Web UI's default scenario.
  The REST equivalent is `?include_contains=true` and the CLI flag is
  `--include-contains`. These automation interfaces default to false.
  Containment propagates from parent to child when included. Dependencies
  and routing propagate in reverse, while hosting propagates from host to
  workload. Connectivity, backup and replication edges provide context.
- Availability groups are recorded in relationship properties as
  `{"availability":{"group":"backend","min_available":1}}`.
  Groups are scoped by consumer and relationship kind. A minimum greater
  than one models quorum. Primary/standby roles with a minimum of one
  model conditional failover. Ungrouped dependencies and hosts are required,
  and routing without an availability policy yields unknown impact.
- `retire_resource` / `unlink_resources` are privileged (retire scope)
  and soft-delete; there is no hard delete.
