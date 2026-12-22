# State Invariants

Conditions that must hold for the system to be correct. Each entry
names the invariant, where it is enforced, and why. Regression tests
live in `internal/service/invariants_test.go`,
`internal/service/scratchpad_test.go` and
`internal/store/sqlite/sqlite_test.go`.

## Transactions

- **All multi-statement mutations are atomic.** The write pool is a
  single connection (`db.Write`, `SetMaxOpenConns(1)`), so anything
  inside `InWriteTx` is serialized against every other writer. Any
  check-then-act MUST read inside the write transaction; reading on
  `db.Read` first reintroduces the race the pool exists to kill.
  Enforced: every service mutation composes `InWriteTx` +
  `...InTx`/`...Tx` store helpers.
- **Mutation ⇒ audit in the same commit.** An audit insert that can
  fail after the mutation commits produces unaudited state changes.
  Enforced: `audit()` is called inside the mutation's tx in
  `internal/service/*` — never in a follow-up transaction.

## Idempotency

- `idempotency_keys.request_hash` is a deterministic function of the
  request payload (canonical JSON). Never hash `fmt.Sprintf("%v", …)`
  of a struct containing pointers — it prints addresses.
- The key lookup runs inside the write tx (`GetIdempotencyKeyTx`)
  before any mutation; a hit replays the stored response verbatim, a
  hash mismatch is `409 idempotency_conflict`.
- One `(key, actor_id, endpoint)` ⇒ at most one side effect.

## Graph

- Every active relationship satisfies `domain.EdgeAllowed(kind,
  source.kind, target.kind)` against the endpoints' **current**
  stored kinds. Enforced at `CreateRelationship`, `ImportGraph`
  (against DB kinds — a skipped/conflicting resource's stored kind
  may differ from the document's claim), and `UpdateResource` (kind
  retyping re-validates all incident edges via `checkIncidentEdgesTx`).
- `contains` is acyclic. Enforced at `CreateRelationship` and inside
  the import tx (`WouldCreateCycle` over stored + already-inserted
  doc edges).
- No self-edges on built-in relationship kinds, on every write path.
- At most one active edge per `(source_id, target_id, kind)` —
  partial unique index `uq_relationships_active` is the backstop.
- Retiring a resource soft-deletes all incident edges in the same tx.
- `resources_fts` mirrors `resources` — maintained by triggers inside
  the same tx as any mutation.

## Scratchpads

- Scratchpads are visual documents only. No scratchpad write path may
  insert, update or delete inventory `resources`/`relationships`; the
  feature has separate `scratchpad:*` permissions for exactly this reason.
- Canonical documents are strict schema-v1 JSON. Unknown fields, unknown
  enum values, dangling node/zone references, duplicate element IDs,
  coordinate/non-finite-number violations, explicit nulls in non-nullable
  schema fields and obvious credential-shaped free text are rejected before
  persistence.
- Full document replacement is optimistic-concurrency guarded by
  `If-Match`; mutation, version increment and audit share one write tx.
- `layout.pins` is server-owned human layout state. It is read-only on
  document create/update. A full replacement merges prior pins only when
  their node IDs still exist; pins for removed nodes are dropped.
- Layout autosave is the documented exception to normal stale-version
  rejection: `base_version` is diagnostic, and the server merges pin
  overlay state against the latest document inside the write tx. This is
  safe only because pins are presentation state, never semantic content.
- Archive is lifecycle state, not deletion. Archived scratchpads remain
  readable by ID but are hidden from default lists and are read-only
  until unarchived. There is no hard delete.

## Auth

- At least one active admin exists at all times. The last-admin guard
  counts inside the write tx (`ActiveAdminCountTx`) and only engages
  when an update actually removes an *active* admin — editing an
  already-inactive admin cannot reduce the count.
- Login/setup attempts are limited per client IP: a tracked IP can
  never exceed `rate` attempts per window, and the limiter fails
  closed (denies untracked IPs) when the bucket map is saturated —
  per-IP budgets are never reset under pressure. The client IP is the
  rightmost `X-Forwarded-For` element behind the shipped nginx proxy
  (it appends the real peer last); untrusted elements earlier in the
  header are ignored.
- Bootstrap is single-use: the no-admin check and the admin insert
  share one transaction.
- Deactivation and password change revoke the user's sessions in the
  same commit as the mutation.
- `sessions.idle_expires_at <= sessions.expires_at` (clamped on slide).
- A session resolves only when not revoked, not past absolute expiry,
  and not past idle expiry — checked server-side on every request.

## Snapshots & derived state

- Export is one consistent snapshot: nodes and edges are read inside
  `InReadTx`, so no exported edge references a resource absent from
  the document.
- Optimistic concurrency: `version` is compared and incremented in a
  single UPDATE (`WHERE id=? AND version=?`); `If-Match` is required
  on all entity mutations.
- `updated_at` on a returned entity equals the value written to the
  row (one timestamp per update).
- List cursors are `(sort timestamp, id)` — stable and total-ordered.
  Inventory-style lists sort by `created_at`; scratchpad lists sort by
  `updated_at` so recently changed drafts appear first.
- Analysis responses are deterministic for a given database state:
  `LoadEdges` is ordered by `(created_at, id)` and `Neighbors` emits
  nodes in edge order — no map-iteration ordering leaks into output.
- `:memory:` databases use a shared-cache DSN so the read and write
  pools see the same store.

## Known soft spots (accepted, documented)

- `must_reset_password` is advisory: the flag is exposed via
  `/auth/me` for the SPA to gate UX, but the API does not restrict
  other calls while it is set.
- `GetValidSession` slides idle expiry with a standalone write on
  every authenticated request — idempotent and race-safe (it never
  clears `revoked_at`), but it is a write on the read path.
- Reads are snapshot-per-statement outside explicit `InReadTx`;
  paginated lists may see interleaved commits between pages.
- `BlastRadius` fails the request if a visited node is retired
  mid-analysis; `resolveVisits`-style traversals skip instead.
- Deactivating a user revokes their sessions but not the API tokens
  they created (`created_by` is provenance, not ownership) — a
  departed user's tokens keep working until individually revoked.
- `users`, `sessions` and `api_tokens` have no optimistic
  concurrency; admin updates are last-write-wins (serialized on the
  write pool, so never torn, but not `If-Match`-guarded).
- `sessions.ip` / `sessions.user_agent` are always written as empty
  strings — the columns exist but are not yet populated.
