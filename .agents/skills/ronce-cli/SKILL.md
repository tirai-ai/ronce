---
name: ronce-cli
description: Query and mutate a Ronce infrastructure-inventory graph with the `ronce` CLI — search/get/create/update/retire resources, manage typed relationships (hosts, depends_on, contains…), run topology and blast-radius queries, export/import the graph. Use when asked to inspect or change infrastructure inventory, assess the impact of a failure or change, or script against a Ronce server.
license: Apache-2.0
compatibility: Requires the `ronce` binary on PATH and network access to a Ronce server; authenticates via the RONCE_URL and RONCE_TOKEN environment variables.
metadata:
  author: tirai
  version: "1.0"
allowed-tools: Bash(ronce *) Bash(curl *)
---

# Ronce CLI

Ronce is a self-hosted infrastructure inventory and topology platform:
one SQLite-backed typed graph of resources (servers, applications,
networks, sites…) and relationships (`hosts`, `depends_on`,
`contains`…). `ronce` is its remote CLI — a thin authenticated client
over the REST API. It is environment-configured and JSON-first: output
defaults to `-o json`, so pipe to `jq` rather than parsing text.

## Setup

Install a released archive (linux/darwin/windows, amd64/arm64) or
`go install github.com/tirai/ronce/cmd/ronce@latest`. Verify with
`ronce version`, which prints CLI and server versions.

```sh
export RONCE_URL=https://ronce.example.com     # or http://localhost:8080
export RONCE_TOKEN=rnct_...                    # created in Settings → API Tokens
```

`--url` / `--token` flags override env per command. Token scopes map
1:1 to permissions — `write` does **not** imply `read`, so a token for
read-then-write workflows needs `read`+`write` (add `retire` for
retire/edge-delete, `audit` for the audit log). `forbidden` means a
missing scope.

## Command map

| Command | What it does |
|---|---|
| `ronce resource list` | search/filter resources |
| `ronce resource get <id>` | one resource, incl. current `version` |
| `ronce resource create` | create from JSON on stdin or `--file` |
| `ronce resource update <id> --version N` | patch; version required |
| `ronce resource retire <id> --version N` | soft delete |
| `ronce relationship create --from --to --kind` | typed edge |
| `ronce relationship list` / `delete <id> --version N` | list / remove edges |
| `ronce topology` | bounded subgraph around `--root` |
| `ronce impact <id>` | blast radius of a failure |
| `ronce export` / `ronce import <file>` | versioned JSON graph dump / restore |
| `ronce mcp` | stdio MCP bridge to the remote API |
| `ronce version` | CLI + server versions |

Every flag and example: [references/commands.md](references/commands.md).

## Operating rules

- **Search before create.** `resource list --kind X --query name`
  first; duplicates are on you.
- **Every mutation needs `--version`.** Get it from a fresh
  `resource get` immediately before writing; on `version_conflict`
  re-read and retry — never force.
- **Use `--idempotency-key`** on `create`/`import` when a retry is
  possible; a reused key with a different payload returns
  `idempotency_conflict`.
- **Edges are constrained.** `relationship create` fails `invalid_edge`
  (422) for disallowed kind pairs — the allowed matrix is in
  [references/graph-model.md](references/graph-model.md).
- **`impact` reports *potential* impact** under explicit assumptions —
  do not present it as a predicted outage.
- **`retire` is the only delete** — soft delete, no hard delete.
- **Never put secrets in `properties`** — credential-shaped keys are
  rejected (`secret_field`, 422).

## References

| File | Contents |
|---|---|
| [references/commands.md](references/commands.md) | Full flag-level command reference with examples |
| [references/graph-model.md](references/graph-model.md) | Resource/relationship schemas, kind list by OSI layer, complete edge-rules matrix, import/export document format |
| [references/errors.md](references/errors.md) | Error envelope, every error code, concurrency and idempotency semantics |
| [references/mcp.md](references/mcp.md) | `ronce mcp` stdio bridge and HTTP MCP setup for agent hosts, tool list |
