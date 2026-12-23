# Errors, concurrency, idempotency

## Envelope

Failures exit non-zero; the JSON error body carries a machine-readable
`code`:

```json
{"code": "version_conflict", "message": "the resource was modified by another request"}
```

Check the exit code and read `.code` — never match on `message`.

## Codes

| HTTP | Code | Meaning / remedy |
|---|---|---|
| 400 | `bad_json` | malformed JSON body |
| 400 | `if_match_required` | missing/non-positive `--version` — pass one |
| 400 | `invalid_cursor` | bad pagination cursor — restart the listing |
| 401 | `unauthorized` | missing/invalid/expired token — fix `RONCE_TOKEN` |
| 403 | `forbidden` | missing scope (e.g. inventory write without `write`, scratchpad write without `scratchpad_write`, audit without `audit`) |
| 403 | `forbidden_origin` | browser client origin not in server's `RONCE_ALLOWED_ORIGINS` (MCP over HTTP) |
| 404 | `not_found` | wrong ID, or the resource is retired |
| 409 | `conflict` | already exists (import without `--skip-conflicts`, duplicate edge) |
| 409 | `idempotency_conflict` | key reused with a different payload — mint a new key |
| 409 | `archived` | scratchpad is archived/read-only — unarchive before modifying |
| 412 | `version_conflict` | someone wrote between your `get` and `update` — re-read, reapply, retry |
| 413 | `too_large` | request body over the server limit — split the import |
| 422 | `validation` | field failed validation; `message` names the first failure |
| 422 | `unknown_kind` | kind not in the built-in set — see graph-model.md |
| 422 | `invalid_properties` | `properties` must be a JSON object |
| 422 | `secret_field` | credential-shaped property key — remove it, never store secrets in inventory |
| 422 | `invalid_endpoint` | relationship endpoint resource doesn't exist |
| 422 | `self_edge` | source = target on a relationship |
| 422 | `invalid_edge` | (kind, source kind, target kind) not in the edge-rules matrix |
| 422 | `cycle` | `contains` edge would close a cycle |
| 422 | `kind_change_breaks_edge` | changing `kind` would invalidate existing edges — fix edges first |
| 422 | `invalid_document` | import or scratchpad document failed strict validation — inspect `details.errors`, fix and validate again |
| 422 | `invalid_layout` | scratchpad layout pins failed validation — use finite coordinates for existing lowercase node IDs |
| 429 | `rate_limited` | back off and retry later |
| 500 | `internal_error` | server-side failure — report, retrying won't help |

## Optimistic concurrency

Every mutation (`resource update`, `resource retire`,
`relationship delete`) takes `--version N`, sent as `If-Match`. The
version comes from the resource/relationship object itself — fetch it
with `resource get` immediately before writing:

```sh
v=$(ronce resource get "$id" | jq .version)
echo "$patch" | ronce resource update "$id" --version "$v"
```

On `version_conflict`: re-`get`, merge your patch onto the fresh state,
retry with the new version. Do not loop blindly — if it keeps
conflicting, a human is editing concurrently; stop and report.

## Idempotency

`resource create`, `import` and `scratchpad create` accept `--idempotency-key`. The server
records key → result: a retry with the same key replays the original
response instead of duplicating the write. Always set one when the
caller may retry (CI jobs, loops, flaky networks). Reusing a key with a
*different* payload returns `idempotency_conflict` — that's a bug in
the caller, not a transient error; generate a fresh key.
