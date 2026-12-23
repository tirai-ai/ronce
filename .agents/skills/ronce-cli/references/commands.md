# ronce CLI — command reference

Global flags on every command:

| Flag | Default | Notes |
|---|---|---|
| `-o, --output` | `json` | `json` or `text`; JSON is the stable, pipe-safe contract |
| `--url` | `$RONCE_URL` | server base URL |
| `--token` | `$RONCE_TOKEN` | `rnc_…` API token |

Errors print to stderr and exit non-zero; see
[errors.md](errors.md) for codes.

## ronce resource list

Search/filter resources. `--query` is full-text over name,
description, owner and tags.

```sh
ronce resource list [--kind server] [--status active] [--environment prod]
                    [--owner platform] [--tag edge] [--query web]
                    [--limit 100]
```

## ronce resource get `<id>`

One resource object including `version` — fetch this immediately
before any mutation.

## ronce resource create

Resource JSON from stdin (`--file -`, the default) or `--file <path>`.

```sh
echo '{"kind":"server","name":"web-01","environment":"prod"}' \
  | ronce resource create --idempotency-key "$(uuidgen)"
```

`--idempotency-key` makes retries safe: same key + same payload returns
the original result; same key + different payload → `idempotency_conflict`.

## ronce resource update `<id>`

JSON patch from stdin or `--file`; `--version N` is **required**
(optimistic concurrency, maps to `If-Match`).

```sh
v=$(ronce resource get res-srv-web01 | jq .version)
echo '{"properties":{"cores":16}}' | ronce resource update res-srv-web01 --version "$v"
```

## ronce resource retire `<id>`

Soft delete. `--version N` required. Needs the `retire` scope. There is
no hard delete.

## ronce relationship create

```sh
ronce relationship create --from <src-id> --to <dst-id> --kind hosts \
                          [--properties props.json]
```

Fails `invalid_edge` (422) when the (kind, source-kind, target-kind)
triple is not in the edge-rules matrix — see
[graph-model.md](graph-model.md#edge-rules).

## ronce relationship list

```sh
ronce relationship list [--kind hosts] [--resource <id>] [--limit 100]
```

`--resource` matches either endpoint.

## ronce relationship delete `<id>`

`--version N` required; needs `retire` scope.

## ronce topology

Bounded BFS subgraph.

```sh
ronce topology [--root <id>] [--depth 2] [--kinds hosts,depends_on] [--limit 500]
```

Without `--root` it returns a bounded full graph (`--limit` caps nodes).

## ronce impact `<id>`

Blast radius: which resources *could* be affected if `<id>` fails.

```sh
ronce impact <id> [--depth 5] [--include-contains] [--limit 1000]
```

`--include-contains` also walks forward `contains` edges — use it for
site/provider-level outage scenarios. The result states its
assumptions; present it as potential impact, never a predicted outage.

## ronce export

```sh
ronce export [--file out.json]      # default "-" → stdout
```

Writes the whole graph as a versioned JSON document (see
[graph-model.md](graph-model.md#importexport-document)).

## ronce import `<file>`

```sh
ronce import backup.json [--dry-run] [--skip-conflicts] [--idempotency-key K]
```

- `--dry-run` validates without writing — always run it first on
  untrusted documents.
- `--skip-conflicts` skips resources/edges whose IDs already exist
  instead of failing `conflict`.

## ronce scratchpad

Agent-authored visual architecture drafts — never inventory writes. See
[scratchpads.md](scratchpads.md) for the strict schema, pin semantics and a
complete workflow.

```sh
ronce scratchpad list [--query text] [--include-archived] [--limit 100]
ronce scratchpad get <id>
ronce scratchpad validate --file scratchpad.json
ronce scratchpad create --file scratchpad.json [--idempotency-key K]
ronce scratchpad update <id> --file scratchpad-v2.json --version N
ronce scratchpad export <id> [--file out.json]
ronce scratchpad archive <id> --version N
ronce scratchpad unarchive <id> --version N
```

Always `validate` before `create`/`update`; updates replace the complete
document and require a fresh `--version`. Exported documents may contain
server-owned `layout.pins`; strip that field before reusing them as input
(`jq 'del(.layout.pins)'`).

## ronce mcp

Runs an MCP stdio server bridging to `$RONCE_URL` with the same token —
identical authorization and audit. Host configuration:
[mcp.md](mcp.md).

## ronce version / completion / help

`ronce version` prints CLI and server versions. `ronce completion
<bash|zsh|fish|powershell>` prints a shell completion script.
