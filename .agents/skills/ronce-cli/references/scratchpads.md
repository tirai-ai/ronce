# Scratchpads

Scratchpads are agent-authored visual architecture drafts. They render in
the Ronce Web UI as an interactive canvas plus a poster-style PNG export,
but they are **not inventory**: no resource or relationship is created,
linked, promoted or mutated by a scratchpad write.

Use scratchpads to communicate proposed or explanatory architecture. Use
`resource`/`relationship` commands separately when a reviewed design should
become real inventory.

## Authorization and lifecycle

Token scopes are independent from inventory scopes:

| Scope | Allows |
|---|---|
| `scratchpad_read` | list/get scratchpads; validate documents |
| `scratchpad_write` | validate/create/update/archive/unarchive scratchpads |

Neither implies the other. For normal read-then-write automation grant both.
Graph `write` does not allow scratchpad writes, and `scratchpad_write` does
not allow inventory writes.

Lifecycle is archive-only. Archived scratchpads remain readable by direct
ID but disappear from default lists and are read-only until unarchived.
There is no hard delete.

## Standard workflow

```sh
# 1. Strictly validate before writing.
ronce scratchpad validate --file scratchpad.json

# 2. Create with an idempotency key.
ronce scratchpad create --file scratchpad.json --idempotency-key "$(uuidgen)"

# 3. Read back the envelope; version is required for replacement.
id=<scratchpad-id>
v=$(ronce scratchpad get "$id" | jq .version)

# 4. Replace the complete semantic document.
ronce scratchpad update "$id" --file scratchpad-v2.json --version "$v"

# 5. Archive when obsolete; re-read first for the current version.
v=$(ronce scratchpad get "$id" | jq .version)
ronce scratchpad archive "$id" --version "$v"
```

`ronce scratchpad list` returns metadata summaries without documents.
`ronce scratchpad export <id>` prints the canonical stored document. If it
contains server-owned `layout.pins`, remove that field before using the
file as update input:

```sh
ronce scratchpad export "$id" | jq 'del(.layout.pins)' > editable.json
```

## Document schema v1

The input is one strict JSON object. Unknown fields are rejected.
`schema_version` must be `1`. IDs must match
`^[a-z][a-z0-9_-]{0,63}$` and be unique across zones, nodes, edges,
annotations and panels.

Top-level fields:

| Field | Required | Meaning |
|---|---:|---|
| `schema_version` | yes | integer `1` |
| `meta` | yes | `title`, optional `subtitle`, `footer` |
| `zones` | no | visual/semantic boundaries containing nodes/annotations |
| `nodes` | yes | architecture components; at least one |
| `edges` | no | typed directional flows between existing node IDs |
| `annotations` | no | free-floating or zone-local notes/warnings/decisions |
| `panels` | no | narrative cards rendered below the canvas/poster |
| `legend` | no | `{mode:"auto"}` or `{mode:"custom",items:[...]}` |
| `layout` | no | currently `{mode:"auto"}`; `pins` is output-only |

Controlled vocabularies:

- node `type`: `actor`, `process`, `service`, `database`, `state`,
  `artifact`, `external`, `note`
- edge `type`: `request`, `dependency`, `data`, `filesystem`, `control`,
  `reference`
- zone `type`: `host`, `network`, `trust_boundary`, `group`
- annotation `type`: `note`, `warning`, `decision`, `assumption`, `risk`
- tone: `neutral`, `cyan`, `emerald`, `purple`, `amber`, `rose`
- edge `transport`: `tcp`, `udp`, `unix`, `ipc`, `internal`

Validation is strict and reject-oriented: dangling edge/zone references,
duplicate IDs, invalid ports, oversized text/counts, non-finite pin
coordinates, explicit nulls in non-nullable fields and obvious credential
material all fail. Limits: 100 nodes, 150 edges, 20 zones, 20 annotations,
8 panels, 12 bullets per panel, 24 legend items, 192 KiB total document.

## Minimal example

```json
{
  "schema_version": 1,
  "meta": {"title": "Nginx native + PHP-FPM", "subtitle": "TCP loopback FastCGI"},
  "zones": [
    {"id": "host", "type": "host", "label": "Host / VM", "tone": "amber", "style": "dashed"}
  ],
  "nodes": [
    {"id": "browser", "type": "actor", "title": "Browser"},
    {"id": "nginx", "type": "process", "title": "nginx", "zone": "host", "tone": "cyan"},
    {"id": "php-fpm", "type": "process", "title": "PHP-FPM", "zone": "host", "tone": "purple"}
  ],
  "edges": [
    {"id": "https", "source": "browser", "target": "nginx", "type": "request", "label": "HTTPS", "port": 443},
    {"id": "fastcgi", "source": "nginx", "target": "php-fpm", "type": "request", "label": "FastCGI", "transport": "tcp", "port": 9000}
  ],
  "annotations": [
    {"id": "socket-warning", "type": "warning", "zone": "host", "title": "TCP socket", "body": "Bind loopback only."}
  ],
  "panels": [
    {"id": "flow", "title": "Request flow", "bullets": ["Browser → nginx :443", "nginx → PHP-FPM :9000"]}
  ],
  "layout": {"mode": "auto"}
}
```

## Layout and pins

The server stores semantic content and human presentation pins in one
canonical document, but they have different writers:

- Agents write semantic content through full-document replacement.
- Browser users drag nodes; the UI autosaves absolute visual pins through a
  dedicated layout endpoint.
- `layout.pins` in agent input is rejected. Do not try to author exact
  coordinates; use zones, edges and optional placement hints instead.
- Node `placement.region: left/right` is a soft first/last-layer hint;
  `top/bottom` and `placement.order` bias top-to-bottom ordering (lower
  orders higher). Edge connectivity can override these hints. Annotation placement controls
  zone-relative stacking order.
- On agent replacement, pins survive when the referenced node ID survives;
  pins for removed node IDs are dropped.
- A human drag out of a zone is visual only and never changes semantic
  `zone` membership.

## MCP tools

The same operations exist as `list_scratchpads`, `get_scratchpad`,
`validate_scratchpad`, `create_scratchpad`, `update_scratchpad`,
`archive_scratchpad` and `unarchive_scratchpad`. Always call
`validate_scratchpad` first, pass complete documents to update, and use
`idempotency_key` for creates.
