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
| `scratchpad_read` | list/get/validate visual scratchpads |
| `scratchpad_write` | create/update/archive visual scratchpads |

Scopes resolve to a static permission matrix (`read`→`graph:read`,
`write`→`graph:write`, `retire`→`graph:retire`, `audit`→`audit:read`,
`scratchpad_read`→`scratchpad:read`, `scratchpad_write`→`scratchpad:write`)
enforced server-side via `actor.Can(perm)`; `users:manage` and
`tokens:manage` exist only for admin browser sessions. Scopes do not
imply each other: a write-only automation token cannot read unless the
matching read scope is also granted. `GET /auth/me` returns the caller's
resolved `permissions`.

## REST

```sh
export RONCE_URL=https://ronce.example.com   # or http://localhost:8080
export RONCE_TOKEN=rnc_...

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
      "headers": { "Authorization": "Bearer rnc_..." }
    }
  }
}
```

## CLI (`ronce`)

Environment-configured, JSON-first — safe to pipe:

```sh
export RONCE_URL=http://localhost:8080
export RONCE_TOKEN=rnc_...

ronce resource list --kind server -o json
ronce resource get <id>
echo '{"kind":"server","name":"web-01"}' | ronce resource create --idempotency-key "$(uuidgen)"
ronce relationship create --from <host-id> --to <app-id> --kind hosts
ronce topology --root <id> --depth 2
ronce impact <id> --include-contains
ronce export > graph.json
ronce import graph.json --dry-run
ronce import graph.json --skip-conflicts

ronce scratchpad validate --file scratchpad.json
ronce scratchpad create --file scratchpad.json --idempotency-key "$(uuidgen)"
ronce scratchpad list
ronce scratchpad export <scratchpad-id>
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
      "env": { "RONCE_URL": "https://ronce.example.com", "RONCE_TOKEN": "rnc_..." }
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

## Scratchpads: agent-authored visual drafts

Scratchpads are architecture-brief documents rendered by the Web UI as an
interactive canvas plus a poster-style PNG export. They are **visual drafts
only**: creating or updating one never creates inventory resources or
relationships, and scratchpad nodes cannot be promoted into inventory. Use
the separate graph tools for real inventory writes. This separation is why
scratchpad permissions are independent scopes.

Authoring is agent/API-only. Browser users can review, drag nodes to pin
presentation layout, archive/unarchive, and export JSON/PNG, but cannot edit
the semantic document in the UI.

### Workflow

1. Build a complete schema-v1 document.
2. Call `validate_scratchpad` (or `ronce scratchpad validate`) and fix every
   reported error. Validation is strict: unknown fields, unknown enum values,
   dangling references, duplicate IDs, oversize documents and obvious secret
   material are rejected.
3. Create with `create_scratchpad` and an `idempotency_key`.
4. Re-read with `get_scratchpad` before updating (list responses are
   metadata summaries and intentionally omit the potentially large document).
   `update_scratchpad` is a complete document replacement and requires
   `expected_version`.
5. Archive rather than delete. There is no hard delete.

CLI equivalent:

```sh
ronce scratchpad validate --file scratchpad.json
ronce scratchpad create --file scratchpad.json --idempotency-key "$(uuidgen)"
v=$(ronce scratchpad get <id> | jq .version)
ronce scratchpad update <id> --file scratchpad-v2.json --version "$v"
v=$(ronce scratchpad get <id> | jq .version)
ronce scratchpad archive <id> --version "$v"
```

REST endpoints mirror the tools: `POST /api/v1/scratchpads/validate`,
`POST /api/v1/scratchpads`, `GET /api/v1/scratchpads/{id}`, `PUT
/api/v1/scratchpads/{id}/document`, `POST /api/v1/scratchpads/{id}/archive`
and `POST /api/v1/scratchpads/{id}/unarchive`. The layout endpoint `PATCH
/api/v1/scratchpads/{id}/layout` is intended for the browser's drag
autosave, not for agent authoring.

### Document shape

The canonical document is one strict JSON object with `schema_version: 1`,
`meta`, `zones`, `nodes`, `edges`, `annotations`, `panels`, optional
`legend`, and optional `layout`. IDs are lowercase stable identifiers
matching `^[a-z][a-z0-9_-]{0,63}$` and must be unique across all element
kinds.

Controlled vocabularies:

- node `type`: `actor`, `process`, `service`, `database`, `state`,
  `artifact`, `external`, `note`
- edge `type`: `request`, `dependency`, `data`, `filesystem`, `control`,
  `reference`
- zone `type`: `host`, `network`, `trust_boundary`, `group`
- annotation `type`: `note`, `warning`, `decision`, `assumption`, `risk`
- tone: `neutral`, `cyan`, `emerald`, `purple`, `amber`, `rose`

Small example:

```json
{
  "schema_version": 1,
  "meta": {
    "title": "Nginx native + PHP-FPM",
    "subtitle": "PHP interpreter reached over TCP loopback",
    "footer": "visual draft — not inventory"
  },
  "zones": [
    {"id": "host", "type": "host", "label": "Host / VM", "tone": "amber", "style": "dashed"}
  ],
  "nodes": [
    {"id": "browser", "type": "actor", "title": "Browser", "subtitle": "client"},
    {"id": "nginx", "type": "process", "title": "nginx", "zone": "host", "tone": "cyan",
     "details": [{"text": "listen :443"}, {"text": "fastcgi_pass 127.0.0.1:9000", "tone": "accent"}]},
    {"id": "php-fpm", "type": "process", "title": "PHP-FPM", "zone": "host", "tone": "purple"}
  ],
  "edges": [
    {"id": "browser-nginx", "source": "browser", "target": "nginx", "type": "request", "label": "HTTPS", "port": 443},
    {"id": "fastcgi", "source": "nginx", "target": "php-fpm", "type": "request", "label": "FastCGI", "transport": "tcp", "port": 9000}
  ],
  "annotations": [
    {"id": "socket-note", "type": "warning", "zone": "host", "title": "TCP socket",
     "body": "Loopback TCP is explicit, but must not be exposed externally."}
  ],
  "panels": [
    {"id": "request-flow", "title": "Request flow", "tone": "cyan",
     "bullets": ["Browser → nginx :443", "nginx → PHP-FPM :9000"]}
  ],
  "layout": {"mode": "auto"}
}
```

`layout.mode` is currently always `auto`. The renderer uses the semantic
graph, zones and edges to auto-layout. Node `placement` hints are editorial,
not coordinates: `left`/`right` bias nodes toward first/last layers, while
`top`/`bottom`/`order` bias top-to-bottom ordering (lower orders higher)
when they do not conflict with edge connectivity. Annotation placement
controls zone-relative stacking.
`layout.pins` is server-owned output containing human drag positions. It is
rejected on create/update input. When an agent replaces a document, the
server merges existing pins whose node IDs still exist and drops pins for
removed nodes.

Limits are deliberately bounded (100 nodes, 150 edges, 20 zones, 20
annotations, 8 panels, 12 bullets per panel, 24 legend items, and 192 KiB
total JSON). Keep text operational and non-sensitive — scratchpads are
visible to every user role that can read them.

## Tools

`search_resources`, `get_resource`, `list_relationships`,
`get_topology`, `get_dependencies`, `get_dependents`,
`get_blast_radius`, `get_documentation_gaps`, `ignore_documentation_gap`,
`restore_documentation_gap`, `create_resource`, `update_resource`,
`link_resources`, `update_relationship`, `unlink_resources`,
`retire_resource`, `get_audit_log`, `list_scratchpads`, `get_scratchpad`,
`validate_scratchpad`, `create_scratchpad`, `update_scratchpad`,
`archive_scratchpad`, `unarchive_scratchpad`.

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
